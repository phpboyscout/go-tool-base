package templates

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
)

// A feature's constants are declared in the root, and its tool fields set
// from them, from props constants and from calls into the project (spec 0227
// D5).
func TestSkeletonRoot_WritesAFeaturesConstsAndToolFields(t *testing.T) {
	t.Parallel()

	src := rootSource(t, SkeletonRootData{
		ModulePath: "example.com/acme/widget",
		Scaffolds: []scaffold.Spec{{
			Consts: []scaffold.Const{
				{Name: "pluginKeySource", Value: "embedded", Doc: "pluginKeySource is where plugin keys come from."},
				{Name: "pluginUnverified", Value: false},
			},
			ToolFields: []scaffold.ToolField{{
				Field: "Plugins",
				Type:  "PluginsConfig",
				Values: []scaffold.FieldValue{
					{Name: "KeySource", Const: "pluginKeySource"},
					{Name: "Keys", Call: &scaffold.Call{Package: "internal/trustkeys", Func: "PluginKeys"}},
				},
			}},
		}},
	})

	for _, want := range []string{
		"// pluginKeySource is where plugin keys come from.\nconst pluginKeySource = \"embedded\"",
		"const pluginUnverified = false",
		"Plugins: props.PluginsConfig{",
		"KeySource: pluginKeySource",
		`trustkeys "example.com/acme/widget/internal/trustkeys"`,
		"trustkeys.PluginKeys()",
	} {
		assert.Contains(t, src, want)
	}
}

// A feature and the generator that set parts of one props.Tool field share
// one literal: mcp's mode beside the withheld commands.
func TestSkeletonRoot_MergesAFeaturesFieldWithTheGenerators(t *testing.T) {
	t.Parallel()

	src := rootSource(t, SkeletonRootData{
		MCPWithhold: []string{"serve"},
		Scaffolds: []scaffold.Spec{{ToolFields: []scaffold.ToolField{{
			Field:  "MCP",
			Type:   "MCPConfig",
			Values: []scaffold.FieldValue{{Name: "Mode", PropsConst: "MCPDirect"}},
		}}}},
	})

	assert.Equal(t, 1, strings.Count(src, "props.MCPConfig{"), src)
	assert.Contains(t, src, "props.MCPDirect")
	assert.Contains(t, src, `Withhold: []string{"serve"}`)
}
