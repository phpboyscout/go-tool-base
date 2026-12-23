package generate

import (
	"bytes"
	"context"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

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
		refreshMCPOptions(o)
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

	t.Run("the surface is asked on a first run, with the default built-ins ticked", func(t *testing.T) {
		t.Parallel()

		first := &SkeletonOptions{Features: []string{"update", "mcp"}}
		f, m := startWizard(first)
		m = driveUntilKey(f, m, first, modeKey)
		m, ok := advance(f, m)
		require.True(t, ok)
		require.Equal(t, "mcp-surface", f.GetFocusedField().GetKey())

		_, ok = advance(f, m)
		require.True(t, ok)
		assert.Contains(t, first.MCPExposed, "version")
		assert.NotContains(t, first.MCPExposed, "update", "a built-in that changes something is off by default")
		require.NoError(t, first.afterWizard())
		require.NoError(t, first.settleMCPLists())
		assert.Empty(t, first.mcpWithholdList)
		assert.Empty(t, first.mcpEnableList)
	})

	t.Run("an answer before the page catches up with the features is refused", func(t *testing.T) {
		t.Parallel()

		o := &SkeletonOptions{Features: []string{"update", "mcp"}}
		f, m := startWizard(o)
		m = driveUntilKey(f, m, o, "features")
		require.Equal(t, "features", f.GetFocusedField().GetKey())

		m, _ = m.Update(keypress('g'))
		for range slices.Index(generator.SelectableFeatures, "telemetry") {
			m, _ = m.Update(keypress('j'))
		}

		m, _ = m.Update(keypress('x'))
		m = driveUntilKey(f, m, o, "mcp-surface")
		require.Equal(t, "mcp-surface", f.GetFocusedField().GetKey())

		_, ok := advance(f, m)
		assert.False(t, ok)
		assert.ErrorIs(t, f.GetFocusedField().Error(), ErrMCPPageLoading)
	})
}

// TestWizard_MCPPageTypedAhead runs the page in a real bubbletea program,
// which the drive above cannot: huh refreshes the options in a command. Every
// key arrives in one read, so the first Enter on the page lands before the
// refresh, as type-ahead does.
func TestWizard_MCPPageTypedAhead(t *testing.T) {
	t.Parallel()

	o := &SkeletonOptions{Features: []string{"update", "mcp"}}
	features := huh.NewMultiSelect[string]().Key("features").
		Options(huh.NewOption("update", "update"), huh.NewOption("mcp", "mcp"), huh.NewOption("telemetry", "telemetry")).
		Value(&o.Features)
	form := huh.NewForm(huh.NewGroup(features), o.mcpGroup()).
		WithInput(&pacedInput{reads: []string{"jjx\r\r", "\r"}, gap: 300 * time.Millisecond}).
		WithOutput(io.Discard)

	done := make(chan error, 1)
	go func() { done <- form.Run() }()

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("the form did not complete")
	}

	assert.Contains(t, o.MCPExposed, "telemetry/status", "a default offered after the features changed is ticked")
	assert.Contains(t, o.MCPExposed, "version")
}

// refreshMCPOptions stands in for huh's options refresh, a command the drive
// does not run, so the page accepts an answer after the features changed.
func refreshMCPOptions(o *SkeletonOptions) {
	o.mcpOptions()
}

// pacedInput hands each read to huh after gap, then repeats the last one. The
// page refuses an Enter until its options refresh, and a loaded machine can take
// longer than one gap to do that.
type pacedInput struct {
	reads []string
	gap   time.Duration
}

func (p *pacedInput) Read(b []byte) (int, error) {
	time.Sleep(p.gap)
	n := copy(b, p.reads[0])

	if len(p.reads) > 1 {
		p.reads = p.reads[1:]
	}

	return n, nil
}

// TestMCPCommandChoices: a generated command is on only when its own entry
// enables it and no withheld path covers it, and one a rule covers is listed as
// protected.
func TestMCPCommandChoices(t *testing.T) {
	t.Parallel()

	off, on := false, true
	commands := []generator.ManifestCommand{
		{Name: "post", MCPEnabled: &on, Commands: []generator.ManifestCommand{
			{Name: "due"},
			{Name: "now", MCPEnabled: &on},
		}},
		{Name: "status", MCPEnabled: &off},
		{Name: "vault", MCPEnabled: &on, Commands: []generator.ManifestCommand{{Name: "seal", MCPEnabled: &on}}},
		{Name: "danger", MCPEnabled: &on},
	}

	fs := afero.NewMemMapFs()
	require.NoError(t, afero.WriteFile(fs, "/work/.gtb/ignore", []byte("pkg/cmd/danger/*\n"), 0o644))

	assert.Equal(t, []mcpCommandChoice{
		{Path: "post", On: true},
		{Path: "post/due"},
		{Path: "post/now", On: true},
		{Path: "status"},
		{Path: "vault"},
		{Path: "vault/seal"},
		{Path: "danger", On: true, Protected: true},
	}, mcpCommandChoices(commands, generator.LoadIgnoreRules(fs, "/work"), []string{"vault"}))
}

// TestMCPSurfaceChanges: only a changed tick becomes a change, a protected
// command is never one, and nothing changes when the feature is off.
func TestMCPSurfaceChanges(t *testing.T) {
	t.Parallel()

	o := &SkeletonOptions{Features: []string{"mcp", "update", "doctor"},
		mcpCommands: []mcpCommandChoice{{Path: "post", On: true}, {Path: "status"}, {Path: "same", On: true}, {Path: "kept", Protected: true}},
		MCPWithhold: []string{"doctor"}, MCPEnable: []string{"update"}}

	for _, c := range o.mcpOffered() {
		if c.On {
			o.MCPExposed = append(o.MCPExposed, c.Path)
		}
	}

	assert.Contains(t, o.MCPExposed, "update")
	assert.NotContains(t, o.MCPExposed, "doctor")
	assert.Empty(t, o.mcpSurfaceChanges(), "the ticks as loaded change nothing")

	o.MCPExposed = append(slices.DeleteFunc(o.MCPExposed, func(p string) bool { return p == "post" || p == "update" }), "status", "kept", "doctor")

	assert.ElementsMatch(t, []mcpSurfaceChange{
		{Path: "post"}, {Path: "status", Exposed: true}, {Path: "doctor", Exposed: true}, {Path: "update"},
	}, o.mcpSurfaceChanges())
	assert.Equal(t, "mcp surface: post withheld", mcpSurfaceChange{Path: "post"}.describe())
	assert.Equal(t, "mcp surface: status exposed", mcpSurfaceChange{Path: "status", Exposed: true}.describe())

	o.Features = nil
	assert.Empty(t, o.mcpSurfaceChanges())
}

// TestSettleMCPLists: the page decides what it offered, and a flag decides
// the rest.
func TestSettleMCPLists(t *testing.T) {
	t.Parallel()

	t.Run("without the page, the flags decide", func(t *testing.T) {
		t.Parallel()

		o := &SkeletonOptions{Features: []string{"mcp", "update", "doctor"}, MCPEnable: []string{"update", "vault/seal"}, MCPWithhold: []string{"doctor"}}
		require.NoError(t, o.settleMCPLists())
		assert.Equal(t, []string{"doctor"}, o.mcpWithholdList)
		assert.Equal(t, []string{"update", "vault/seal"}, o.mcpEnableList)
	})

	t.Run("with the page, a tick beats the flag and the flag keeps what was not offered", func(t *testing.T) {
		t.Parallel()

		o := &SkeletonOptions{Features: []string{"mcp", "update", "doctor"}, MCPEnable: []string{"update", "vault/seal"}, mcpAsked: true,
			MCPExposed: []string{"version"}}
		require.NoError(t, o.settleMCPLists())
		assert.Equal(t, []string{"doctor"}, o.mcpWithholdList)
		assert.Equal(t, []string{"vault/seal"}, o.mcpEnableList)
	})

	t.Run("a built-in of an unselected feature is refused", func(t *testing.T) {
		t.Parallel()

		o := &SkeletonOptions{Features: []string{"mcp"}, MCPEnable: []string{"telemetry/status"}}
		require.ErrorIs(t, o.settleMCPLists(), generator.ErrMCPBuiltinFeatureOff)
	})

	t.Run("the plugin command is refused, its feature selected or not", func(t *testing.T) {
		t.Parallel()

		for _, features := range [][]string{{"mcp"}, {"mcp", "plugins"}} {
			o := &SkeletonOptions{Features: features, MCPEnable: []string{"plugin/trust"}}
			require.ErrorIs(t, o.settleMCPLists(), generator.ErrMCPKeptOff)
		}
	})

	t.Run("the plugin command is not offered", func(t *testing.T) {
		t.Parallel()

		o := &SkeletonOptions{Features: []string{"mcp", "plugins"}}
		for _, choice := range o.mcpOffered() {
			assert.NotEqual(t, "plugin/trust", choice.Path)
			assert.NotEqual(t, "plugin", choice.Path)
		}
	})
}

const revisitManifestWithCommands = revisitManifestHead +
	"commands:\n  - name: post\n    description: post\n  - name: status\n    description: status\n"

func revisitProjectWithCommands(t *testing.T) (*props.Props, afero.Fs) {
	t.Helper()

	return revisitProjectFrom(t, revisitManifestWithCommands)
}

// TestWizardRun_Surface: a revisit's changed ticks go through the same setter
// as gtb enable mcp and gtb disable mcp, and a dry run names the change and
// writes nothing (spec 0232 D6).
func TestWizardRun_Surface(t *testing.T) {
	t.Parallel()

	t.Run("applies the surface", func(t *testing.T) {
		t.Parallel()

		p, _ := revisitProjectWithCommands(t)
		o := &WizardOptions{Path: "/work", runForm: func(so *SkeletonOptions) error {
			assert.NotContains(t, so.MCPExposed, "post", "a generated command is off until enabled")
			assert.Contains(t, so.MCPExposed, "doctor", "a read-only built-in is on by default")
			so.MCPExposed = append(slices.DeleteFunc(so.MCPExposed, func(path string) bool { return path == "doctor" }), "post", "update")

			return so.afterWizard()
		}}

		require.NoError(t, o.Run(context.Background(), p, &bytes.Buffer{}))

		m, err := generator.New(p, &generator.Config{Path: "/work"}).LoadManifest()
		require.NoError(t, err)
		require.NotNil(t, m.Commands[0].MCPEnabled)
		assert.True(t, *m.Commands[0].MCPEnabled, "post is enabled")
		assert.Nil(t, m.Commands[1].MCPEnabled, "status is untouched")
		assert.Equal(t, []string{"doctor"}, m.Properties.MCP.Withhold)
		assert.Equal(t, []string{"update"}, m.Properties.MCP.Enable)
	})

	t.Run("a command a rule covers is left alone and stops no other change", func(t *testing.T) {
		t.Parallel()

		p, fs := revisitProjectWithCommands(t)

		require.NoError(t, fs.MkdirAll("/work/pkg/cmd/post", 0o755))
		require.NoError(t, afero.WriteFile(fs, "/work/pkg/cmd/post/cmd.go", []byte("package post\n"), 0o644))
		require.NoError(t, afero.WriteFile(fs, "/work/.gtb/ignore", []byte("pkg/cmd/post/cmd.go\n"), 0o644))

		o := &WizardOptions{Path: "/work", runForm: func(so *SkeletonOptions) error {
			so.MCPExposed = append(so.MCPExposed, "post", "status")

			return so.afterWizard()
		}}

		require.NoError(t, o.Run(context.Background(), p, &bytes.Buffer{}))

		status, err := afero.ReadFile(fs, "/work/pkg/cmd/status/cmd.go")
		require.NoError(t, err)
		assert.Contains(t, string(status), "setup.IncludeInMCP(cmd)")

		m, err := generator.New(p, &generator.Config{Path: "/work"}).LoadManifest()
		require.NoError(t, err)
		assert.Nil(t, m.Commands[0].MCPEnabled, "the wizard never offered it")
	})

	t.Run("dry run names the change and writes nothing", func(t *testing.T) {
		t.Parallel()

		p, _ := revisitProjectWithCommands(t)
		o := &WizardOptions{Path: "/work", DryRun: true, runForm: func(so *SkeletonOptions) error {
			so.MCPExposed = append(so.MCPExposed, "post")
			so.FeatureOptions = map[string]map[string]string{"mcp": {"mode": string(props.MCPDirect)}}

			return so.afterWizard()
		}}

		var out bytes.Buffer
		require.NoError(t, o.Run(context.Background(), p, &out))
		assert.Contains(t, out.String(), "mcp surface: post exposed")
		assert.Contains(t, out.String(), "features.mcp.mode: compact -> direct")

		m, err := generator.New(p, &generator.Config{Path: "/work"}).LoadManifest()
		require.NoError(t, err)
		assert.Nil(t, m.Commands[0].MCPEnabled)
		assert.Empty(t, generator.FeatureOptionsOf(m.Properties.Features))
	})
}
