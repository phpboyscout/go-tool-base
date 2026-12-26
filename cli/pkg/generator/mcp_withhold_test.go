package generator

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

func TestManifestProperties_MCPWithhold_YAMLRoundTrip(t *testing.T) {
	t.Parallel()

	out, err := yaml.Marshal(ManifestProperties{Name: "t", MCP: ManifestMCP{Withhold: []string{"config/trust", "sign"}}})
	require.NoError(t, err)
	assert.Contains(t, string(out), "mcp:\n    withhold:\n        - config/trust\n        - sign\n")
	assert.NotContains(t, string(out), "mode:")

	var back ManifestProperties
	require.NoError(t, yaml.Unmarshal(out, &back))
	assert.Equal(t, []string{"config/trust", "sign"}, back.MCP.Withhold)

	bare, err := yaml.Marshal(ManifestProperties{Name: "t"})
	require.NoError(t, err)
	assert.NotContains(t, string(bare), "mcp:")
}

func TestValidateMCPWithholdPath(t *testing.T) {
	t.Parallel()

	// import and options are refused as generated command names, but an
	// attached command can carry either.
	for _, ok := range []string{"sign", "config/trust", "keys/import", "options", "a/b/c", "key_s/pub-lish"} {
		require.NoError(t, ValidateMCPWithholdPath(ok), ok)
	}

	for _, bad := range []string{
		"", " ", "/sign", "sign/", "config//trust", "Sign", "config/Trust",
		"config.trust", "config trust", "sign\n", "../sign", "config\\trust", "1sign",
	} {
		require.ErrorIs(t, ValidateMCPWithholdPath(bad), ErrInvalidInput, "%q", bad)
	}
}

func TestValidateManifest_ChecksEachWithheldPath(t *testing.T) {
	t.Parallel()

	g, _, _ := newPerimeterTestProject(t, settingsManifest)

	m, err := g.loadManifest()
	require.NoError(t, err)

	m.Properties.MCP.Withhold = []string{"sign", "config/trust"}
	require.NoError(t, ValidateManifest(m))

	m.Properties.MCP.Withhold = []string{"sign", "Config/Trust"}
	require.ErrorIs(t, ValidateManifest(m), ErrInvalidInput)
}

func renderRootWithMCP(t *testing.T, mode string, withhold ...string) string {
	t.Helper()

	src, err := renderRoot(t, templates.SkeletonRootData{Name: "tool", Description: "d", Scaffolds: mcpScaffolds(t, mode), MCPWithhold: withhold})
	require.NoError(t, err)

	return src
}

func TestSkeletonRoot_RendersTheWithholdList(t *testing.T) {
	t.Parallel()

	const list = `Withhold: []string{"config/trust", "sign"}`

	compact := renderRootWithMCP(t, "compact", "config/trust", "sign")
	assert.Contains(t, compact, "props.MCPConfig{"+list+"}")
	assert.NotContains(t, compact, "MCPDirect")

	unset := renderRootWithMCP(t, "", "config/trust", "sign")
	assert.Contains(t, unset, "props.MCPConfig{"+list+"}")

	direct := renderRootWithMCP(t, "direct", "config/trust", "sign")
	assert.Contains(t, direct, "props.MCPConfig{")
	assert.Contains(t, direct, "Mode:")
	assert.Contains(t, direct, "props.MCPDirect")
	assert.Contains(t, direct, list)

	assert.NotContains(t, renderRootWithMCP(t, "compact"), "MCPConfig", "compact with no list renders nothing")
	assert.NotContains(t, renderRootWithMCP(t, ""), "MCPConfig")
}

func TestExtractProperties_ReadsTheWithholdListBack(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		mode     string
		withhold []string
	}{
		{name: "compact with a list", withhold: []string{"config/trust", "sign"}},
		{name: "direct with a list", mode: "direct", withhold: []string{"sign"}},
		{name: "direct with no list", mode: "direct"},
		{name: "neither"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			fs := afero.NewMemMapFs()
			g := New(&props.Props{FS: fs, Logger: logger.NewNoop()}, &Config{Path: "/work"})

			path := "/work/pkg/cmd/root/cmd.go"
			require.NoError(t, afero.WriteFile(fs, path, []byte(renderRootWithMCP(t, tt.mode, tt.withhold...)), 0o644))

			properties, _, err := g.extractProjectProperties(path)
			require.NoError(t, err)
			assert.Equal(t, tt.withhold, properties.MCP.Withhold)

			src, err := afero.ReadFile(fs, path)
			require.NoError(t, err)
			assert.Equal(t, tt.mode, recoveredMode(string(src)))
		})
	}
}

func TestSkeletonRoot_RoundTripsTheEnableList(t *testing.T) {
	t.Parallel()

	for name, withhold := range map[string][]string{"alone": nil, "beside a withhold list": {"doctor"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			src, err := renderRoot(t, templates.SkeletonRootData{
				Name: "tool", Description: "d", Scaffolds: mcpScaffolds(t, ""),
				MCPWithhold: withhold, MCPEnable: []string{"config/set", "update"},
			})
			require.NoError(t, err)
			assert.Contains(t, src, `[]string{"config/set", "update"}`)

			fs := afero.NewMemMapFs()
			g := New(&props.Props{FS: fs, Logger: logger.NewNoop()}, &Config{Path: "/work"})

			path := "/work/pkg/cmd/root/cmd.go"
			require.NoError(t, afero.WriteFile(fs, path, []byte(src), 0o644))

			properties, _, err := g.extractProjectProperties(path)
			require.NoError(t, err)
			assert.Equal(t, []string{"config/set", "update"}, properties.MCP.Enable)
			assert.Equal(t, withhold, properties.MCP.Withhold)
		})
	}
}

func TestValidateManifest_ChecksEachEnabledPath(t *testing.T) {
	t.Parallel()

	g, _, _ := newPerimeterTestProject(t, settingsManifest)

	m, err := g.loadManifest()
	require.NoError(t, err)

	m.Properties.MCP.Enable = []string{"update", "config/set"}
	require.NoError(t, ValidateManifest(m))

	m.Properties.MCP.Enable = []string{"update", "Config/Set"}
	require.ErrorIs(t, ValidateManifest(m), ErrInvalidInput)
}

// The list has one way in and one way out, so gtb unset cannot clear it.
func TestSetSetting_RefusesTheWithholdList(t *testing.T) {
	t.Parallel()

	g, _, _ := newPerimeterTestProject(t, "properties:\n  name: mytool\n  mcp:\n    withhold:\n      - sign\n"+
		"release_source:\n  type: github\n  backend: github\n  host: github.com\n  owner: org\n  repo: mytool\n"+
		"version:\n  gtb: v1.0.0\n  go: \"1.26\"\ncommands: []\n")

	for _, path := range []string{"mcp.withhold", "properties.mcp.withhold"} {
		err := g.SetSetting(context.Background(), path, []string{"keys"})
		require.ErrorIs(t, err, ErrSettingReadOnly, path)
		assert.Contains(t, errors.FlattenHints(err), "gtb disable mcp <path>")

		require.ErrorIs(t, g.UnsetSetting(context.Background(), path), ErrSettingReadOnly, path)
	}

	m, err := g.loadManifest()
	require.NoError(t, err)
	assert.Equal(t, []string{"sign"}, m.Properties.MCP.Withhold)

	require.NoError(t, g.SetSetting(context.Background(), "features.mcp.mode", []string{"direct"}), "the mode stays settable")
}

func TestSetSetting_RefusesTheEnableList(t *testing.T) {
	t.Parallel()

	g, _, _ := newPerimeterTestProject(t, "properties:\n  name: mytool\n  mcp:\n    enable:\n      - update\n"+
		"release_source:\n  type: github\n  backend: github\n  host: github.com\n  owner: org\n  repo: mytool\n"+
		"version:\n  gtb: v1.0.0\n  go: \"1.26\"\ncommands: []\n")

	for _, path := range []string{"mcp.enable", "properties.mcp.enable"} {
		err := g.SetSetting(context.Background(), path, []string{"init"})
		require.ErrorIs(t, err, ErrSettingReadOnly, path)
		assert.Contains(t, errors.FlattenHints(err), "gtb enable mcp <path>")

		require.ErrorIs(t, g.UnsetSetting(context.Background(), path), ErrSettingReadOnly, path)
	}

	assert.Equal(t, []string{"update"}, enabledIn(t, g))
}

func withheldIn(t *testing.T, g *Generator) []string {
	t.Helper()

	m, err := g.loadManifest()
	require.NoError(t, err)

	return m.Properties.MCP.Withhold
}

func enabledIn(t *testing.T, g *Generator) []string {
	t.Helper()

	m, err := g.loadManifest()
	require.NoError(t, err)

	return m.Properties.MCP.Enable
}

func manifestSource(t *testing.T, fs afero.Fs) string {
	t.Helper()

	src, err := afero.ReadFile(fs, "/work/.gtb/manifest.yaml")
	require.NoError(t, err)

	return string(src)
}

func rootSource(t *testing.T, fs afero.Fs) string {
	t.Helper()

	src, err := afero.ReadFile(fs, "/work/pkg/cmd/root/cmd.go")
	require.NoError(t, err)

	return string(src)
}

func TestPlanMCPExposure_NamesWhatItCannotFind(t *testing.T) {
	t.Parallel()

	m := &Manifest{Commands: []ManifestCommand{{Name: "hello"}}}
	m.Properties.ExternalCommands = []ManifestExternalCommand{{Attach: []ManifestExternalAttach{{Name: "release"}}}}

	paths := []string{"hello", "doctor", "config", "release", "release/cut", "mcp", "mcp/start", "completion", "help", "helo", "hello/typo", "mcp/strat"}

	for _, exposed := range []bool{true, false} {
		m.Properties.Features = []ManifestFeature{{Name: "doctor", Enabled: true}, {Name: "config", Enabled: true}}

		plan, err := planMCPExposure(m, &IgnoreRules{}, paths, exposed)
		require.NoError(t, err)
		assert.Equal(t, []string{"helo", "hello/typo", "mcp/strat"}, plan.report.Unseen, "exposed=%v", exposed)
		assert.Subset(t, plan.report.Listed, plan.report.Unseen, "the decision is still recorded")
	}
}

func TestSetMCPExposure(t *testing.T) {
	t.Parallel()

	t.Run("a path gtb did not generate goes on the list, sorted, once", func(t *testing.T) {
		t.Parallel()

		g, fs, _ := newPerimeterTestProject(t, wizardManifest)

		report, err := g.SetMCPExposure(context.Background(), []string{"sign", "vault/seal"}, false, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Equal(t, MCPExposureReport{Tool: "mytool", Unseen: []string{"sign", "vault/seal"}, Listed: []string{"sign", "vault/seal"}}, report)
		assert.Equal(t, []string{"sign", "vault/seal"}, withheldIn(t, g))
		assert.Contains(t, rootSource(t, fs), `Withhold: []string{"sign", "vault/seal"}`)

		report, err = g.SetMCPExposure(context.Background(), []string{"sign", "keys"}, false, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Equal(t, MCPExposureReport{Tool: "mytool", Unseen: []string{"sign", "keys"}, Listed: []string{"keys"}, Unchanged: []string{"sign"}}, report)
		assert.Equal(t, []string{"keys", "sign", "vault/seal"}, withheldIn(t, g))
	})

	t.Run("a path under a listed one is still recorded", func(t *testing.T) {
		t.Parallel()

		g, _, _ := newPerimeterTestProject(t, wizardManifest)

		_, err := g.SetMCPExposure(context.Background(), []string{"keys"}, false, MCPExposureOptions{})
		require.NoError(t, err)

		report, err := g.SetMCPExposure(context.Background(), []string{"keys/publish"}, false, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Equal(t, []string{"keys/publish"}, report.Listed)
		assert.Equal(t, []string{"keys", "keys/publish"}, withheldIn(t, g))
	})

	t.Run("a generated command keeps its own entry and marker", func(t *testing.T) {
		t.Parallel()

		g, fs, _ := newPerimeterTestProject(t, wizardManifest)

		report, err := g.SetMCPExposure(context.Background(), []string{"hello", "sign"}, false, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Equal(t, MCPExposureReport{Tool: "mytool", Unseen: []string{"sign"}, Commands: []string{"hello"}, Listed: []string{"sign"}}, report)
		assert.Equal(t, []string{"sign"}, withheldIn(t, g), "hello is not on the list")

		m, err := g.loadManifest()
		require.NoError(t, err)
		require.NotNil(t, m.Commands[0].MCPEnabled)
		assert.False(t, *m.Commands[0].MCPEnabled)

		cmdGo, err := afero.ReadFile(fs, "/work/pkg/cmd/hello/cmd.go")
		require.NoError(t, err)
		assert.NotContains(t, string(cmdGo), "setup.IncludeInMCP(cmd)")

		report, err = g.SetMCPExposure(context.Background(), []string{"hello"}, true, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Equal(t, MCPExposureReport{Tool: "mytool", Commands: []string{"hello"}}, report)
		assert.Equal(t, []string{"sign"}, withheldIn(t, g))
	})

	t.Run("enable takes a listed path off the withhold list and puts it on the enable list", func(t *testing.T) {
		t.Parallel()

		g, fs, _ := newPerimeterTestProject(t, wizardManifest)

		_, err := g.SetMCPExposure(context.Background(), []string{"sign", "vault/seal"}, false, MCPExposureOptions{})
		require.NoError(t, err)

		report, err := g.SetMCPExposure(context.Background(), []string{"sign"}, true, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Equal(t, MCPExposureReport{Tool: "mytool", Unseen: []string{"sign"}, Listed: []string{"sign"}}, report)
		assert.Equal(t, []string{"vault/seal"}, withheldIn(t, g))
		assert.Equal(t, []string{"sign"}, enabledIn(t, g))
		assert.Contains(t, rootSource(t, fs), `Withhold: []string{"vault/seal"}`)
		assert.Contains(t, rootSource(t, fs), `Enable:   []string{"sign"}`)

		_, err = g.SetMCPExposure(context.Background(), []string{"vault/seal"}, true, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Empty(t, withheldIn(t, g))
		assert.Equal(t, []string{"sign", "vault/seal"}, enabledIn(t, g))
		assert.NotContains(t, manifestSource(t, fs), "withhold")

		_, err = g.SetMCPExposure(context.Background(), []string{"sign", "vault/seal"}, false, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Empty(t, withheldIn(t, g), "taking a path off the enable list turns it off")
		assert.Empty(t, enabledIn(t, g))
		assert.NotContains(t, rootSource(t, fs), "MCPConfig", "empty lists render nothing")
	})

	t.Run("enable under a listed ancestor fails, names it and writes nothing", func(t *testing.T) {
		t.Parallel()

		g, fs, _ := newPerimeterTestProject(t, wizardManifest)

		_, err := g.SetMCPExposure(context.Background(), []string{"keys", "keys/publish", "sign"}, false, MCPExposureOptions{})
		require.NoError(t, err)

		before := manifestSource(t, fs)

		_, err = g.SetMCPExposure(context.Background(), []string{"sign", "keys/publish"}, true, MCPExposureOptions{})
		require.ErrorIs(t, err, ErrMCPPathStillWithheld)
		assert.Contains(t, err.Error(), "keys/publish")
		assert.Contains(t, errors.FlattenHints(err), "gtb enable mcp keys")

		assert.Equal(t, before, manifestSource(t, fs), "sign stays listed: nothing is written when one path is refused")

		_, err = g.SetMCPExposure(context.Background(), []string{"keys/rotate"}, true, MCPExposureOptions{})
		require.ErrorIs(t, err, ErrMCPPathStillWithheld, "a path that is not itself listed is covered too")
	})

	t.Run("enabling the ancestor in the same call clears the way", func(t *testing.T) {
		t.Parallel()

		g, _, _ := newPerimeterTestProject(t, wizardManifest)

		_, err := g.SetMCPExposure(context.Background(), []string{"keys", "keys/publish"}, false, MCPExposureOptions{})
		require.NoError(t, err)

		report, err := g.SetMCPExposure(context.Background(), []string{"keys/publish", "keys"}, true, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Equal(t, []string{"keys/publish", "keys"}, report.Listed)
		assert.Empty(t, withheldIn(t, g))
	})

	t.Run("enabling a path that is neither listed nor generated puts it on the enable list", func(t *testing.T) {
		t.Parallel()

		g, fs, _ := newPerimeterTestProject(t, wizardManifest)

		report, err := g.SetMCPExposure(context.Background(), []string{"sign"}, true, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Equal(t, MCPExposureReport{Tool: "mytool", Unseen: []string{"sign"}, Listed: []string{"sign"}}, report)
		assert.Equal(t, []string{"sign"}, enabledIn(t, g))
		assert.Contains(t, rootSource(t, fs), `Enable: []string{"sign"}`)

		report, err = g.SetMCPExposure(context.Background(), []string{"sign"}, true, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Equal(t, MCPExposureReport{Tool: "mytool", Unseen: []string{"sign"}, Unchanged: []string{"sign"}}, report)
	})

	t.Run("a path that is not command names is refused before anything is written", func(t *testing.T) {
		t.Parallel()

		g, fs, _ := newPerimeterTestProject(t, wizardManifest)

		before := manifestSource(t, fs)

		for _, exposed := range []bool{false, true} {
			_, err := g.SetMCPExposure(context.Background(), []string{"sign", "Config/Trust"}, exposed, MCPExposureOptions{})
			require.ErrorIs(t, err, ErrInvalidInput)
		}

		assert.Equal(t, before, manifestSource(t, fs))
	})

	t.Run("a path named twice is handled once", func(t *testing.T) {
		t.Parallel()

		g, _, _ := newPerimeterTestProject(t, wizardManifest)

		report, err := g.SetMCPExposure(context.Background(), []string{"sign", "sign"}, false, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Equal(t, MCPExposureReport{Tool: "mytool", Unseen: []string{"sign"}, Listed: []string{"sign"}}, report)
		assert.Equal(t, []string{"sign"}, withheldIn(t, g))
	})

	t.Run("exposing a generated command also takes a hand-listed copy off", func(t *testing.T) {
		t.Parallel()

		g, _, _ := newPerimeterTestProject(t, strings.Replace(wizardManifest,
			"  name: mytool\n", "  name: mytool\n  mcp:\n    withhold:\n      - hello\n      - sign\n", 1))
		require.Equal(t, []string{"hello", "sign"}, withheldIn(t, g))

		report, err := g.SetMCPExposure(context.Background(), []string{"hello"}, true, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Equal(t, MCPExposureReport{Tool: "mytool", Commands: []string{"hello"}}, report)
		assert.Equal(t, []string{"sign"}, withheldIn(t, g))
	})

	t.Run("a protected generated command is refused, and the list is not written", func(t *testing.T) {
		t.Parallel()

		g, _, _ := newPerimeterTestProject(t, wizardManifest+"  - name: locked\n    description: l\n    protected: true\n")

		_, err := g.SetMCPExposure(context.Background(), []string{"sign", "locked"}, false, MCPExposureOptions{})
		require.ErrorIs(t, err, ErrCommandProtected)
		assert.Empty(t, withheldIn(t, g))
	})
}

// The wizard writes every author setting back from its pages, none of which
// asks about the list (spec 0213 D6).
func TestApplyAuthorSettings_KeepsTheWithholdList(t *testing.T) {
	t.Parallel()

	g, _, _ := newPerimeterTestProject(t, wizardManifest)

	_, err := g.SetMCPExposure(context.Background(), []string{"sign"}, false, MCPExposureOptions{})
	require.NoError(t, err)

	m, err := g.LoadManifest()
	require.NoError(t, err)

	cfg := SkeletonConfigFromManifest(*m)
	cfg.MCPWithhold = nil
	cfg.Description = "new"
	require.NoError(t, g.ApplyAuthorSettings(context.Background(), cfg))

	assert.Equal(t, []string{"sign"}, withheldIn(t, g))
}

func TestRegenerateManifest_RecoversTheWithholdList(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	p := &props.Props{FS: fs, Logger: logger.NewNoop(), Config: emptyTestStore(t), Version: version.NewInfo("v1.0.0", "", "")}

	const path = "/proj"

	g := New(p, &Config{Path: path})
	g.runCommand = func(context.Context, string, string, ...string) ([]byte, error) { return nil, nil }

	require.NoError(t, g.GenerateSkeleton(context.Background(), SkeletonConfig{
		Name: "roundtrip", Repo: "acme/roundtrip", Host: "gitlab.com", ForgeBackend: "gitlab",
		Description: "round trip", Path: path,
		Features:    []ManifestFeature{{Name: "mcp", Enabled: true, Options: map[string]string{"mode": "direct"}}},
		MCPWithhold: []string{"config/trust", "sign"},
	}))

	before := readManifest(t, fs, path)
	require.Equal(t, ManifestMCP{Withhold: []string{"config/trust", "sign"}}, before.Properties.MCP)
	require.Equal(t, map[string]string{"mode": "direct"}, FeatureOptionsOf(before.Properties.Features)["mcp"])

	require.NoError(t, fs.Remove(ManifestPathFor(path)))
	require.NoError(t, g.RegenerateManifest(context.Background()))

	after := readManifest(t, fs, path)
	assert.Equal(t, before.Properties.MCP, after.Properties.MCP)
	assert.Equal(t, before.Properties.Features, after.Properties.Features, "the mode option is recovered from the root")
}

// A kept cmd.go, or an ignored root command, stops nothing else and is reported
// apart from what was written (#174).
func TestSetMCPExposure_Kept(t *testing.T) {
	t.Parallel()

	ignoreRoot := func(t *testing.T, fs afero.Fs) {
		t.Helper()

		require.NoError(t, afero.WriteFile(fs, "/work/.gtb/ignore", []byte("pkg/cmd/root/cmd.go\n"), 0o644))
	}

	t.Run("a kept command", func(t *testing.T) {
		t.Parallel()

		g, fs, _ := newPerimeterTestProject(t, wizardManifest+"  - name: bye\n    description: says bye\n")
		g.config.Overwrite = OverwriteDeny

		require.NoError(t, fs.MkdirAll("/work/pkg/cmd/hello", 0o755))
		require.NoError(t, afero.WriteFile(fs, "/work/pkg/cmd/hello/cmd.go", []byte("package hello\n"), 0o644))

		report, err := g.SetMCPExposure(context.Background(), []string{"hello", "bye", "sign"}, false, MCPExposureOptions{})
		require.ErrorIs(t, err, ErrCommandFileKept)
		require.ErrorContains(t, err, "hello")
		assert.Equal(t, MCPExposureReport{
			Tool: "mytool", Unseen: []string{"sign"}, Commands: []string{"bye"}, Listed: []string{"sign"}, Kept: []string{"hello"},
		}, report)
	})

	t.Run("an ignored root", func(t *testing.T) {
		t.Parallel()

		g, fs, log := newPerimeterTestProject(t, wizardManifest)
		ignoreRoot(t, fs)

		report, err := g.SetMCPExposure(context.Background(), []string{"hello", "sign"}, false, MCPExposureOptions{})
		require.ErrorIs(t, err, ErrCommandFileKept)
		assert.Equal(t, MCPExposureReport{Tool: "mytool", Unseen: []string{"sign"}, Commands: []string{"hello"}, Kept: []string{"sign"}}, report)
		assert.Equal(t, []string{"sign"}, withheldIn(t, g), "the decision is recorded")
		assert.NotContains(t, rootSource(t, fs), "Withhold")
		assert.True(t, log.ContainsLevel(logger.WarnLevel, "unchanged for: sign. The manifest records the change."))
	})

	t.Run("an ignored root that never carried the list fails each run", func(t *testing.T) {
		t.Parallel()

		g, fs, _ := newPerimeterTestProject(t, wizardManifest)
		ignoreRoot(t, fs)

		for range 2 {
			g.rules = nil

			report, err := g.SetMCPExposure(context.Background(), []string{"sign"}, false, MCPExposureOptions{})
			require.ErrorIs(t, err, ErrCommandFileKept)
			assert.Equal(t, MCPExposureReport{Tool: "mytool", Unseen: []string{"sign"}, Kept: []string{"sign"}}, report)
		}
	})

	t.Run("an ignored root and a generated command that was listed by hand", func(t *testing.T) {
		t.Parallel()

		g, fs, log := newPerimeterTestProject(t,
			strings.Replace(wizardManifest, "  docs_layout:", "  mcp:\n    withhold: [hello]\n  docs_layout:", 1))
		ignoreRoot(t, fs)

		report, err := g.SetMCPExposure(context.Background(), []string{"hello"}, true, MCPExposureOptions{})
		require.ErrorIs(t, err, ErrCommandFileKept)
		assert.Equal(t, MCPExposureReport{Tool: "mytool", Kept: []string{"hello"}}, report)
		assert.True(t, log.ContainsLevel(logger.WarnLevel, "unchanged for: hello."))
	})

	for _, exposed := range []bool{false, true} {
		t.Run(fmt.Sprintf("an ignored root fails every run until it carries the list, exposed=%t", exposed), func(t *testing.T) {
			t.Parallel()

			g, fs, _ := newPerimeterTestProject(t, wizardManifest)
			ctx := context.Background()

			_, err := g.SetMCPExposure(ctx, []string{"keys"}, false, MCPExposureOptions{})
			require.NoError(t, err)

			_, err = g.SetMCPExposure(ctx, []string{"sign"}, !exposed, MCPExposureOptions{})
			require.NoError(t, err)

			before := rootSource(t, fs)
			again := func() (MCPExposureReport, error) {
				g.rules = nil

				return g.SetMCPExposure(ctx, []string{"sign"}, exposed, MCPExposureOptions{})
			}

			ignoreRoot(t, fs)

			for range 2 {
				report, err := again()
				require.ErrorIs(t, err, ErrCommandFileKept)
				assert.Equal(t, MCPExposureReport{Tool: "mytool", Unseen: []string{"sign"}, Kept: []string{"sign"}}, report)
				assert.Equal(t, before, rootSource(t, fs))
			}

			require.NoError(t, fs.Remove("/work/.gtb/ignore"))

			report, err := again()
			require.NoError(t, err)
			assert.Equal(t, MCPExposureReport{Tool: "mytool", Unseen: []string{"sign"}, Listed: []string{"sign"}}, report, "the list already had it")
			assert.Equal(t, !exposed, strings.Contains(rootSource(t, fs), `Withhold: []string{"keys", "sign"}`))
			assert.Equal(t, exposed, strings.Contains(rootSource(t, fs), `Enable:   []string{"sign"}`))

			ignoreRoot(t, fs)

			report, err = again()
			require.NoError(t, err, "an ignored root that carries the list is in the state asked for")
			assert.Equal(t, MCPExposureReport{Tool: "mytool", Unseen: []string{"sign"}, Unchanged: []string{"sign"}}, report)
		})
	}

	t.Run("an ignored root that withholds an ancestor", func(t *testing.T) {
		t.Parallel()

		g, fs, _ := newPerimeterTestProject(t, wizardManifest)
		ctx := context.Background()

		_, err := g.SetMCPExposure(ctx, []string{"keys"}, false, MCPExposureOptions{})
		require.NoError(t, err)
		ignoreRoot(t, fs)

		g.rules = nil

		_, err = g.SetMCPExposure(ctx, []string{"keys"}, true, MCPExposureOptions{})
		require.ErrorIs(t, err, ErrCommandFileKept)

		report, err := g.SetMCPExposure(ctx, []string{"keys/publish", "hello"}, true, MCPExposureOptions{})
		require.ErrorIs(t, err, ErrCommandFileKept)
		assert.Equal(t, MCPExposureReport{Tool: "mytool", Unseen: []string{"keys/publish"}, Commands: []string{"hello"}, Kept: []string{"keys/publish"}}, report)
	})

	t.Run("a generated command an ignored root withholds", func(t *testing.T) {
		t.Parallel()

		g, fs, _ := newPerimeterTestProject(t, wizardManifest)
		require.NoError(t, afero.WriteFile(fs, "/work/pkg/cmd/root/cmd.go", []byte(renderRootWithMCP(t, "", "hello")), 0o644))
		ignoreRoot(t, fs)

		_, err := g.SetMCPExposure(context.Background(), []string{"hello"}, true, MCPExposureOptions{})
		require.ErrorIs(t, err, ErrCommandFileKept)

		report, err := g.SetMCPExposure(context.Background(), []string{"hello"}, false, MCPExposureOptions{})
		require.NoError(t, err, "its own cmd.go withholds it")
		assert.Equal(t, []string{"hello"}, report.Commands)
	})

	t.Run("an ignored root with nothing to change there", func(t *testing.T) {
		t.Parallel()

		g, fs, _ := newPerimeterTestProject(t, wizardManifest)
		ignoreRoot(t, fs)

		report, err := g.SetMCPExposure(context.Background(), []string{"hello"}, false, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Equal(t, []string{"hello"}, report.Commands)
	})
}

// A project with the config feature on, a generated deploy command with an
// enabled child, and doctor/report enabled by path.
const builtinsManifest = "properties:\n  name: mytool\n  description: d\n  features:\n    - name: config\n      enabled: true\n" +
	"  docs_layout: diataxis\n  module_published: true\n  module_path: github.com/org/mytool\n" +
	"release_source:\n  type: github\n  backend: github\n  host: github.com\n  owner: org\n  repo: mytool\n" +
	"version:\n  gtb: v1.0.0\n  go: \"1.26\"\nhashes:\n  justfile: abc\ncommands:\n" +
	"  - name: deploy\n    description: ships\n    commands:\n      - name: status\n        description: says\n        mcp_enabled: true\n      - name: undo\n        description: rolls back\n"

func TestSetMCPExposure_Builtins(t *testing.T) {
	t.Parallel()

	t.Run("a default built-in is turned off by withholding it, and on again by taking it off", func(t *testing.T) {
		t.Parallel()

		g, _, _ := newPerimeterTestProject(t, builtinsManifest)

		report, err := g.SetMCPExposure(context.Background(), []string{"config/get"}, false, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Equal(t, []string{"config/get"}, report.Listed)
		assert.Equal(t, []string{"config/get"}, withheldIn(t, g))
		assert.Empty(t, enabledIn(t, g))

		_, err = g.SetMCPExposure(context.Background(), []string{"config/get"}, true, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Empty(t, withheldIn(t, g))
		assert.Empty(t, enabledIn(t, g), "the framework already enables it")
	})

	t.Run("a built-in outside the default set goes on the enable list, and off it again", func(t *testing.T) {
		t.Parallel()

		g, _, _ := newPerimeterTestProject(t, builtinsManifest)

		_, err := g.SetMCPExposure(context.Background(), []string{"config/set", "update"}, true, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Equal(t, []string{"config/set", "update"}, enabledIn(t, g))

		report, err := g.SetMCPExposure(context.Background(), []string{"update", "man"}, false, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Equal(t, MCPExposureReport{Tool: "mytool", Listed: []string{"update"}, Unchanged: []string{"man"}}, report)
		assert.Equal(t, []string{"config/set"}, enabledIn(t, g))
		assert.Empty(t, withheldIn(t, g), "a built-in nothing enables is off without a withhold")
	})

	t.Run("a built-in of a feature the project does not select", func(t *testing.T) {
		t.Parallel()

		g, fs, _ := newPerimeterTestProject(t, builtinsManifest)
		before := manifestSource(t, fs)

		_, err := g.SetMCPExposure(context.Background(), []string{"update", "telemetry/status"}, true, MCPExposureOptions{})
		require.ErrorIs(t, err, ErrMCPBuiltinFeatureOff)
		assert.Contains(t, err.Error(), "telemetry")
		assert.Contains(t, errors.FlattenHints(err), "gtb enable telemetry")
		assert.Equal(t, before, manifestSource(t, fs), "nothing is written when one path is refused")

		report, err := g.SetMCPExposure(context.Background(), []string{"telemetry/status"}, false, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Equal(t, MCPExposureReport{Tool: "mytool", Unchanged: []string{"telemetry/status"}}, report)
	})

	for name, manifest := range map[string]string{
		"plugins off": builtinsManifest,
		"plugins on": strings.Replace(builtinsManifest, "    - name: config\n      enabled: true\n",
			"    - name: config\n      enabled: true\n    - name: plugins\n      enabled: true\n", 1),
	} {
		t.Run("the plugin command is never enabled, "+name, func(t *testing.T) {
			t.Parallel()

			g, fs, _ := newPerimeterTestProject(t, manifest)
			before := manifestSource(t, fs)

			for _, path := range []string{"plugin", "plugin/trust"} {
				_, err := g.SetMCPExposure(context.Background(), []string{"update", path}, true, MCPExposureOptions{})
				require.ErrorIs(t, err, ErrMCPKeptOff, path)
				assert.Contains(t, err.Error(), path)
				assert.Equal(t, before, manifestSource(t, fs), "nothing is written when one path is refused")
			}

			report, err := g.SetMCPExposure(context.Background(), []string{"plugin/trust"}, false, MCPExposureOptions{})
			require.NoError(t, err)
			assert.Equal(t, MCPExposureReport{Tool: "mytool", Unchanged: []string{"plugin/trust"}}, report)
			assert.Equal(t, before, manifestSource(t, fs), "a path that is always off needs no withhold")
		})
	}

	t.Run("a group of built-ins takes no decision", func(t *testing.T) {
		t.Parallel()

		g, fs, _ := newPerimeterTestProject(t, builtinsManifest)
		before := manifestSource(t, fs)

		for _, exposed := range []bool{true, false} {
			report, err := g.SetMCPExposure(context.Background(), []string{"config"}, exposed, MCPExposureOptions{})
			require.NoError(t, err)
			assert.Equal(t, []string{"config"}, report.Groups)
			assert.Empty(t, report.Listed)
		}

		assert.Equal(t, before, manifestSource(t, fs))
	})

	t.Run("withholding a built-in with an enabled command beneath it is refused", func(t *testing.T) {
		t.Parallel()

		g, _, _ := newPerimeterTestProject(t, builtinsManifest)

		_, err := g.SetMCPExposure(context.Background(), []string{"doctor/report"}, true, MCPExposureOptions{})
		require.NoError(t, err)

		_, err = g.SetMCPExposure(context.Background(), []string{"doctor"}, false, MCPExposureOptions{})
		require.ErrorIs(t, err, ErrMCPWithholdCoversEnabled)
		assert.Contains(t, err.Error(), "doctor/report")
		assert.Contains(t, errors.FlattenHints(err), "gtb disable mcp --subtree doctor")
		assert.Empty(t, withheldIn(t, g))

		_, err = g.SetMCPExposure(context.Background(), []string{"doctor"}, false, MCPExposureOptions{Subtree: true})
		require.NoError(t, err)
		assert.Equal(t, []string{"doctor"}, withheldIn(t, g))
		assert.Empty(t, enabledIn(t, g))
	})

	t.Run("turning a parent off leaves its children and names those still on", func(t *testing.T) {
		t.Parallel()

		g, _, _ := newPerimeterTestProject(t, builtinsManifest)

		_, err := g.SetMCPExposure(context.Background(), []string{"deploy"}, true, MCPExposureOptions{})
		require.NoError(t, err)

		report, err := g.SetMCPExposure(context.Background(), []string{"deploy"}, false, MCPExposureOptions{})
		require.NoError(t, err)
		assert.Equal(t, []string{"deploy"}, report.Commands)
		assert.Equal(t, []string{"deploy/status"}, report.StillExposed)

		status := generatedAt(t, g, "deploy/status")
		require.NotNil(t, status.MCPEnabled)
		assert.True(t, *status.MCPEnabled)
	})

	t.Run("--subtree decides each command beneath the path", func(t *testing.T) {
		t.Parallel()

		g, _, _ := newPerimeterTestProject(t, builtinsManifest)

		report, err := g.SetMCPExposure(context.Background(), []string{"deploy"}, true, MCPExposureOptions{Subtree: true})
		require.NoError(t, err)
		assert.Equal(t, []string{"deploy", "deploy/status", "deploy/undo"}, report.Commands)

		for _, path := range []string{"deploy", "deploy/status", "deploy/undo"} {
			c := generatedAt(t, g, path)
			require.NotNil(t, c.MCPEnabled, path)
			assert.True(t, *c.MCPEnabled, path)
		}

		report, err = g.SetMCPExposure(context.Background(), []string{"deploy"}, false, MCPExposureOptions{Subtree: true})
		require.NoError(t, err)
		assert.Empty(t, report.StillExposed)
		assert.False(t, *generatedAt(t, g, "deploy/undo").MCPEnabled)
	})

	t.Run("--subtree on a group of built-ins decides each of its commands", func(t *testing.T) {
		t.Parallel()

		g, _, _ := newPerimeterTestProject(t, builtinsManifest)

		report, err := g.SetMCPExposure(context.Background(), []string{"config"}, true, MCPExposureOptions{Subtree: true})
		require.NoError(t, err)
		assert.Empty(t, report.Groups)
		assert.Equal(t, []string{"config/convert", "config/edit", "config/migrate-credentials", "config/path", "config/set", "config/trust", "config/unset"}, enabledIn(t, g))

		_, err = g.SetMCPExposure(context.Background(), []string{"config"}, false, MCPExposureOptions{Subtree: true})
		require.NoError(t, err)
		assert.Empty(t, enabledIn(t, g))
		assert.Equal(t, []string{"config/get", "config/list", "config/validate"}, withheldIn(t, g))
	})
}

func generatedAt(t *testing.T, g *Generator, path string) *ManifestCommand {
	t.Helper()

	m, err := g.loadManifest()
	require.NoError(t, err)

	c := walkCommandPath(m.Commands, strings.Split(path, "/"))
	require.NotNil(t, c, path)

	return c
}

// #339: a feature that is off does not mean the built tool lacks the command,
// so gtb must not call it off when it cannot see.
func TestSetMCPExposure_ABuiltinGTBCannotSee(t *testing.T) {
	t.Parallel()

	m := func() *Manifest {
		m := &Manifest{}
		m.Properties.Name = "mytool"
		m.Properties.Features = []ManifestFeature{{Name: "config", Enabled: false}}

		return m
	}

	for name, exposed := range map[string]bool{"turned on": true, "turned off": false} {
		t.Run("the project's own command may add it, "+name, func(t *testing.T) {
			t.Parallel()

			owned := m()
			owned.Commands = []ManifestCommand{{Name: "config"}}

			_, err := planMCPExposure(owned, &IgnoreRules{}, []string{"config/get"}, exposed)
			require.ErrorIs(t, err, ErrMCPCommandUnseen)
			assert.Contains(t, errors.FlattenHints(err), "pkg/cmd/config/cmd.go")
			assert.Contains(t, errors.FlattenHints(err), "setup.ExcludeFromMCP")
		})
	}

	t.Run("an attached command may be it, so it is withheld", func(t *testing.T) {
		t.Parallel()

		attached := m()
		attached.Properties.ExternalCommandsAdapter = true

		plan, err := planMCPExposure(attached, &IgnoreRules{}, []string{"config/get"}, false)
		require.NoError(t, err)
		assert.Equal(t, []string{"config/get"}, plan.withhold)
		assert.Equal(t, []string{"config/get"}, plan.report.Listed)
		assert.Empty(t, plan.report.Unchanged)
	})

	t.Run("nothing else can own it, so it is off", func(t *testing.T) {
		t.Parallel()

		plan, err := planMCPExposure(m(), &IgnoreRules{}, []string{"config/get"}, false)
		require.NoError(t, err)
		assert.Empty(t, plan.withhold)
		assert.Equal(t, []string{"config/get"}, plan.report.Unchanged)
	})
}
