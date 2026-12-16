package enable

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	pluginfeature "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
)

const hostManifest = "properties:\n  name: tool\n  module_path: github.com/acme/tool\ncommands:\n  - name: post\n    description: publish\n"

func pluginEntity(t *testing.T, email string) *openpgp.Entity {
	t.Helper()

	e, err := openpgp.NewEntity("key", "", email, &packet.Config{Algorithm: packet.PubKeyAlgoEdDSA})
	require.NoError(t, err)

	return e
}

func writeKey(t *testing.T, fs afero.Fs, path string, e *openpgp.Entity) []byte {
	t.Helper()

	var b bytes.Buffer
	w, err := armor.Encode(&b, openpgp.PublicKeyType, nil)
	require.NoError(t, err)
	require.NoError(t, e.Serialize(w))
	require.NoError(t, w.Close())
	require.NoError(t, afero.WriteFile(fs, path, b.Bytes(), 0o644))

	return b.Bytes()
}

func writeEndorsement(t *testing.T, fs afero.Fs, path string, signer, partner *openpgp.Entity) {
	t.Helper()

	var b bytes.Buffer
	fp := strings.ToUpper(hex.EncodeToString(partner.PrimaryKey.Fingerprint))
	require.NoError(t, openpgp.ArmoredDetachSign(&b, signer, strings.NewReader(fp), nil))
	require.NoError(t, afero.WriteFile(fs, path, b.Bytes(), 0o644))
}

func runPlugins(t *testing.T, p *props.Props, args ...string) (string, error) {
	t.Helper()

	var out bytes.Buffer

	cmd := NewCmdEnablePlugins(p).Command
	cmd.SetOut(&out)
	cmd.SetArgs(append([]string{"--path", "/work"}, args...))

	err := cmd.Execute()

	return out.String(), err
}

func pluginOptions(t *testing.T, p *props.Props) map[string]string {
	t.Helper()

	options, err := generator.New(p, &generator.Config{Path: "/work"}).FeatureOptions(string(pluginfeature.ID))
	require.NoError(t, err)

	return options
}

func TestEnablePlugins_EmbedsTheKeyAndTurnsTheHostOn(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	p := newTestProps(fs)
	writeProject(t, fs, hostManifest)
	key := writeKey(t, fs, "/keys/plugin-key.asc", pluginEntity(t, "plugins@acme.test"))

	out, err := runPlugins(t, p, "--public-key", "/keys/plugin-key.asc", "--key-source", "both")
	require.NoError(t, err)
	assert.Contains(t, out, "sigillum keys wkd --domain <your-domain> --email plugins@acme.test")
	assert.NotContains(t, out, "sigillum keys mint", "a host with a key needs none minted")

	assert.Equal(t, string(key), readFile(t, fs, "/work/"+pluginfeature.TrustKeysDir+"/plugin-key.asc"))
	assert.True(t, featureEnabled(t, p, "plugins"))
	assert.Equal(t, "both", pluginOptions(t, p)[pluginfeature.OptionKeySource])
	assert.Contains(t, readFile(t, fs, "/work/pkg/cmd/root/cmd.go"), `const pluginKeySource = "both"`)

	_, err = runPlugins(t, p, "--public-key", "/keys/plugin-key.asc")
	require.NoError(t, err, "the same key again is no change")
	assert.Equal(t, "both", pluginOptions(t, p)[pluginfeature.OptionKeySource], "a re-run keeps what it is not given")
}

func TestEnablePlugins_WithNoKeyPrintsTheSigillumCommands(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	p := newTestProps(fs)
	writeProject(t, fs, hostManifest)

	out, err := runPlugins(t, p, "--backend", "local", "--key-id", "plugin.pem", "--email", "plugins@acme.test")
	require.NoError(t, err)
	assert.Contains(t, out, `sigillum keys mint --backend local --key-id plugin.pem`)
	assert.Contains(t, out, `--name "tool plugins" --email plugins@acme.test --output plugin-key.asc`)
	assert.Contains(t, out, "gtb enable plugins --public-key plugin-key.asc")
	assert.True(t, featureEnabled(t, p, "plugins"), "a keyless host is enabled, and refuses its plugins (spec 0223 D71)")
}

func TestEnablePlugins_AddsAnEndorsedPartner(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	p := newTestProps(fs)
	writeProject(t, fs, hostManifest)

	plugin := pluginEntity(t, "plugins@acme.test")
	partner := pluginEntity(t, "plugins@partner.test")
	writeKey(t, fs, "/keys/plugin.asc", plugin)
	writeKey(t, fs, "/keys/partner.asc", partner)
	writeEndorsement(t, fs, "/keys/partner.sig", plugin, partner)

	_, err := runPlugins(t, p, "--public-key", "/keys/plugin.asc")
	require.NoError(t, err)

	_, err = runPlugins(t, p, "--partner", "/keys/partner.asc", "--endorsement", "/keys/partner.sig")
	require.NoError(t, err, "a re-run endorses against the key already embedded")

	exists, _ := afero.Exists(fs, "/work/"+pluginfeature.TrustKeysDir+"/partners/partner.asc.endorsement")
	assert.True(t, exists)
}

func TestEnablePlugins_Refuses(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		args []string
		want error
	}{
		"--no-key with verification on":    {[]string{"--no-key"}, ErrPluginFlags},
		"--no-key with a key":              {[]string{"--no-key", "--allow-unverified", "--public-key", "/keys/plugin.asc"}, ErrPluginFlags},
		"a partner without an endorsement": {[]string{"--public-key", "/keys/plugin.asc", "--partner", "/keys/partner.asc"}, ErrPluginFlags},
		"an email the key does not carry":  {[]string{"--public-key", "/keys/plugin.asc", "--email", "other@acme.test"}, generator.ErrPluginKeyEmail},
		"external with no shared email":    {[]string{"--public-key", "/keys/plugin.asc", "--public-key", "/keys/other.asc", "--key-source", "external"}, generator.ErrPluginKeyEmail},
		"a key source outside the choices": {[]string{"--key-source", "dns"}, scaffold.ErrBadValue},
		"an email that is not one address": {[]string{"--email", "Plugins <plugins@acme.test>"}, ErrPluginFlags},
		"a backend sigillum lacks":         {[]string{"--backend", "gpg"}, ErrInvalidBackend},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fs := afero.NewMemMapFs()
			p := newTestProps(fs)
			writeProject(t, fs, hostManifest)
			writeKey(t, fs, "/keys/plugin.asc", pluginEntity(t, "plugins@acme.test"))
			writeKey(t, fs, "/keys/other.asc", pluginEntity(t, "other@acme.test"))
			writeKey(t, fs, "/keys/partner.asc", pluginEntity(t, "plugins@partner.test"))

			_, err := runPlugins(t, p, tc.args...)
			require.ErrorIs(t, err, tc.want)

			assert.False(t, featureEnabled(t, p, "plugins"), "a refusal changes nothing")

			exists, _ := afero.DirExists(fs, "/work/"+pluginfeature.TrustKeysDir)
			assert.False(t, exists, "a refusal writes no key")
		})
	}
}

func TestEnablePlugins_AllowUnverifiedWithNoKey(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	p := newTestProps(fs)
	writeProject(t, fs, hostManifest)

	out, err := runPlugins(t, p, "--allow-unverified", "--no-key")
	require.NoError(t, err)
	assert.Empty(t, out, "a keyless host on purpose is not told to mint one")
	assert.Equal(t, pluginfeature.VerificationOff, pluginOptions(t, p)[pluginfeature.OptionVerification])
	assert.Contains(t, readFile(t, fs, "/work/pkg/cmd/root/cmd.go"), "const pluginsUnverified = true")
}

func TestEnablePlugins_UnverifiedHostIsNotToldToMintAKey(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	p := newTestProps(fs)
	writeProject(t, fs, hostManifest)

	_, err := runPlugins(t, p, "--allow-unverified", "--no-key")
	require.NoError(t, err)

	out, err := runPlugins(t, p)
	require.NoError(t, err)
	assert.Empty(t, out, "a host that runs plugins unchecked refuses none for want of a key")
}
