package generator

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
)

// TestLiveMCPPaths: a path naming only built-ins whose feature is off names no
// command in the built tool, so the root does not render it and the manifest
// keeps it (#308). A built-in whose feature is on stays.
func TestLiveMCPPaths(t *testing.T) {
	t.Parallel()

	m := Manifest{Commands: []ManifestCommand{{Name: "post"}}}
	m.Properties.Features = []ManifestFeature{
		{Name: "config", Enabled: false},
		{Name: "doctor", Enabled: true},
		{Name: "init", Enabled: true},
		{Name: "github", Enabled: false},
		{Name: "docs", Enabled: true},
		{Name: "ai", Enabled: false},
		{Name: "plugins", Enabled: false},
		{Name: "telemetry", Enabled: true},
	}

	live, dormant := liveMCPPaths(m, []string{
		"config/set", "config", "docs", "docs/ask", "doctor", "doctor/report", "init", "init/github",
		"plugin", "plugin/trust", "post", "telemetry/status", "vault/seal", "version",
	}, true)

	assert.Equal(t, []string{"docs", "doctor", "doctor/report", "init", "post", "telemetry/status", "vault/seal", "version"}, live)
	assert.Equal(t, []string{"config/set", "config", "docs/ask", "init/github", "plugin", "plugin/trust"}, dormant)
}

func TestLiveMCPPaths_AGeneratedCommandKeepsItsPathLive(t *testing.T) {
	t.Parallel()

	m := Manifest{Commands: []ManifestCommand{{Name: "config", Commands: []ManifestCommand{{Name: "set"}}}}}
	m.Properties.Features = []ManifestFeature{{Name: "config", Enabled: false}}

	live, dormant := liveMCPPaths(m, []string{"config", "config/set", "config/get"}, true)

	assert.Equal(t, []string{"config", "config/set"}, live)
	assert.Equal(t, []string{"config/get"}, dormant)
}

// An attached command may take the name of a built-in whose feature is off,
// and may stamp IncludeInMCP. Its withhold has to reach the root, or the
// command is served against the manifest. gtb cannot see what an unnamed
// attachment or the adapter calls its commands, so either keeps every root
// that is not there.
func TestLiveMCPPaths_AnAttachmentKeepsItsWithholdLive(t *testing.T) {
	t.Parallel()

	attached := func(attach ManifestExternalAttach) func(*Manifest) {
		return func(m *Manifest) {
			m.Properties.ExternalCommands = []ManifestExternalCommand{{
				Module: "example.com/health", Version: "v0.1.0", Attach: []ManifestExternalAttach{attach},
			}}
		}
	}

	for name, wire := range map[string]func(*Manifest){
		"named after the root": attached(ManifestExternalAttach{Constructor: "NewCmdDoctor", Name: "doctor"}),
		"unnamed":              attached(ManifestExternalAttach{Constructor: "NewCmdDoctor"}),
		"the adapter":          func(m *Manifest) { m.Properties.ExternalCommandsAdapter = true },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			m := Manifest{}
			m.Properties.Features = []ManifestFeature{{Name: "doctor", Enabled: false}, {Name: "docs", Enabled: true}}
			wire(&m)
			m.Properties.MCP.Withhold = []string{"doctor", "doctor/report", "docs/ask"}

			assert.Equal(t, []string{"doctor", "doctor/report"}, buildSkeletonRootData(m, nil, nil).MCPWithhold,
				"a root that is there cannot be an attachment, so docs/ask still goes")
		})
	}
}

// Leaving an enabled path out can only take a command off the surface, so the
// attachment exception is the withhold list's alone: keeping a dead enabled
// path would stop the server (#308).
func TestLiveMCPPaths_AnAttachmentDoesNotKeepADeadEnable(t *testing.T) {
	t.Parallel()

	for name, wire := range map[string]func(*Manifest){
		"unnamed attachment": func(m *Manifest) {
			m.Properties.ExternalCommands = []ManifestExternalCommand{{
				Module: "example.com/health", Version: "v0.1.0", Attach: []ManifestExternalAttach{{Constructor: "NewCmdX"}},
			}}
		},
		"the adapter": func(m *Manifest) { m.Properties.ExternalCommandsAdapter = true },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			m := Manifest{}
			m.Properties.Features = []ManifestFeature{{Name: "plugins", Enabled: false}}
			m.Properties.MCP.Enable = []string{"plugin/trust", "plugin"}
			wire(&m)

			assert.Empty(t, buildSkeletonRootData(m, nil, nil).MCPEnable)
		})
	}
}

// A generated root cannot be an attachment, so a withheld built-in beneath it
// goes even with the adapter wired.
func TestLiveMCPPaths_AGeneratedRootIsNotAnAttachment(t *testing.T) {
	t.Parallel()

	m := Manifest{Commands: []ManifestCommand{{Name: "plugin"}}}
	m.Properties.Features = []ManifestFeature{{Name: "plugins", Enabled: false}}
	m.Properties.ExternalCommandsAdapter = true
	m.Properties.MCP.Withhold = []string{"plugin/trust"}

	assert.Empty(t, buildSkeletonRootData(m, nil, nil).MCPWithhold)
}

// The rendered root, and the skeleton data the scaffold's other files read,
// carry only the live paths.
func TestRegenerate_RendersOnlyLiveMCPPaths(t *testing.T) {
	t.Parallel()

	m := Manifest{}
	m.Properties.Features = []ManifestFeature{{Name: "docs", Enabled: true}, {Name: "ai", Enabled: false}}
	m.Properties.MCP.Enable = []string{"docs/ask", "update"}
	m.Properties.MCP.Withhold = []string{"init/github", "version"}

	data := buildSkeletonRootData(m, nil, nil)
	assert.Equal(t, []string{"update"}, data.MCPEnable)
	assert.Equal(t, []string{"version"}, data.MCPWithhold)

	src, err := renderRoot(t, data)
	require.NoError(t, err)
	assert.NotContains(t, src, "docs/ask")
	assert.NotContains(t, src, "init/github")

	skeleton := buildSkeletonTemplateDataFrom(m)
	assert.Equal(t, []string{"update"}, skeleton.MCPEnable)
	assert.Equal(t, []string{"version"}, skeleton.MCPWithhold)
	assert.Equal(t, []string{"docs/ask", "update"}, m.Properties.MCP.Enable, "the manifest keeps the dormant path")
}

// Every writer of the manifest (regenerate project, gtb disable <feature>)
// goes through the shared sync, which names the paths it left out.
func TestSyncDerivedFromManifest_NamesDormantMCPPaths(t *testing.T) {
	t.Parallel()

	manifest := "properties:\n  name: mytool\n  features:\n    - name: ai\n      enabled: false\n" +
		"  mcp:\n    enable:\n      - docs/ask\nversion:\n  gtb: v1.0.0\ncommands: []\n"

	g, _, log := newPerimeterTestProject(t, manifest)

	m, err := g.loadManifest()
	require.NoError(t, err)
	require.NoError(t, g.syncDerivedFromManifest(m))

	assert.True(t, log.ContainsLevel(logger.InfoLevel, "because their feature is off: docs/ask"))
}

func TestNoteDormantMCPPaths_QuietWithNone(t *testing.T) {
	t.Parallel()

	quiet := logger.NewBuffer()
	builtinNamesProject(t, quiet, Manifest{}, Config{}).noteDormantMCPPaths(Manifest{})
	assert.False(t, quiet.ContainsLevel(logger.InfoLevel, "feature is off"))
}
