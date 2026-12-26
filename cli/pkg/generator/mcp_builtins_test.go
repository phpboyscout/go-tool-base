package generator

import (
	"slices"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/root"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

func TestBuiltinMCPCommands_MatchTheRoot(t *testing.T) {
	t.Parallel()

	var states []props.FeatureState
	for _, d := range templates.Catalogue() {
		states = append(states, props.Enable(d.ID))
	}

	p, err := props.New(props.Tool{Name: "w", Features: props.SetFeatures(states...)}, logger.NewNoop(), afero.NewMemMapFs())
	require.NoError(t, err)

	assert.ElementsMatch(t, builtinMCPCommands, builtinsUnder(root.NewCmdRoot(p).Command, nil))
}

func TestUnservedCommands_MatchTheRoot(t *testing.T) {
	t.Parallel()

	p, err := props.New(props.Tool{Name: "w"}, logger.NewNoop(), afero.NewMemMapFs())
	require.NoError(t, err)

	tree := root.NewCmdRoot(p).Command
	tree.InitDefaultHelpCmd()
	tree.InitDefaultCompletionCmd()

	var got []string

	var walk func(*cobra.Command)

	walk = func(cmd *cobra.Command) {
		got = append(got, strings.ReplaceAll(strings.TrimPrefix(cmd.CommandPath(), "w "), " ", "/"))

		for _, child := range cmd.Commands() {
			walk(child)
		}
	}

	for _, cmd := range tree.Commands() {
		if slices.Contains([]string{"mcp", "help", "completion"}, cmd.Name()) {
			walk(cmd)
		}
	}

	assert.ElementsMatch(t, unservedCommands, got)
}

// builtinsUnder reads the catalogue's view of every runnable command beneath
// parent, which needs features already.
func builtinsUnder(parent *cobra.Command, features []string) []BuiltinMCPCommand {
	var got []BuiltinMCPCommand

	for _, child := range parent.Commands() {
		path := strings.ReplaceAll(strings.TrimPrefix(child.CommandPath(), "w "), " ", "/")
		if path == "mcp" || path == "help" || path == "completion" {
			continue
		}

		own := features
		if f := string(setup.FeatureOf(child)); f != "" && !slices.Contains(features, f) {
			own = append(slices.Clone(features), f)
		}

		if !setup.IsGroup(child) {
			readOnly := setup.MCPHintsOf(child).ReadOnly

			got = append(got, BuiltinMCPCommand{
				Path:     path,
				Features: own,
				Default:  setup.IsExposedToMCP(child),
				ReadOnly: readOnly != nil && *readOnly,
				KeptOff:  setup.IsKeptOffMCP(child),
			})
		}

		got = append(got, builtinsUnder(child, own)...)
	}

	return got
}

func TestBuiltinMCPCommands_OfferOnlySelectedFeatures(t *testing.T) {
	t.Parallel()

	paths := func(features []ManifestFeature) []string {
		var out []string
		for _, b := range BuiltinMCPCommands(features) {
			out = append(out, b.Path)
		}

		return out
	}

	everything := paths(nil)
	assert.Contains(t, everything, "update")
	assert.NotContains(t, everything, "config/set", "config is off by default")
	assert.NotContains(t, everything, "docs/ask", "ai is off by default")

	withAI := paths([]ManifestFeature{{Name: "ai", Enabled: true}})
	assert.Contains(t, withAI, "docs/ask")

	noDocs := paths([]ManifestFeature{{Name: "ai", Enabled: true}, {Name: "docs", Enabled: false}})
	assert.NotContains(t, noDocs, "docs/ask", "docs/ask needs docs as well as ai")
	assert.Contains(t, noDocs, "version")

	withPlugins := paths([]ManifestFeature{{Name: "plugins", Enabled: true}})
	assert.NotContains(t, withPlugins, "plugin", "the framework keeps it off MCP")
	assert.NotContains(t, withPlugins, "plugin/trust", "the framework keeps it off MCP")
}
