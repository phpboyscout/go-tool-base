package generator

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
)

// keySourced takes an option rendered as a constant, as the plugin host's
// key source is (spec 0223).
type keySourced struct{}

func (keySourced) Descriptor() props.FeatureDescriptor {
	return props.FeatureDescriptor{ID: "host", Kind: props.KindLink}
}

func (keySourced) Options() []scaffold.Option {
	return []scaffold.Option{{Name: "source", Default: "embedded", Choices: []string{"embedded", "external"}}}
}

func (keySourced) Spec(values map[string]string) (scaffold.Spec, error) {
	return scaffold.Spec{
		Consts: []scaffold.Const{{Name: "hostKeySource", Value: values["source"]}},
		ToolFields: []scaffold.ToolField{{Field: "Plugins", Type: "PluginsConfig", Values: []scaffold.FieldValue{
			{Name: "KeySource", Const: "hostKeySource"},
			{Name: "Keys", Call: &scaffold.Call{Package: "internal/hostkeys", Func: "Keys"}},
		}}},
	}, nil
}

const rootWithDirectMCP = `package root

const hostKeySource = "external"

func NewCmdRoot() {
	_ = &props.Props{Tool: props.Tool{
		MCP:     props.MCPConfig{Mode: props.MCPDirect, Withhold: []string{"x"}},
		Plugins: props.PluginsConfig{KeySource: hostKeySource, Keys: hostkeys.Keys()},
	}}
}
`

func TestRecoverFeatureOptions(t *testing.T) {
	t.Parallel()

	root := readRootView([]byte(rootWithDirectMCP))

	got := recoverFeatureOptions(nil, root)
	assert.Equal(t, []ManifestFeature{{Name: "mcp", Enabled: true, Options: direct()}}, got,
		"mcp is on by default, and the root carries direct")

	assert.Empty(t, FeatureOptionsOf(recoverFeatureOptions(nil, readRootView([]byte("package root\n")))),
		"a root at the defaults records nothing")

	assert.Empty(t, FeatureOptionsOf(recoverFeatureOptions([]ManifestFeature{{Name: "mcp"}}, root)),
		"a disabled feature renders nothing, so nothing is recovered")

	assert.Empty(t, FeatureOptionsOf(recoverFeatureOptions(nil, readRootView([]byte("not go")))))
}

func TestRecoverFeatureOptions_ReadsConstantsAndCalls(t *testing.T) {
	t.Parallel()

	host := []scaffold.Feature{keySourced{}}
	features := []ManifestFeature{on("host")}

	got := recoverFeatureOptionsFrom(host, features, readRootView([]byte(rootWithDirectMCP)))
	assert.Equal(t, map[string]map[string]string{"host": {"source": "external"}}, FeatureOptionsOf(got))

	atDefault := `package root

const hostKeySource = "embedded"
`
	assert.Empty(t, FeatureOptionsOf(recoverFeatureOptionsFrom(host, features, readRootView([]byte(atDefault)))))
}
