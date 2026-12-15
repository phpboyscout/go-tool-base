package generator

import (
	"context"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
	mcpfeature "gitlab.com/phpboyscout/go-tool-base/pkg/mcp/feature"
	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
)

// mcpScaffolds are the specs a root gets from the mcp feature at mode, or
// none for an empty mode.
func mcpScaffolds(t *testing.T, mode string) []scaffold.Spec {
	t.Helper()

	if mode == "" {
		return nil
	}

	spec, err := mcpfeature.Feature{}.Spec(map[string]string{"mode": mode})
	require.NoError(t, err)

	return []scaffold.Spec{spec}
}

func renderRootWithMode(t *testing.T, mode string) string {
	t.Helper()

	src, err := renderRoot(t, templates.SkeletonRootData{Name: "tool", Description: "d", Scaffolds: mcpScaffolds(t, mode)})
	require.NoError(t, err)

	return src
}

// recoveredMode is the mode option recovery reads from a root.
func recoveredMode(src string) string {
	return FeatureOptionsOf(recoverFeatureOptions(nil, readRootView([]byte(src))))["mcp"]["mode"]
}

func TestSkeletonRoot_RendersDirectModeOnly(t *testing.T) {
	t.Parallel()

	assert.Contains(t, renderRootWithMode(t, "direct"), "props.MCPConfig{Mode: props.MCPDirect}")
	assert.NotContains(t, renderRootWithMode(t, "compact"), "MCPConfig", "compact renders nothing so existing roots already say compact")
	assert.NotContains(t, renderRootWithMode(t, ""), "MCPConfig")
}

func TestRecovery_ReadsTheMCPModeBack(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "direct", recoveredMode(renderRootWithMode(t, "direct")))
	assert.Empty(t, recoveredMode(renderRootWithMode(t, "compact")))
}

// Spec 0227 D8: the mode moved onto the mcp feature, and a manifest that
// still sets the old field is refused rather than read as compact.
func TestManifest_RefusesTheOldMCPMode(t *testing.T) {
	t.Parallel()

	for mode, hint := range map[string]string{
		"direct":   "gtb set features.mcp.mode direct",
		"compact":  "Compact is the default",
		"sideways": "sideways was never a mode",
	} {
		fs := afero.NewMemMapFs()
		manifest := "properties:\n  name: t\n  mcp:\n    mode: " + mode + "\n"
		require.NoError(t, afero.WriteFile(fs, "/m.yaml", []byte(manifest), 0o644))

		_, err := DecodeManifestFile(fs, "/m.yaml")
		require.ErrorIs(t, err, ErrMCPModeMoved, mode)
		assert.Contains(t, errors.FlattenHints(err), hint)
		assert.Contains(t, errors.FlattenHints(err), "v0.x-feature-options.md")
	}
}

func TestRegenerateManifest_RefusesTheOldMCPMode(t *testing.T) {
	t.Parallel()

	g, fs, _ := newPerimeterTestProject(t, settingsManifest)
	manifest, err := afero.ReadFile(fs, ManifestPathFor(g.config.Path))
	require.NoError(t, err)

	old := strings.Replace(string(manifest), "properties:\n", "properties:\n  mcp:\n    mode: direct\n", 1)
	require.NoError(t, afero.WriteFile(fs, ManifestPathFor(g.config.Path), []byte(old), 0o644))

	require.ErrorIs(t, g.RegenerateManifest(context.Background()), ErrMCPModeMoved)
}

func TestSetSetting_TheOldMCPModePathIsGone(t *testing.T) {
	t.Parallel()

	g, _, _ := newPerimeterTestProject(t, settingsManifest)

	require.ErrorIs(t, g.SetSetting(context.Background(), "mcp.mode", []string{"direct"}), ErrUnknownSetting)
}
