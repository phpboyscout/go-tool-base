package generator

import (
	"bytes"
	"context"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	pluginfeature "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/pluginkeys"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

func pgpEntity(t *testing.T, email string) *openpgp.Entity {
	t.Helper()

	e, err := openpgp.NewEntity("key", "", email, &packet.Config{Algorithm: packet.PubKeyAlgoEdDSA})
	require.NoError(t, err)

	return e
}

func pgpPublic(t *testing.T, e *openpgp.Entity) []byte {
	t.Helper()

	var b bytes.Buffer
	w, err := armor.Encode(&b, openpgp.PublicKeyType, nil)
	require.NoError(t, err)
	require.NoError(t, e.Serialize(w))
	require.NoError(t, w.Close())

	return b.Bytes()
}

func pgpEndorse(t *testing.T, signer, partner *openpgp.Entity) []byte {
	t.Helper()

	fp := strings.ToUpper(hex.EncodeToString(partner.PrimaryKey.Fingerprint))

	var b bytes.Buffer
	require.NoError(t, openpgp.ArmoredDetachSign(&b, signer, strings.NewReader(fp), nil))

	return b.Bytes()
}

func pluginTestGenerator(t *testing.T) (*Generator, afero.Fs) {
	t.Helper()

	fs := afero.NewMemMapFs()

	return New(&props.Props{FS: fs}, &Config{Path: "/proj"}), fs
}

func TestPlanPluginKeys_AddsAKeyOnceAndRefusesADifferentOne(t *testing.T) {
	t.Parallel()

	g, fs := pluginTestGenerator(t)
	key := pgpPublic(t, pgpEntity(t, "plugins@example.test"))

	plan, err := g.PlanPluginKeys(PluginKeyChange{Keys: map[string][]byte{"plugin.asc": key}})
	require.NoError(t, err)
	require.NoError(t, plan.Write())
	assert.Equal(t, []string{pluginfeature.TrustKeysDir + "/plugin.asc"}, plan.Added)

	got, err := afero.ReadFile(fs, filepath.Join("/proj", pluginfeature.TrustKeysDir, "plugin.asc"))
	require.NoError(t, err)
	assert.Equal(t, key, got)

	again, err := g.PlanPluginKeys(PluginKeyChange{Keys: map[string][]byte{"plugin.asc": key}})
	require.NoError(t, err)
	require.NoError(t, again.Write())
	assert.Empty(t, again.Added, "the same key again is no change")
	assert.Len(t, again.Keys, 1)

	other := pgpPublic(t, pgpEntity(t, "plugins@example.test"))
	_, err = g.PlanPluginKeys(PluginKeyChange{Keys: map[string][]byte{"plugin.asc": other}})
	require.ErrorIs(t, err, ErrPluginFileDiffers, "a re-run only adds (spec 0223 D72)")
	require.ErrorContains(t, err, "plugins are already on with another key: "+pluginfeature.TrustKeysDir+"/plugin.asc")

	rotated, err := g.PlanPluginKeys(PluginKeyChange{Keys: map[string][]byte{"plugin-v2.asc": other}})
	require.NoError(t, err)
	assert.Len(t, rotated.Keys, 2, "a rotation embeds both keys")

	email, err := pluginkeys.Email(rotated.Keys)
	require.NoError(t, err)
	assert.Equal(t, "plugins@example.test", email)
}

// The person has just supplied the file, so a plain rule does not hold it back
// and a sealed one stops the run before a file is written (spec 0234 D3).
func TestPlanPluginKeys_OnlyASealedRuleRefusesASuppliedKey(t *testing.T) {
	t.Parallel()

	keys := map[string][]byte{
		"a.asc": pgpPublic(t, pgpEntity(t, "plugins@example.test")),
		"b.asc": pgpPublic(t, pgpEntity(t, "plugins@example.test")),
	}
	rule := pluginfeature.TrustKeysDir + "/b.asc"

	g, fs := pluginTestGenerator(t)
	require.NoError(t, afero.WriteFile(fs, "/proj/.gtb/ignore", []byte(rule+"\n"), DefaultFileMode))

	plan, err := g.PlanPluginKeys(PluginKeyChange{Keys: keys})
	require.NoError(t, err)
	require.NoError(t, plan.Write())
	assert.Len(t, plan.Added, 2)

	g, fs = pluginTestGenerator(t)
	require.NoError(t, afero.WriteFile(fs, "/proj/.gtb/ignore", []byte(rule+" sealed\n"), DefaultFileMode))

	_, err = g.PlanPluginKeys(PluginKeyChange{Keys: keys})
	require.ErrorContains(t, err, rule+" is sealed in .gtb/ignore")
}

func TestPlanPluginKeys_RefusesAKeyItCannotEmbed(t *testing.T) {
	t.Parallel()

	e := pgpEntity(t, "plugins@example.test")

	var private bytes.Buffer
	w, err := armor.Encode(&private, openpgp.PrivateKeyType, nil)
	require.NoError(t, err)
	require.NoError(t, e.SerializePrivate(w, nil))
	require.NoError(t, w.Close())

	for name, tc := range map[string]struct {
		file string
		key  []byte
		want error
	}{
		"a private key": {"plugin.asc", private.Bytes(), pluginkeys.ErrNotPublicKey},
		"not a key":     {"plugin.asc", []byte("hello"), pluginkeys.ErrNotPublicKey},
		"a path":        {"../plugin.asc", pgpPublic(t, e), ErrPluginKeyName},
		"not a .asc":    {"plugin.pub", pgpPublic(t, e), ErrPluginKeyName},
		"a dot file":    {".plugin.asc", pgpPublic(t, e), ErrPluginKeyName},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, fs := pluginTestGenerator(t)

			_, err := g.PlanPluginKeys(PluginKeyChange{Keys: map[string][]byte{tc.file: tc.key}})
			require.ErrorIs(t, err, tc.want)

			exists, _ := afero.DirExists(fs, filepath.Join("/proj", pluginfeature.TrustKeysDir))
			assert.False(t, exists, "a refused plan writes nothing")
		})
	}
}

func TestPlanPluginKeys_Partners(t *testing.T) {
	t.Parallel()

	plugin := pgpEntity(t, "plugins@example.test")
	partner := pgpEntity(t, "partner@example.test")
	keys := map[string][]byte{"plugin.asc": pgpPublic(t, plugin)}

	t.Run("an endorsed partner is written with its endorsement", func(t *testing.T) {
		t.Parallel()

		g, fs := pluginTestGenerator(t)
		endorsement := pgpEndorse(t, plugin, partner)

		plan, err := g.PlanPluginKeys(PluginKeyChange{Keys: keys, Partners: []PluginPartnerFiles{
			{Name: "acme", Key: pgpPublic(t, partner), Endorsement: endorsement},
		}})
		require.NoError(t, err)
		require.NoError(t, plan.Write())

		got, err := afero.ReadFile(fs, filepath.Join("/proj", pluginfeature.TrustKeysDir, "partners", "acme.asc.endorsement"))
		require.NoError(t, err)
		assert.Equal(t, endorsement, got)
		assert.Len(t, plan.Keys, 1, "a partner key is not a plugin key")
	})

	for name, tc := range map[string]struct {
		keys    map[string][]byte
		partner PluginPartnerFiles
		want    error
	}{
		"self-endorsed": {keys, PluginPartnerFiles{Name: "acme", Key: pgpPublic(t, partner), Endorsement: pgpEndorse(t, partner, partner)}, pluginkeys.ErrPartnerNotEndorsed},
		"no plugin key": {nil, PluginPartnerFiles{Name: "acme", Key: pgpPublic(t, partner), Endorsement: pgpEndorse(t, plugin, partner)}, ErrPluginNoKey},
		"a bad name":    {keys, PluginPartnerFiles{Name: "Acme", Key: pgpPublic(t, partner), Endorsement: pgpEndorse(t, plugin, partner)}, ErrPluginKeyName},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, _ := pluginTestGenerator(t)

			_, err := g.PlanPluginKeys(PluginKeyChange{Keys: tc.keys, Partners: []PluginPartnerFiles{tc.partner}})
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

func TestEnableFeatureWithOptions_OneWrite(t *testing.T) {
	t.Parallel()

	p := setupTestProject(t, "/proj")
	g := New(p, &Config{Path: "/proj"})

	require.NoError(t, g.EnableFeatureWithOptions(context.Background(), "plugins",
		map[string]string{pluginfeature.OptionKeySource: "both", pluginfeature.OptionVerification: "on"}))

	enabled, err := g.FeatureEnabled("plugins")
	require.NoError(t, err)
	assert.True(t, enabled)

	options, err := g.FeatureOptions("plugins")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{pluginfeature.OptionKeySource: "both", pluginfeature.OptionVerification: "on"}, options)

	root, err := afero.ReadFile(p.FS, "/proj/pkg/cmd/root/cmd.go")
	require.NoError(t, err)
	assert.Contains(t, string(root), `const pluginKeySource = "both"`)

	_, err = p.FS.Stat("/proj/cmd/test-project/plugins.go")
	require.NoError(t, err, "enabling writes the host's link")
}

func TestGenerateSkeleton_EmbedsThePluginKeys(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	p := &props.Props{FS: fs, Logger: logger.NewNoop(), Config: emptyTestStore(t)}
	g := New(p, &Config{})
	g.runCommand = func(_ context.Context, _, _ string, _ ...string) ([]byte, error) { return []byte("done"), nil }

	key := pgpPublic(t, pgpEntity(t, "plugins@example.test"))

	require.NoError(t, g.GenerateSkeleton(context.Background(), SkeletonConfig{
		Name: "tool", Repo: "acme/tool", Host: "github.com", Path: "/proj",
		Features:   []ManifestFeature{{Name: "plugins", Enabled: true}},
		PluginKeys: map[string][]byte{"plugin-key.asc": key},
	}))

	got, err := afero.ReadFile(fs, filepath.Join("/proj", pluginfeature.TrustKeysDir, "plugin-key.asc"))
	require.NoError(t, err)
	assert.Equal(t, key, got)
}

func TestGenerateSkeleton_RefusesKeysAnExternalHostCannotLookUp(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	p := &props.Props{FS: fs, Logger: logger.NewNoop(), Config: emptyTestStore(t)}
	g := New(p, &Config{})
	g.runCommand = func(_ context.Context, _, _ string, _ ...string) ([]byte, error) { return []byte("done"), nil }

	err := g.GenerateSkeleton(context.Background(), SkeletonConfig{
		Name: "tool", Repo: "acme/tool", Host: "github.com", Path: "/proj",
		Features: []ManifestFeature{{Name: "plugins", Enabled: true,
			Options: map[string]string{pluginfeature.OptionKeySource: "external"}}},
		PluginKeys: map[string][]byte{
			"a.asc": pgpPublic(t, pgpEntity(t, "a@example.test")),
			"b.asc": pgpPublic(t, pgpEntity(t, "b@example.test")),
		},
	})
	require.ErrorIs(t, err, ErrPluginKeyEmail)

	exists, _ := afero.DirExists(fs, "/proj")
	assert.False(t, exists, "a refused key is refused before the project is written")
}

func TestPlanPluginKeys_RefusesOneKeyUnderTwoNames(t *testing.T) {
	t.Parallel()

	g, _ := pluginTestGenerator(t)
	key := pgpPublic(t, pgpEntity(t, "plugins@example.test"))

	_, err := g.PlanPluginKeys(PluginKeyChange{Keys: map[string][]byte{"a.asc": key, "b.asc": key}})
	require.ErrorIs(t, err, setup.ErrDuplicateTrustKey, "a key embedded twice no longer matches its WKD bucket")
}

func TestPlanPluginKeys_ExternalKeySourceNeedsOneEmail(t *testing.T) {
	t.Parallel()

	keys := map[string][]byte{
		"a.asc": pgpPublic(t, pgpEntity(t, "a@example.test")),
		"b.asc": pgpPublic(t, pgpEntity(t, "b@example.test")),
	}

	for _, source := range []string{"external", "both"} {
		g, _ := pluginTestGenerator(t)

		_, err := g.PlanPluginKeys(PluginKeyChange{Keys: keys, KeySource: source})
		require.ErrorIs(t, err, ErrPluginKeyEmail, source)
	}

	g, _ := pluginTestGenerator(t)

	_, err := g.PlanPluginKeys(PluginKeyChange{Keys: keys, KeySource: props.PluginKeySourceDefault})
	require.NoError(t, err, "an embedded key source never looks the key up")
}

func TestReadPluginKeys(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	key := pgpPublic(t, pgpEntity(t, "plugins@example.test"))
	require.NoError(t, afero.WriteFile(fs, "/a/plugin", key, 0o644))
	require.NoError(t, afero.WriteFile(fs, "/b/plugin.asc", pgpPublic(t, pgpEntity(t, "plugins@example.test")), 0o644))
	require.NoError(t, afero.WriteFile(fs, "/c/not-a-key.asc", []byte("hello"), 0o644))

	keys, err := ReadPluginKeys(fs, []string{"/a/plugin"})
	require.NoError(t, err)
	assert.Equal(t, map[string][]byte{"plugin.asc": key}, keys)

	_, err = ReadPluginKeys(fs, []string{"/a/plugin", "/b/plugin.asc"})
	require.ErrorIs(t, err, ErrPluginKeyName, "two keys under one name")

	_, err = ReadPluginKeys(fs, []string{"/c/not-a-key.asc"})
	require.ErrorIs(t, err, pluginkeys.ErrNotPublicKey)
}
