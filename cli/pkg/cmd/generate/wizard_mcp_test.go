package generate

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// modeKey is the feature options page's field for the mcp mode.
const modeKey = "feature-option-mcp.mode"

// TestWizard_MCPPage pins spec 0202 D9 and spec 0227 D6: the mode is the mcp
// feature's option, asked on the feature options page with the feature
// selected; the surface list is asked on a revisit only and clears when the
// feature is unticked, while the feature's options are kept.
func TestWizard_MCPPage(t *testing.T) {
	t.Parallel()

	t.Run("asks the mode with the feature", func(t *testing.T) {
		t.Parallel()

		o := &SkeletonOptions{Features: []string{"update", "mcp"}}
		f, m := startWizard(o)
		m = driveUntilKey(f, m, o, modeKey)
		require.Equal(t, modeKey, f.GetFocusedField().GetKey())

		m = typeAnswer(m, "↓")
		finishWizard(t, f, m)
		require.NoError(t, o.afterWizard())
		assert.Equal(t, map[string]map[string]string{"mcp": {"mode": string(props.MCPDirect)}}, o.FeatureOptions)
	})

	t.Run("asks the mode of a feature ticked in the wizard", func(t *testing.T) {
		t.Parallel()

		o := &SkeletonOptions{Features: []string{"update"}}
		f, m := startWizard(o)
		m = driveUntilKey(f, m, o, "features")
		require.Equal(t, "features", f.GetFocusedField().GetKey())

		m = typeAnswer(m, strings.Repeat("↓", slices.Index(generator.SelectableFeatures, "mcp"))+"x")
		m = driveUntilKey(f, m, o, modeKey)
		require.Equal(t, modeKey, f.GetFocusedField().GetKey(), "the page exists for a feature ticked after the form was built")
		assert.Contains(t, o.Features, "mcp")

		m = typeAnswer(m, "↓")
		finishWizard(t, f, m)
		require.NoError(t, o.afterWizard())
		assert.Equal(t, map[string]map[string]string{"mcp": {"mode": string(props.MCPDirect)}}, o.FeatureOptions)
	})

	// ValidateOrPrompt takes --feature-option before the wizard and checks
	// it after, the order these steps follow.
	t.Run("the flag is the page's starting value, and the page's answer wins", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct {
			keys []tea.KeyPressMsg
			want map[string]map[string]string
		}{
			"accepted": {want: map[string]map[string]string{"mcp": {"mode": string(props.MCPDirect)}}},
			"changed":  {keys: []tea.KeyPressMsg{codeKeypress(tea.KeyUp)}, want: map[string]map[string]string{}},
		} {
			o := &SkeletonOptions{Features: []string{"update", "mcp"}, featureOptionArgs: []string{"mcp.mode=direct"}}
			require.NoError(t, o.takeFeatureOptionArgs(), name)

			f, m := startWizard(o)
			m = driveUntilKey(f, m, o, modeKey)
			require.Equal(t, modeKey, f.GetFocusedField().GetKey(), name)
			assert.Equal(t, string(props.MCPDirect), f.GetFocusedField().GetValue(), "%s: the page opens on the flag's value", name)

			for _, k := range tc.keys {
				m, _ = m.Update(k)
			}

			finishWizard(t, f, m)
			require.NoError(t, o.afterWizard(), name)
			require.NoError(t, o.validateFeatureSelection(), name)
			assert.Equal(t, tc.want, o.FeatureOptions, name)
		}
	})

	t.Run("a flag for a feature unticked in the wizard is refused", func(t *testing.T) {
		t.Parallel()

		o := &SkeletonOptions{Features: []string{"update"}, featureOptionArgs: []string{"mcp.mode=direct"}}
		require.NoError(t, o.takeFeatureOptionArgs())
		require.Error(t, o.validateFeatureSelection())
	})

	t.Run("an answer at the default records nothing", func(t *testing.T) {
		t.Parallel()

		o := &SkeletonOptions{Features: []string{"update", "mcp"},
			FeatureOptions: map[string]map[string]string{"mcp": {"mode": string(props.MCPDirect)}}}
		f, m := startWizard(o)
		m = driveUntilKey(f, m, o, modeKey)
		m, _ = m.Update(codeKeypress(tea.KeyUp))
		finishWizard(t, f, m)
		require.NoError(t, o.afterWizard())
		assert.Empty(t, o.FeatureOptions, "compact is the default, so the stored direct is removed")
	})

	t.Run("hidden without the feature, which keeps its options", func(t *testing.T) {
		t.Parallel()

		direct := map[string]map[string]string{"mcp": {"mode": string(props.MCPDirect)}}
		o := &SkeletonOptions{Features: []string{"update"}, FeatureOptions: direct, MCPExposed: []string{"post"}}
		f, m := startWizard(o)
		m = driveUntilKey(f, m, o, modeKey)
		assert.NotEqual(t, modeKey, f.GetFocusedField().GetKey())

		for i := 0; i < 20 && f.State != huh.StateCompleted; i++ {
			m, _ = advance(f, m)
		}

		require.Equal(t, huh.StateCompleted, f.State)
		require.NoError(t, o.afterWizard())
		assert.Equal(t, direct, o.FeatureOptions)
		assert.Empty(t, o.MCPExposed)
	})

	t.Run("the surface is asked on a revisit only", func(t *testing.T) {
		t.Parallel()

		choices := []mcpCommandChoice{{Path: "post", Exposed: true}, {Path: "post/due", Exposed: false}}

		first := &SkeletonOptions{Features: []string{"update", "mcp"}, mcpCommands: choices}
		f, m := startWizard(first)
		driveUntilKey(f, m, first, "mcp-surface")
		assert.NotEqual(t, "mcp-surface", f.GetFocusedField().GetKey(), "no command exists on a first run")

		again := &SkeletonOptions{Name: "tool", Repo: "org/tool", ForgeBackend: "github", hosted: true,
			Features: []string{"update", "mcp"}, revisit: true, mcpCommands: choices, MCPExposed: []string{"post"}}
		f, m = startWizard(again)
		m = driveUntilKey(f, m, again, modeKey)
		m, ok := advance(f, m)
		require.True(t, ok)
		require.Equal(t, "mcp-surface", f.GetFocusedField().GetKey())

		_, ok = advance(f, m)
		require.True(t, ok)
		assert.Equal(t, []string{"post"}, again.MCPExposed, "the pre-ticked surface is kept when accepted")
		assert.Empty(t, again.mcpSurfaceChanges())
	})
}

// TestMCPCommandChoices: the walk resolves each command's effective exposure
// the way the generated markers do, joins slash paths, and leaves a protected
// command out.
func TestMCPCommandChoices(t *testing.T) {
	t.Parallel()

	off, on := false, true
	commands := []generator.ManifestCommand{
		{Name: "post", MCPEnabled: &off, Commands: []generator.ManifestCommand{
			{Name: "due"},
			{Name: "now", MCPEnabled: &on},
		}},
		{Name: "status"},
		{Name: "danger", Protected: &on},
	}

	assert.Equal(t, []mcpCommandChoice{
		{Path: "post", Exposed: false},
		{Path: "post/due", Exposed: false},
		{Path: "post/now", Exposed: true},
		{Path: "status", Exposed: true},
	}, mcpCommandChoices(commands))
}

// TestMCPSurfaceChanges: only a changed tick becomes a change, and nothing
// changes when the feature is off.
func TestMCPSurfaceChanges(t *testing.T) {
	t.Parallel()

	o := &SkeletonOptions{Features: []string{"mcp"},
		mcpCommands: []mcpCommandChoice{{Path: "post", Exposed: true}, {Path: "status", Exposed: false}, {Path: "same", Exposed: true}},
		MCPExposed:  []string{"status", "same"}}

	assert.Equal(t, []mcpSurfaceChange{{Path: "post", Exposed: false}, {Path: "status", Exposed: true}}, o.mcpSurfaceChanges())
	assert.Equal(t, "mcp surface: post withheld", mcpSurfaceChange{Path: "post"}.describe())
	assert.Equal(t, "mcp surface: status exposed", mcpSurfaceChange{Path: "status", Exposed: true}.describe())

	o.Features = nil
	assert.Empty(t, o.mcpSurfaceChanges())
}

const revisitManifestWithCommands = revisitManifestHead +
	"commands:\n  - name: post\n    description: post\n  - name: status\n    description: status\n"

func revisitProjectWithCommands(t *testing.T) (*props.Props, afero.Fs) {
	t.Helper()

	return revisitProjectFrom(t, revisitManifestWithCommands)
}

// TestWizardRun_Surface: a revisit that unticks a command records mcp_enabled
// false through the same setter as gtb disable mcp <path>, and a dry run
// names the change and writes nothing (spec 0202 D9).
func TestWizardRun_Surface(t *testing.T) {
	t.Parallel()

	t.Run("applies the surface", func(t *testing.T) {
		t.Parallel()

		p, _ := revisitProjectWithCommands(t)
		o := &WizardOptions{Path: "/work", runForm: func(so *SkeletonOptions) error {
			require.Equal(t, []string{"post", "status"}, so.MCPExposed, "both exposed before")
			so.MCPExposed = []string{"status"}

			return so.afterWizard()
		}}

		require.NoError(t, o.Run(context.Background(), p, &bytes.Buffer{}))

		m, err := generator.New(p, &generator.Config{Path: "/work"}).LoadManifest()
		require.NoError(t, err)
		require.NotNil(t, m.Commands[0].MCPEnabled)
		assert.False(t, *m.Commands[0].MCPEnabled, "post is withheld")
		assert.Nil(t, m.Commands[1].MCPEnabled, "status is untouched")
	})

	t.Run("a kept cmd.go fails the run and stops no other change", func(t *testing.T) {
		t.Parallel()

		p, fs := revisitProjectWithCommands(t)

		require.NoError(t, fs.MkdirAll("/work/pkg/cmd/post", 0o755))
		require.NoError(t, afero.WriteFile(fs, "/work/pkg/cmd/post/cmd.go", []byte("package post\n"), 0o644))
		require.NoError(t, afero.WriteFile(fs, "/work/.gtb/ignore", []byte("pkg/cmd/post/cmd.go\n"), 0o644))

		o := &WizardOptions{Path: "/work", runForm: func(so *SkeletonOptions) error {
			so.MCPExposed = nil

			return so.afterWizard()
		}}

		err := o.Run(context.Background(), p, &bytes.Buffer{})
		require.ErrorIs(t, err, generator.ErrCommandFileKept)
		require.ErrorContains(t, err, "post")

		status, err := afero.ReadFile(fs, "/work/pkg/cmd/status/cmd.go")
		require.NoError(t, err)
		assert.Contains(t, string(status), "setup.ExcludeFromMCP(cmd)")

		m, err := generator.New(p, &generator.Config{Path: "/work"}).LoadManifest()
		require.NoError(t, err)
		require.NotNil(t, m.Commands[0].MCPEnabled)
		assert.False(t, *m.Commands[0].MCPEnabled, "the decision is recorded")
	})

	t.Run("dry run names the change and writes nothing", func(t *testing.T) {
		t.Parallel()

		p, _ := revisitProjectWithCommands(t)
		o := &WizardOptions{Path: "/work", DryRun: true, runForm: func(so *SkeletonOptions) error {
			so.MCPExposed = []string{"status"}
			so.FeatureOptions = map[string]map[string]string{"mcp": {"mode": string(props.MCPDirect)}}

			return so.afterWizard()
		}}

		var out bytes.Buffer
		require.NoError(t, o.Run(context.Background(), p, &out))
		assert.Contains(t, out.String(), "mcp surface: post withheld")
		assert.Contains(t, out.String(), "features.mcp.mode: compact -> direct")

		m, err := generator.New(p, &generator.Config{Path: "/work"}).LoadManifest()
		require.NoError(t, err)
		assert.Nil(t, m.Commands[0].MCPEnabled)
		assert.Empty(t, generator.FeatureOptionsOf(m.Properties.Features))
	})
}
