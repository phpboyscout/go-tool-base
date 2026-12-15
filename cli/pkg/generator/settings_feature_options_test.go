package generator

import (
	"context"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
)

// TestSetting_FeatureOptions pins spec 0227 D6: features.<feature>.<option>
// is addressed before the struct walk, and the root follows the write.
func TestSetting_FeatureOptions(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	g, fs, _ := newPerimeterTestProject(t, settingsManifest)

	got, err := g.GetSetting("features.mcp.mode")
	require.NoError(t, err)
	assert.Equal(t, []string{"compact"}, got, "an option never set reads as its default")

	require.NoError(t, g.SetSetting(ctx, "features.mcp.mode", []string{"direct"}))

	m, err := g.loadManifest()
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"mode": "direct"}, FeatureOptionsOf(m.Properties.Features)["mcp"])
	assert.True(t, featureEnabledIn(m.Properties.Features, "mcp"), "creating the entry keeps mcp on")

	root, err := afero.ReadFile(fs, "/work/pkg/cmd/root/cmd.go")
	require.NoError(t, err)
	assert.Contains(t, string(root), "MCPDirect", "the root is regenerated with the mode")

	got, err = g.GetSetting("properties.features.mcp.mode")
	require.NoError(t, err)
	assert.Equal(t, []string{"direct"}, got)

	require.NoError(t, g.UnsetSetting(ctx, "features.mcp.mode"))

	m, err = g.loadManifest()
	require.NoError(t, err)
	assert.Empty(t, FeatureOptionsOf(m.Properties.Features))

	root, err = afero.ReadFile(fs, "/work/pkg/cmd/root/cmd.go")
	require.NoError(t, err)
	assert.NotContains(t, string(root), "MCPDirect")
}

func TestSetting_FeatureOptionsRefused(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	g, _, _ := newPerimeterTestProject(t, settingsManifest)

	require.ErrorIs(t, g.SetSetting(ctx, "features.mcp.mode", []string{"chatty"}), scaffold.ErrBadValue)
	require.ErrorIs(t, g.SetSetting(ctx, "features.mcp.volume", []string{"11"}), scaffold.ErrUnknownOption)
	require.ErrorIs(t, g.SetSetting(ctx, "features.ai.mode", []string{"x"}), ErrNoFeatureOptions)
	require.ErrorIs(t, g.SetSetting(ctx, "features.mcp.mode", []string{"direct", "compact"}), ErrInvalidInput)
	require.ErrorIs(t, g.SetSetting(ctx, "features.mcp", []string{"x"}), ErrSettingReadOnly,
		"a path that is not feature.option is still properties.features")
}
