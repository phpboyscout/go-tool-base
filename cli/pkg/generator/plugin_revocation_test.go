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

type listSigner struct {
	key    ed25519.PrivateKey
	public string
}

func newListSigner(t *testing.T) listSigner {
	t.Helper()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	key, err := minisign.NewPublicKey(pub)
	require.NoError(t, err)

	return listSigner{key: priv, public: key.Encode()}
}

// list signs a list for the tool "tool" at epoch, with every list before it.
func (s listSigner) list(t *testing.T, epoch uint64, edit ...func(*revocation.List)) (list, signature []byte) {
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
// that embeds the authority's key.
func revocationProject(t *testing.T, authority listSigner, signing bool) (*Generator, afero.Fs) {
	t.Helper()

	fs := afero.NewMemMapFs()
	manifest := "properties:\n  name: tool\n"
	if signing {
		manifest += "  signing:\n    enabled: true\n"
	}

	require.NoError(t, afero.WriteFile(fs, ManifestPathFor("/proj"), []byte(manifest), 0o600))
	require.NoError(t, afero.WriteFile(fs, revocationFile(pluginfeature.RevocationAuthorityFile), []byte(authority.public+"\n"), 0o600))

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

	authority := newListSigner(t)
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
		authority := newListSigner(t)
		g, fs := revocationProject(t, authority, true)
		rule := pluginfeature.RevocationDir + "/" + name
		require.NoError(t, afero.WriteFile(fs, filepath.Join(g.config.Path, ".gtb", "ignore"), []byte(rule+" sealed\n"), DefaultFileMode))

		g.rules = nil

		_, err := g.PlanPluginRevocation(planList(authority.list(t, 2)))
		require.ErrorContains(t, err, rule+" is sealed in .gtb/ignore")
	}
}

func TestPlanPluginRevocation_RefusesWithoutARevocationAuthority(t *testing.T) {
	t.Parallel()

	authority := newListSigner(t)
	manifest, signature := authority.list(t, 1)
	url := "https://keys.phpboyscout.uk/tool/plugin-rotate-keys.json"

	for hint, project := range map[string]func(*testing.T) *Generator{
		"gtb enable signing": func(t *testing.T) *Generator {
			g, _ := revocationProject(t, authority, false)

			return g
		},
		"--revocation-authority": func(t *testing.T) *Generator {
			g, fs := revocationProject(t, authority, true)
			require.NoError(t, fs.Remove(revocationFile(pluginfeature.RevocationAuthorityFile)))

			return g
		},
	} {
		t.Run(hint, func(t *testing.T) {
			t.Parallel()

			g := project(t)

			_, err := g.PlanPluginRevocation(planList(manifest, signature))
			require.ErrorIs(t, err, ErrPluginRevocationAuthority)
			assert.Contains(t, errors.FlattenHints(err), hint)

			_, err = g.PlanPluginRevocation(PluginRevocationChange{URL: &url})
			require.ErrorIs(t, err, ErrPluginRevocationAuthority)
		})
	}
}

func TestPlanPluginRevocation_RefusesAListTheHostShouldNotCarry(t *testing.T) {
	t.Parallel()

	authority := newListSigner(t)
	stranger := newListSigner(t)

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

			exists, _ := afero.Exists(fs, revocationFile(pluginfeature.RevocationListFile))
			assert.False(t, exists, "nothing is written")
		})
	}
}

func TestPlanPluginRevocation_AReRunReplacesOnlyAnOlderList(t *testing.T) {
	t.Parallel()

	authority := newListSigner(t)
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

	authority := newListSigner(t)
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

	authority := newListSigner(t)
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
			assert.Contains(t, errors.FlattenHints(err), "from version control")
			assert.NotContains(t, errors.FlattenHints(err), "elete", "deleting the list would skip the check on what it revokes")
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

	authority := newListSigner(t)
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

	authority := newListSigner(t)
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

func revokeBuild(digest string) func(*revocation.List) {
	return func(l *revocation.List) {
		l.Builds = append(l.Builds, revocation.Build{Digest: digest, Since: revocationNow})
	}
}

// Changing the key checks the old list with the old key and the new list with
// the new one, because users who update keep only what the new list says.
func TestPlanPluginRevocation_ANewAuthorityNeedsAListThatKeepsEveryRevoke(t *testing.T) {
	t.Parallel()

	const digest = "sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"

	old, next := newListSigner(t), newListSigner(t)
	oldList, oldSignature := old.list(t, 2, revokeBuild(digest))

	for name, tc := range map[string]struct {
		change func(t *testing.T) PluginRevocationChange
		is     error
		want   string
	}{
		"no list": {
			change: func(*testing.T) PluginRevocationChange { return PluginRevocationChange{} },
			is:     ErrPluginRevocationNewKey, want: pluginfeature.RevocationListFile,
		},
		"a list the old key signed": {
			change: func(t *testing.T) PluginRevocationChange { return planList(old.list(t, 3, revokeBuild(digest))) },
			is:     ErrPluginRevocationList, want: "signature",
		},
		"a list that drops a revoke": {
			change: func(t *testing.T) PluginRevocationChange { return planList(next.list(t, 3)) },
			is:     ErrPluginRevocationList, want: "build " + digest,
		},
		"an equal epoch": {
			change: func(t *testing.T) PluginRevocationChange { return planList(next.list(t, 2, revokeBuild(digest))) },
			is:     ErrPluginRevocationEpoch, want: "epoch 2",
		},
		"a full list": {
			change: func(t *testing.T) PluginRevocationChange { return planList(next.list(t, 3, revokeBuild(digest))) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, fs := revocationProject(t, old, true)
			require.NoError(t, afero.WriteFile(fs, revocationFile(pluginfeature.RevocationListFile), oldList, 0o600))
			require.NoError(t, afero.WriteFile(fs, revocationFile(pluginfeature.RevocationSignatureFile), oldSignature, 0o600))

			change := tc.change(t)
			change.Authority = []byte(next.public + "\n")

			plan, err := g.PlanPluginRevocation(change)
			if tc.is != nil {
				require.ErrorIs(t, err, tc.is)
				assert.Contains(t, err.Error(), tc.want)

				return
			}

			require.NoError(t, err)
			require.NoError(t, plan.Write())

			got, err := afero.ReadFile(fs, revocationFile(pluginfeature.RevocationAuthorityFile))
			require.NoError(t, err)
			assert.Equal(t, next.public+"\n", string(got))
		})
	}
}

func TestPlanPluginRevocation_ANewAuthorityAndNameStartAgainAtEpochOne(t *testing.T) {
	t.Parallel()

	old, next := newListSigner(t), newListSigner(t)
	g, fs := revocationProject(t, old, true)
	list, signature := old.list(t, 4, func(l *revocation.List) { l.Tool = "oldname" })
	require.NoError(t, afero.WriteFile(fs, revocationFile(pluginfeature.RevocationListFile), list, 0o600))
	require.NoError(t, afero.WriteFile(fs, revocationFile(pluginfeature.RevocationSignatureFile), signature, 0o600))

	change := planList(next.list(t, 1))
	change.Authority = []byte(next.public)

	_, err := g.PlanPluginRevocation(change)
	require.NoError(t, err)
}

func TestPlanPluginRevocation_TheAuthorityOnItsOwn(t *testing.T) {
	t.Parallel()

	authority, other := newListSigner(t), newListSigner(t)

	project := func(t *testing.T, embedded bool, files map[string]string) *Generator {
		t.Helper()

		g, fs := revocationProject(t, authority, true)
		if !embedded {
			require.NoError(t, fs.Remove(revocationFile(pluginfeature.RevocationAuthorityFile)))
		}

		for name, body := range files {
			require.NoError(t, afero.WriteFile(fs, revocationFile(name), []byte(body), 0o600))
		}

		return g
	}

	change := func(key string) PluginRevocationChange { return PluginRevocationChange{Authority: []byte(key)} }

	plan, err := project(t, false, nil).PlanPluginRevocation(change(authority.public))
	require.NoError(t, err, "a project that never had one")
	require.NoError(t, plan.Write())
	assert.Equal(t, []string{pluginfeature.RevocationDir + "/" + pluginfeature.RevocationAuthorityFile}, plan.Added)

	plan, err = project(t, true, nil).PlanPluginRevocation(change(other.public))
	require.NoError(t, err, "nothing was ever revoked, so there is nothing to carry over")
	require.NoError(t, plan.Write())

	site := map[string]string{pluginfeature.RevocationURLFile: "https://keys.phpboyscout.uk/x\n"}

	plan, err = project(t, true, site).PlanPluginRevocation(change("untrusted comment: the same key\n" + authority.public + "\n"))
	require.NoError(t, err, "the same key again is no change")
	require.NoError(t, plan.Write())
	assert.Empty(t, plan.Added)

	_, err = project(t, true, site).PlanPluginRevocation(change(other.public))
	require.ErrorIs(t, err, ErrPluginRevocationNewKey, "the keys site may revoke what the project has no copy of")
	assert.Contains(t, errors.FlattenHints(err), "--revocation-list")

	_, err = project(t, true, nil).PlanPluginRevocation(change("not a key"))
	require.ErrorIs(t, err, ErrPluginRevocationKey)

	_, err = project(t, true, map[string]string{pluginfeature.RevocationAuthorityFile: "junk"}).PlanPluginRevocation(change(other.public))
	require.ErrorIs(t, err, ErrPluginRevocationEmbedded)
	assert.Contains(t, errors.FlattenHints(err), "from version control")
}

// An embedded list whose key has gone cannot be checked for what it revokes.
func TestPlanPluginRevocation_RefusesANewKeyWhenTheOldOneIsMissing(t *testing.T) {
	t.Parallel()

	old, next := newListSigner(t), newListSigner(t)
	g, fs := revocationProject(t, old, true)
	list, signature := old.list(t, 1)
	require.NoError(t, afero.WriteFile(fs, revocationFile(pluginfeature.RevocationListFile), list, 0o600))
	require.NoError(t, afero.WriteFile(fs, revocationFile(pluginfeature.RevocationSignatureFile), signature, 0o600))
	require.NoError(t, fs.Remove(revocationFile(pluginfeature.RevocationAuthorityFile)))

	change := planList(next.list(t, 2))
	change.Authority = []byte(next.public)

	_, err := g.PlanPluginRevocation(change)
	require.ErrorIs(t, err, ErrPluginRevocationEmbedded)
	assert.Contains(t, err.Error(), pluginfeature.RevocationAuthorityFile)
}

func TestPluginRevocationPlan_PutsTheOldAuthorityBackWhenTheListCannotBeWritten(t *testing.T) {
	t.Parallel()

	old, next := newListSigner(t), newListSigner(t)
	g, fs := revocationProject(t, old, true)

	plan, err := g.PlanPluginRevocation(planList(old.list(t, 1)))
	require.NoError(t, err)
	require.NoError(t, plan.Write())

	g.props.FS = renameFailing{Fs: fs, target: filepath.Clean(revocationFile(pluginfeature.RevocationListFile))}

	change := planList(next.list(t, 2))
	change.Authority = []byte(next.public)
	plan, err = g.PlanPluginRevocation(change)
	require.NoError(t, err)
	require.Error(t, plan.Write())

	got, err := afero.ReadFile(fs, revocationFile(pluginfeature.RevocationAuthorityFile))
	require.NoError(t, err)
	assert.Equal(t, old.public+"\n", string(got))
}
