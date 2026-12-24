package generator

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/errors"
	minisign "gitlab.com/phpboyscout/go/signing-minisign"
	"gitlab.com/phpboyscout/go/signing-trust/revocation"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	pluginfeature "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

var revocationNow = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

type rotationSigner struct {
	key    ed25519.PrivateKey
	public string
}

func newRotationSigner(t *testing.T) rotationSigner {
	t.Helper()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	key, err := minisign.NewPublicKey(pub)
	require.NoError(t, err)

	return rotationSigner{key: priv, public: key.Encode()}
}

// list signs a list for the tool "tool" at epoch, with every list before it.
func (s rotationSigner) list(t *testing.T, epoch uint64, edit ...func(*revocation.List)) (list, signature []byte) {
	t.Helper()

	l := revocation.List{
		Tool: "tool",
		Keys: []revocation.Key{{Fingerprint: "A713E165DA3C4C18412B36EF2CC7C9E5524A60E3", Since: revocationNow}},
	}
	for _, e := range edit {
		e(&l)
	}

	authority, err := revocation.NewAuthority(s.public)
	require.NoError(t, err)

	var previous *revocation.List

	for e := uint64(1); e <= epoch; e++ {
		l.Schema, l.Epoch, l.IssuedAt = revocation.Schema, e, revocationNow

		list, signature, err = revocation.Sign(s.key, l, previous)
		require.NoError(t, err)

		previous, err = authority.Verify(l.Tool, list, signature)
		require.NoError(t, err)
	}

	return list, signature
}

// revocationProject is a project whose manifest has release signing on and
// whose rotation directory holds the authority's key.
func revocationProject(t *testing.T, authority rotationSigner, signing bool) (*Generator, afero.Fs) {
	t.Helper()

	fs := afero.NewMemMapFs()
	manifest := "properties:\n  name: tool\n"
	if signing {
		manifest += "  signing:\n    enabled: true\n"
	}

	require.NoError(t, afero.WriteFile(fs, ManifestPathFor("/proj"), []byte(manifest), 0o600))
	require.NoError(t, afero.WriteFile(fs, "/proj/"+signingRotationDir+"/authority.pub", []byte(authority.public+"\n"), 0o600))

	return New(&props.Props{FS: fs, Logger: logger.NewNoop()}, &Config{Path: "/proj"}), fs
}

func revocationFile(name string) string {
	return "/proj/" + pluginfeature.RevocationDir + "/" + name
}

func planList(manifest, signature []byte) PluginRevocationChange {
	return PluginRevocationChange{List: manifest, Signature: signature, ListName: "revoke.json"}
}

func TestPlanPluginRevocation_EmbedsASignedList(t *testing.T) {
	t.Parallel()

	authority := newRotationSigner(t)
	g, fs := revocationProject(t, authority, true)
	manifest, signature := authority.list(t, 2)

	plan, err := g.PlanPluginRevocation(planList(manifest, signature))
	require.NoError(t, err)
	assert.Equal(t, uint64(2), plan.Epoch)
	require.NoError(t, plan.Write())

	got, err := afero.ReadFile(fs, revocationFile(pluginfeature.RevocationListFile))
	require.NoError(t, err)
	assert.Equal(t, manifest, got)

	got, err = afero.ReadFile(fs, revocationFile(pluginfeature.RevocationSignatureFile))
	require.NoError(t, err)
	assert.Equal(t, signature, got)

	assert.Equal(t, []string{
		pluginfeature.RevocationDir + "/" + pluginfeature.RevocationSignatureFile,
		pluginfeature.RevocationDir + "/" + pluginfeature.RevocationListFile,
	}, plan.Added)
}

// Sealing one of the pair stops both, so a list never lands beside the wrong
// signature.
func TestPlanPluginRevocation_RefusesASealedFile(t *testing.T) {
	t.Parallel()

	for _, name := range []string{pluginfeature.RevocationListFile, pluginfeature.RevocationSignatureFile} {
		authority := newRotationSigner(t)
		g, fs := revocationProject(t, authority, true)
		rule := pluginfeature.RevocationDir + "/" + name
		require.NoError(t, afero.WriteFile(fs, filepath.Join(g.config.Path, ".gtb", "ignore"), []byte(rule+" sealed\n"), DefaultFileMode))

		g.rules = nil

		_, err := g.PlanPluginRevocation(planList(authority.list(t, 2)))
		require.ErrorContains(t, err, rule+" is sealed in .gtb/ignore")
	}
}

func TestPlanPluginRevocation_RefusesWithoutARotationAuthority(t *testing.T) {
	t.Parallel()

	authority := newRotationSigner(t)
	manifest, signature := authority.list(t, 1)
	url := "https://keys.phpboyscout.uk/tool/plugin-rotate-keys.json"

	for name, project := range map[string]func(*testing.T) *Generator{
		"release signing off": func(t *testing.T) *Generator {
			g, _ := revocationProject(t, authority, false)

			return g
		},
		"no rotation key": func(t *testing.T) *Generator {
			g, fs := revocationProject(t, authority, true)
			require.NoError(t, fs.Remove("/proj/"+signingRotationDir+"/authority.pub"))

			return g
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g := project(t)

			_, err := g.PlanPluginRevocation(planList(manifest, signature))
			require.ErrorIs(t, err, ErrPluginRevocationAuthority)
			assert.Contains(t, errors.FlattenHints(err), "gtb enable signing")

			_, err = g.PlanPluginRevocation(PluginRevocationChange{URL: &url})
			require.ErrorIs(t, err, ErrPluginRevocationAuthority)
		})
	}
}

func TestPlanPluginRevocation_RefusesAListTheHostShouldNotCarry(t *testing.T) {
	t.Parallel()

	authority := newRotationSigner(t)
	stranger := newRotationSigner(t)

	for name, list := range map[string]func(t *testing.T) ([]byte, []byte, string){
		"signed by another key": func(t *testing.T) ([]byte, []byte, string) {
			m, s := stranger.list(t, 1)

			return m, s, "signature"
		},
		"signature over other bytes": func(t *testing.T) ([]byte, []byte, string) {
			m, _ := authority.list(t, 1)
			_, s := authority.list(t, 2)

			return m, s, "signature"
		},
		"for another tool": func(t *testing.T) ([]byte, []byte, string) {
			m, s := authority.list(t, 1, func(l *revocation.List) { l.Tool = "other" })

			return m, s, "not for tool"
		},
		"no list at all": func(*testing.T) ([]byte, []byte, string) {
			return []byte("{}"), []byte("junk"), "revoke.json"
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, fs := revocationProject(t, authority, true)
			manifest, signature, reason := list(t)

			_, err := g.PlanPluginRevocation(planList(manifest, signature))
			require.ErrorIs(t, err, ErrPluginRevocationList)
			assert.Contains(t, err.Error(), reason)
			assert.Contains(t, err.Error(), "revoke.json")

			exists, _ := afero.DirExists(fs, "/proj/"+pluginfeature.RevocationDir)
			assert.False(t, exists, "nothing is written")
		})
	}
}

func TestPlanPluginRevocation_AReRunReplacesOnlyAnOlderList(t *testing.T) {
	t.Parallel()

	authority := newRotationSigner(t)
	g, fs := revocationProject(t, authority, true)

	embed := func(epoch uint64) error {
		manifest, signature := authority.list(t, epoch)

		plan, err := g.PlanPluginRevocation(planList(manifest, signature))
		if err != nil {
			return err
		}

		return plan.Write()
	}

	require.NoError(t, embed(4))

	err := embed(3)
	require.ErrorIs(t, err, ErrPluginRevocationEpoch)
	assert.Contains(t, err.Error(), "the embedded plugin revocation list is at epoch 4; refusing a list at epoch 3, "+
		"because a release must not carry an older list than the one before it")
	require.ErrorIs(t, embed(4), ErrPluginRevocationEpoch, "an equal epoch is refused too")

	require.NoError(t, embed(5))

	got, err := afero.ReadFile(fs, revocationFile(pluginfeature.RevocationListFile))
	require.NoError(t, err)
	parsed, err := parseRevocationList(got)
	require.NoError(t, err)
	assert.Equal(t, uint64(5), parsed.Epoch)
}

func parseRevocationList(b []byte) (l revocation.List, err error) { return l, json.Unmarshal(b, &l) }

func TestPlanPluginRevocation_ANewListCarriesEveryOldRevoke(t *testing.T) {
	t.Parallel()

	const digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	authority := newRotationSigner(t)
	build := func(l *revocation.List) { l.Builds = []revocation.Build{{Digest: digest, Since: revocationNow}} }
	version := func(l *revocation.List) {
		l.HostVersions = []revocation.HostVersion{{Version: "0.61.0", Since: revocationNow}}
	}
	noKeys := func(l *revocation.List) { l.Keys = nil }
	renamed := func(l *revocation.List) { l.Tool = "oldname" }

	for name, tc := range map[string]struct {
		embedded, next []func(*revocation.List)
		epoch          uint64
		leftOut        []string
	}{
		"all carried":                {embedded: []func(*revocation.List){build}, next: []func(*revocation.List){build, version}, epoch: 3},
		"some left out":              {embedded: []func(*revocation.List){build, version}, next: []func(*revocation.List){noKeys}, epoch: 3, leftOut: []string{"key A713", "build " + digest, "version 0.61.0"}},
		"renamed, at epoch 1":        {embedded: []func(*revocation.List){renamed, build}, next: []func(*revocation.List){build}, epoch: 1},
		"renamed, with one left out": {embedded: []func(*revocation.List){renamed, build}, epoch: 1, leftOut: []string{"build " + digest}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, fs := revocationProject(t, authority, true)
			list, signature := authority.list(t, 2, tc.embedded...)
			require.NoError(t, afero.WriteFile(fs, revocationFile(pluginfeature.RevocationListFile), list, 0o600))
			require.NoError(t, afero.WriteFile(fs, revocationFile(pluginfeature.RevocationSignatureFile), signature, 0o600))

			_, err := g.PlanPluginRevocation(planList(authority.list(t, tc.epoch, tc.next...)))
			if len(tc.leftOut) == 0 {
				require.NoError(t, err)

				return
			}

			require.ErrorIs(t, err, ErrPluginRevocationList)

			for _, want := range tc.leftOut {
				assert.Contains(t, err.Error(), want)
			}
		})
	}
}

func TestPlanPluginRevocation_RefusesAnEmbeddedPairItCannotRead(t *testing.T) {
	t.Parallel()

	authority := newRotationSigner(t)
	manifest, signature := authority.list(t, 2)
	_, otherSignature := authority.list(t, 1)

	for name, tc := range map[string]struct {
		list, signature []byte
		names           string
	}{
		"no signature":           {list: manifest, names: pluginfeature.RevocationSignatureFile},
		"no list":                {signature: signature, names: pluginfeature.RevocationListFile},
		"a list that is not one": {list: []byte("not json"), signature: signature, names: pluginfeature.RevocationListFile},
		// The state a crash between the two renames leaves.
		"a signature over another list": {list: manifest, signature: otherSignature, names: pluginfeature.RevocationListFile},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, fs := revocationProject(t, authority, true)
			if tc.list != nil {
				require.NoError(t, afero.WriteFile(fs, revocationFile(pluginfeature.RevocationListFile), tc.list, 0o600))
			}
			if tc.signature != nil {
				require.NoError(t, afero.WriteFile(fs, revocationFile(pluginfeature.RevocationSignatureFile), tc.signature, 0o600))
			}

			next, nextSignature := authority.list(t, 3)

			_, err := g.PlanPluginRevocation(planList(next, nextSignature))
			require.ErrorIs(t, err, ErrPluginRevocationEmbedded)
			assert.Contains(t, err.Error(), tc.names)
			assert.Contains(t, errors.FlattenHints(err), "Delete both")
		})
	}
}

// renameFailing fails a rename onto target, as a full disk or a permissions
// change between the two renames would.
type renameFailing struct {
	afero.Fs
	target string
}

func (f renameFailing) Rename(oldname, newname string) error {
	if newname == f.target {
		return &os.LinkError{Op: "rename", Old: oldname, New: newname, Err: os.ErrPermission}
	}

	return f.Fs.Rename(oldname, newname)
}

func TestPluginRevocationPlan_PutsTheOldSignatureBackWhenTheListCannotBeWritten(t *testing.T) {
	t.Parallel()

	authority := newRotationSigner(t)
	g, fs := revocationProject(t, authority, true)

	oldList, oldSignature := authority.list(t, 1)
	plan, err := g.PlanPluginRevocation(planList(oldList, oldSignature))
	require.NoError(t, err)
	require.NoError(t, plan.Write())

	listPath := revocationFile(pluginfeature.RevocationListFile)
	g.props.FS = renameFailing{Fs: fs, target: filepath.Clean(listPath)}

	newList, newSignature := authority.list(t, 2)
	plan, err = g.PlanPluginRevocation(planList(newList, newSignature))
	require.NoError(t, err)
	require.Error(t, plan.Write())

	gotList, err := afero.ReadFile(fs, listPath)
	require.NoError(t, err)
	gotSignature, err := afero.ReadFile(fs, revocationFile(pluginfeature.RevocationSignatureFile))
	require.NoError(t, err)

	assert.Equal(t, oldList, gotList)
	assert.Equal(t, oldSignature, gotSignature, "the directory never holds a new signature beside the old list")
}

func TestPlanPluginRevocation_RecordsTheKeysSite(t *testing.T) {
	t.Parallel()

	authority := newRotationSigner(t)
	g, fs := revocationProject(t, authority, true)
	url := "https://keys.phpboyscout.uk/tool/plugin-rotate-keys.json"
	urlPath := revocationFile(pluginfeature.RevocationURLFile)
	padded := " " + url + " \n"

	plan, err := g.PlanPluginRevocation(PluginRevocationChange{URL: &padded})
	require.NoError(t, err)
	require.NoError(t, plan.Write())

	got, err := afero.ReadFile(fs, urlPath)
	require.NoError(t, err)
	assert.Equal(t, url+"\n", string(got), "gtb checks and writes the URL the host reads, which it trims")

	plan, err = g.PlanPluginRevocation(PluginRevocationChange{URL: &url})
	require.NoError(t, err, "the same URL again is a no-op")
	assert.Empty(t, plan.Added)

	other := "https://keys.phpboyscout.uk/other/plugin-rotate-keys.json"
	_, err = g.PlanPluginRevocation(PluginRevocationChange{URL: &other})
	require.ErrorIs(t, err, ErrPluginFileDiffers, "a different URL is a different file (spec 0223 D72)")

	for _, bad := range []string{"", "http://keys.phpboyscout.uk/x", "https://keys.example.com/x"} {
		_, err = g.PlanPluginRevocation(PluginRevocationChange{URL: &bad})
		require.ErrorIs(t, err, pluginfeature.ErrRevocationURL, bad)
	}
}
