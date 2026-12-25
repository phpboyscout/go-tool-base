package enable

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/errors"
	minisign "gitlab.com/phpboyscout/go/signing-minisign"
	"gitlab.com/phpboyscout/go/signing-trust/revocation"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	pluginfeature "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
)

const (
	signedHostManifest = "properties:\n  name: tool\n  module_path: github.com/acme/tool\n  signing:\n    enabled: true\n" +
		"commands:\n  - name: post\n    description: publish\n"
	signedNoUpdateManifest = "properties:\n  name: tool\n  module_path: github.com/acme/tool\n  signing:\n    enabled: true\n" +
		"  features:\n    - name: update\n      enabled: false\n" +
		"commands:\n  - name: post\n    description: publish\n"
	keysSite = "https://keys.phpboyscout.uk/tool/plugin-revocations.json"
)

var revokedSince = time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)

// writeRevocationList writes a list at epoch signed by a new authority
// key, with its signature beside it, and embeds the key in the project.
func writeRevocationList(t *testing.T, fs afero.Fs, src string, epoch uint64) {
	t.Helper()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	key, err := minisign.NewPublicKey(pub)
	require.NoError(t, err)
	require.NoError(t, afero.WriteFile(fs, "/work/"+pluginfeature.RevocationDir+"/"+pluginfeature.RevocationAuthorityFile, []byte(key.Encode()+"\n"), 0o600))

	authority, err := revocation.NewAuthority(key.Encode())
	require.NoError(t, err)

	var (
		previous        *revocation.List
		list, signature []byte
	)

	for e := uint64(1); e <= epoch; e++ {
		list, signature, err = revocation.Sign(priv, revocation.List{
			Schema: revocation.Schema, Tool: "tool", Epoch: e, IssuedAt: time.Now(),
			Keys: []revocation.Key{{Fingerprint: "A713E165DA3C4C18412B36EF2CC7C9E5524A60E3", Since: revokedSince}},
		}, previous)
		require.NoError(t, err)

		previous, err = authority.Verify("tool", list, signature)
		require.NoError(t, err)
	}

	require.NoError(t, afero.WriteFile(fs, src, list, 0o600))
	require.NoError(t, afero.WriteFile(fs, src+".minisig", signature, 0o600))
}

func TestEnablePlugins_EmbedsARevocationList(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	p := newTestProps(fs)
	writeProject(t, fs, signedHostManifest)
	writeKey(t, fs, "/keys/plugin-key.asc", pluginEntity(t, "plugins@acme.test"))
	writeRevocationList(t, fs, "/lists/revoke.json", 2)

	_, err := runPlugins(t, p, "--public-key", "/keys/plugin-key.asc", "--revocation-list", "/lists/revoke.json")
	require.NoError(t, err)

	dir := "/work/" + pluginfeature.RevocationDir + "/"
	assert.Equal(t, readFile(t, fs, "/lists/revoke.json"), readFile(t, fs, dir+pluginfeature.RevocationListFile))
	assert.Equal(t, readFile(t, fs, "/lists/revoke.json.minisig"), readFile(t, fs, dir+pluginfeature.RevocationSignatureFile))
	assert.True(t, featureEnabled(t, p, "plugins"))

	root := readFile(t, fs, "/work/pkg/cmd/root/cmd.go")
	for _, accessor := range []string{"PluginRevocationAuthority()", "PluginRevocationList()", "PluginRevocationListSignature()", "PluginRevocationListURL()"} {
		assert.Contains(t, root, accessor, "the root always wires the revocation accessors")
	}

	_, err = runPlugins(t, p)
	require.NoError(t, err, "a re-run without the flag keeps the list")
	assert.Equal(t, readFile(t, fs, "/lists/revoke.json"), readFile(t, fs, dir+pluginfeature.RevocationListFile))
}

func TestEnablePlugins_RecordsTheKeysSite(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		manifest string
		notice   bool
	}{
		"with the update check":    {manifest: signedHostManifest},
		"without the update check": {manifest: signedNoUpdateManifest, notice: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fs := afero.NewMemMapFs()
			p := newTestProps(fs)
			log := logger.NewBuffer()
			p.Logger = log
			writeProject(t, fs, tc.manifest)
			writeRevocationList(t, fs, "/lists/revoke.json", 1)

			_, err := runPlugins(t, p, "--revocation-url", keysSite)
			require.NoError(t, err)
			assert.Equal(t, keysSite+"\n", readFile(t, fs, "/work/"+pluginfeature.RevocationDir+"/"+pluginfeature.RevocationURLFile))
			assert.Equal(t, tc.notice, log.Contains("only by plugin trust"))
		})
	}
}

func TestEnablePlugins_WarnsThatAnUnverifiedHostReadsNoList(t *testing.T) {
	t.Parallel()

	const warning = "reads no plugin revocation list"

	for name, tc := range map[string]struct {
		args  []string
		warns bool
	}{
		"a list":                    {[]string{"--allow-unverified", "--no-key", "--revocation-list", "/lists/revoke.json"}, true},
		"a keys site":               {[]string{"--allow-unverified", "--no-key", "--revocation-url", keysSite}, true},
		"an authority":              {[]string{"--allow-unverified", "--no-key", "--revocation-authority", "/work/" + pluginfeature.RevocationDir + "/" + pluginfeature.RevocationAuthorityFile}, true},
		"no list":                   {[]string{"--allow-unverified", "--no-key"}, false},
		"a list, verification kept": {[]string{"--revocation-list", "/lists/revoke.json"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fs := afero.NewMemMapFs()
			p := newTestProps(fs)
			log := logger.NewBuffer()
			p.Logger = log
			writeProject(t, fs, signedNoUpdateManifest)
			writeRevocationList(t, fs, "/lists/revoke.json", 1)

			_, err := runPlugins(t, p, tc.args...)
			require.NoError(t, err)
			assert.Equal(t, tc.warns, log.Contains(warning))
			assert.False(t, tc.warns && log.Contains("only by plugin trust"), "nothing fetches it")
		})
	}
}

func TestEnablePlugins_RefusesRevocationFlags(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		manifest string
		args     []string
		want     error
		hint     string
	}{
		"a list without release signing": {
			manifest: hostManifest, args: []string{"--revocation-list", "/lists/revoke.json"},
			want: generator.ErrPluginRevocationAuthority, hint: "gtb enable signing",
		},
		"a keys site without release signing": {
			manifest: hostManifest, args: []string{"--revocation-url", keysSite},
			want: generator.ErrPluginRevocationAuthority, hint: "gtb enable signing",
		},
		"an authority without release signing": {
			manifest: hostManifest, args: []string{"--revocation-authority", "/work/" + pluginfeature.RevocationDir + "/" + pluginfeature.RevocationAuthorityFile},
			want: generator.ErrPluginRevocationAuthority, hint: "gtb enable signing",
		},
		"an authority file that is not there": {
			manifest: signedHostManifest, args: []string{"--revocation-authority", "/nowhere.pub"},
			want: afero.ErrFileNotFound,
		},
		"an empty keys site": {
			manifest: signedHostManifest, args: []string{"--revocation-url", ""},
			want: ErrPluginFlags, hint: pluginfeature.RevocationDir,
		},
		"a keys site the host would not fetch": {
			manifest: signedHostManifest, args: []string{"--revocation-url", "http://keys.phpboyscout.uk/x"},
			want: pluginfeature.ErrRevocationURL,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fs := afero.NewMemMapFs()
			p := newTestProps(fs)
			writeProject(t, fs, tc.manifest)
			writeRevocationList(t, fs, "/lists/revoke.json", 1)

			_, err := runPlugins(t, p, append([]string{"--allow-unverified", "--no-key"}, tc.args...)...)
			require.ErrorIs(t, err, tc.want)
			assert.Contains(t, errors.FlattenHints(err), tc.hint)
			assert.False(t, featureEnabled(t, p, "plugins"), "nothing is enabled")

			for _, name := range []string{pluginfeature.RevocationListFile, pluginfeature.RevocationURLFile} {
				exists, _ := afero.Exists(fs, "/work/"+pluginfeature.RevocationDir+"/"+name)
				assert.False(t, exists, "nothing is written")
			}
		})
	}
}
