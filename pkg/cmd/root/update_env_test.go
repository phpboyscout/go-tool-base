package root

import (
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/phpboyscout/go/config"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// An update variable reaches its key when the config file does not name the key. Otherwise an
// underscore in a key no lower layer defines reads as a separator, and the
// variable lands on a key nothing reads (#300).
func TestUpdateVariables_ReachKeysTheFileOmits(t *testing.T) {
	set := map[string]string{
		setup.ConfigKeyUpdateRequireSignature:          "false",
		setup.ConfigKeyUpdateRequireChecksum:           "true",
		setup.ConfigKeyUpdateRequireExternalCrosscheck: "true",
		setup.ConfigKeyUpdateKeySource:                 "external",
		setup.ConfigKeyUpdateExternalKeyEmail:          "release@tool.invalid",
		setup.ConfigKeyUpdateCheckInterval:             "3h",
		setup.ConfigKeyUpdateChecksumAssetName:         "SUMS",
		setup.ConfigKeyUpdateSignatureAssetName:        "SUMS.sig",
	}

	for key, value := range set {
		t.Setenv("MYTOOL_"+strings.ToUpper(strings.ReplaceAll(key, ".", "_")), value)
	}

	signing := p.SigningConfig{RequireSignature: p.BoolPtr(true)}
	view := buildUpdateStore(t, signing)

	for key, value := range set {
		assert.Equal(t, value, view.GetString(key), key)
	}

	assert.False(t, setup.RequireSignature(view, signing), "the variable switches the tool's baseline off")
}

// The shipped blanks are not a setting: with neither the file nor a variable naming a key, each
// requirement is the tool's baseline.
func TestUpdateKeys_ShippedBlanksLeaveTheToolsBaseline(t *testing.T) {
	signing := p.SigningConfig{RequireSignature: p.BoolPtr(true), KeySource: "embedded", ExternalKeyEmail: "keys@tool.invalid"}
	view := buildUpdateStore(t, signing)

	assert.True(t, setup.RequireSignature(view, signing))
	assert.Equal(t, "embedded", setup.KeySource(view, signing))
	assert.Equal(t, "keys@tool.invalid", setup.ExternalKeyEmail(view, signing))
}

func buildUpdateStore(t *testing.T, signing p.SigningConfig) *config.View {
	t.Helper()

	// What init writes: no signing keys.
	fs := afero.NewMemMapFs()
	require.NoError(t, afero.WriteFile(fs, "/etc/mytool/config.yaml", []byte("log:\n  level: info\n"), 0o600))

	props := &p.Props{
		Tool:   p.Tool{Name: "mytool", EnvPrefix: "MYTOOL", Signing: signing},
		Logger: logger.NewNoop(),
		FS:     fs,
		Assets: p.NewAssets(),
	}

	store, err := buildConfigStore(t.Context(), ConfigLoadOptions{Props: props, CfgPaths: []string{"/etc/mytool/config.yaml"}})
	require.NoError(t, err)

	return store.View()
}
