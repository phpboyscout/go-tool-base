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

	pluginfeature "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/pluginkeys"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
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

	rotated, err := g.PlanPluginKeys(PluginKeyChange{Keys: map[string][]byte{"plugin-v2.asc": other}})
	require.NoError(t, err)
	assert.Len(t, rotated.Keys, 2, "a rotation embeds both keys")

	email, err := rotated.Email()
	require.NoError(t, err)
	assert.Equal(t, "plugins@example.test", email)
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
