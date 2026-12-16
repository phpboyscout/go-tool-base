package generate

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/internal/exectest"
	"gitlab.com/phpboyscout/go-tool-base/internal/formtest"
	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/pluginkeys"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func armoredPluginKey(t *testing.T, private bool) []byte {
	t.Helper()

	e, err := openpgp.NewEntity("key", "", "plugins@acme.test", &packet.Config{Algorithm: packet.PubKeyAlgoEdDSA})
	require.NoError(t, err)

	var b bytes.Buffer

	blockType := openpgp.PublicKeyType
	if private {
		blockType = openpgp.PrivateKeyType
	}

	w, err := armor.Encode(&b, blockType, nil)
	require.NoError(t, err)

	if private {
		require.NoError(t, e.SerializePrivate(w, nil))
	} else {
		require.NoError(t, e.Serialize(w))
	}

	require.NoError(t, w.Close())

	return b.Bytes()
}

func TestSigillumRuns(t *testing.T) {
	t.Parallel()

	out := filepath.Join("/tmp", "out")
	mintTail := []string{"--name", "tool plugins", "--email", "plugins@acme.test", "--output", filepath.Join(out, "plugin-key.asc")}

	kms := sigillumRuns(pluginKeyChoice{How: keyMintKMS, KeyID: "alias/plugins", Email: "plugins@acme.test"}, "tool", out)
	assert.Equal(t, [][]string{append([]string{"keys", "mint", "--backend", "aws-kms", "--key-id", "alias/plugins"}, mintTail...)}, kms)

	pem := sigillumRuns(pluginKeyChoice{How: keyMintPEM, KeyID: "/keys/p.pem", Email: "plugins@acme.test"}, "tool", out)
	assert.Equal(t, [][]string{append([]string{"keys", "mint", "--backend", "local", "--key-id", "/keys/p.pem"}, mintTail...)}, pem)

	gen := sigillumRuns(pluginKeyChoice{How: keyGenerate, PrivateOutput: "/safe/p.pem", Email: "plugins@acme.test"}, "tool", out)
	require.Len(t, gen, 2, "generate, then mint from the generated private half")
	assert.Equal(t, []string{"keys", "generate", "--algorithm", "rsa"}, gen[0][:4])
	assert.Contains(t, gen[0], "/safe/p.pem")
	assert.Equal(t, append([]string{"keys", "mint", "--backend", "local", "--key-id", "/safe/p.pem"}, mintTail...), gen[1])

	assert.Empty(t, sigillumRuns(pluginKeyChoice{How: keySkip}, "tool", out))
}

func TestCheckPrivateOutput_RefusesAPathInsideTheProject(t *testing.T) {
	t.Parallel()

	require.ErrorIs(t, checkPrivateOutput("/work/tool", "/work/tool/keys/p.pem"), ErrPrivateKeyInProject)
	require.ErrorIs(t, checkPrivateOutput("/work/tool", "/work/tool/p.pem"), ErrPrivateKeyInProject)
	require.NoError(t, checkPrivateOutput("/work/tool", "/work/tool-keys/p.pem"))
	require.NoError(t, checkPrivateOutput("/work/tool", "/home/me/.tool-plugin-key.pem"))
	require.NoError(t, checkPrivateOutput("/work/tool", "/work/..p.pem"))
}

func TestReadPluginKeys(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	require.NoError(t, afero.WriteFile(fs, "/keys/plugin.asc", armoredPluginKey(t, false), 0o644))
	require.NoError(t, afero.WriteFile(fs, "/keys/private.asc", armoredPluginKey(t, true), 0o644))

	o := &SkeletonOptions{Features: []string{"plugins"}, PluginKeys: []string{"/keys/plugin.asc"}}
	keys, err := o.readPluginKeys(fs)
	require.NoError(t, err)
	assert.Contains(t, keys, "plugin.asc")

	_, err = (&SkeletonOptions{Features: []string{"plugins"}, PluginKeys: []string{"/keys/private.asc"}}).readPluginKeys(fs)
	require.ErrorIs(t, err, pluginkeys.ErrNotPublicKey)

	_, err = (&SkeletonOptions{Features: []string{"init"}, PluginKeys: []string{"/keys/plugin.asc"}}).readPluginKeys(fs)
	require.ErrorIs(t, err, ErrPluginKeyWithoutPlugins)
}

// fakeSigillum writes key to the path after --output, as sigillum keys mint does.
func fakeSigillum(t *testing.T, key []byte, log *[]string) func(context.Context, string, ...string) *exec.Cmd {
	t.Helper()

	src := filepath.Join(t.TempDir(), "minted.asc")
	require.NoError(t, os.WriteFile(src, key, 0o600))

	return func(ctx context.Context, name string, args ...string) *exec.Cmd {
		*log = append(*log, name+" "+strings.Join(args, " "))
		out := args[slices.Index(args, "--output")+1]

		return exec.CommandContext(ctx, "cp", src, out)
	}
}

func TestMakePluginKey_RunsSigillumAndChecksWhatItMade(t *testing.T) {
	t.Parallel()

	var log []string

	key := armoredPluginKey(t, false)
	runner := pluginKeyRunner{lookPath: exectest.FakeLookPath("/usr/bin/sigillum"), command: fakeSigillum(t, key, &log)}

	got, err := runner.makePluginKey(context.Background(),
		pluginKeyChoice{How: keyMintKMS, KeyID: "alias/plugins", Email: "plugins@acme.test"}, "tool", io.Discard)
	require.NoError(t, err)
	assert.Equal(t, key, got)
	require.Len(t, log, 1)
	assert.True(t, strings.HasPrefix(log[0], "sigillum keys mint --backend aws-kms --key-id alias/plugins"))

	bad := pluginKeyRunner{command: fakeSigillum(t, armoredPluginKey(t, true), &log)}
	_, err = bad.makePluginKey(context.Background(),
		pluginKeyChoice{How: keyMintPEM, KeyID: "/k.pem", Email: "plugins@acme.test"}, "tool", io.Discard)
	require.ErrorIs(t, err, pluginkeys.ErrNotPublicKey, "a private key sigillum wrote is never embedded")

	failing := pluginKeyRunner{command: exectest.FailCommand()}
	_, err = failing.makePluginKey(context.Background(),
		pluginKeyChoice{How: keyMintKMS, KeyID: "x", Email: "plugins@acme.test"}, "tool", io.Discard)
	require.Error(t, err)
}

func TestCanOfferPluginKey(t *testing.T) {
	t.Parallel()

	person := &props.Props{IO: formtest.AccessibleTTY(formtest.Answers())}
	sigillumFound := pluginKeyRunner{lookPath: exectest.FakeLookPath("/usr/bin/sigillum")}

	o := &SkeletonOptions{Features: []string{"plugins"}, pluginKeys: sigillumFound}
	assert.True(t, o.canOfferPluginKey(person))

	o = &SkeletonOptions{Features: []string{"plugins"}, pluginKeys: pluginKeyRunner{lookPath: exectest.MissingLookPath()}}
	assert.False(t, o.canOfferPluginKey(person), "no sigillum, no offer")

	o = &SkeletonOptions{Features: []string{"init"}, pluginKeys: sigillumFound}
	assert.False(t, o.canOfferPluginKey(person), "no plugins, no offer")

	o = &SkeletonOptions{Features: []string{"plugins"}, shared: &SharedFlags{DryRun: true}, pluginKeys: sigillumFound}
	assert.False(t, o.canOfferPluginKey(person), "a dry run makes nothing")

	o = &SkeletonOptions{Features: []string{"plugins"}, pluginKeys: sigillumFound,
		FeatureOptions: map[string]map[string]string{"plugins": {"verification": "off"}}}
	assert.False(t, o.canOfferPluginKey(person), "an unverified host needs no key")

	o = &SkeletonOptions{Features: []string{"plugins"}, pluginKeys: sigillumFound}
	assert.False(t, o.canOfferPluginKey(&props.Props{IO: props.StdIO{Stdin: strings.NewReader("")}}), "nobody to ask")
}

func TestResolvePluginKeys_MintsTheChosenKey(t *testing.T) {
	t.Parallel()

	var log []string

	key := armoredPluginKey(t, false)
	p := &props.Props{FS: afero.NewMemMapFs(), IO: formtest.AccessibleTTY(formtest.Answers("1", "alias/plugins", "plugins@acme.test"))}
	o := &SkeletonOptions{Name: "tool", Path: "/work/tool", Features: []string{"plugins"}, pluginKeys: pluginKeyRunner{
		lookPath: exectest.FakeLookPath("/usr/bin/sigillum"), command: fakeSigillum(t, key, &log),
	}}

	keys, err := o.resolvePluginKeys(context.Background(), p)
	require.NoError(t, err)
	assert.Equal(t, map[string][]byte{"plugin-key.asc": key}, keys)
	require.Len(t, log, 1)
	assert.Contains(t, log[0], "--backend aws-kms --key-id alias/plugins --name tool plugins --email plugins@acme.test")
}

func TestResolvePluginKeys_SkipLeavesTheHostKeyless(t *testing.T) {
	t.Parallel()

	p := &props.Props{FS: afero.NewMemMapFs(), IO: formtest.AccessibleTTY(formtest.Answers("4"))}
	o := &SkeletonOptions{Name: "tool", Path: "/work/tool", Features: []string{"plugins"}, pluginKeys: pluginKeyRunner{
		lookPath: exectest.FakeLookPath("/usr/bin/sigillum"), command: exectest.FailCommand(),
	}}

	keys, err := o.resolvePluginKeys(context.Background(), p)
	require.NoError(t, err)
	assert.Empty(t, keys)
}
