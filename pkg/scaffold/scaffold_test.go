package scaffold_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
)

type modal struct{}

func (modal) Descriptor() props.FeatureDescriptor {
	return props.FeatureDescriptor{ID: "modal", Kind: props.KindLink}
}

func (modal) Options() []scaffold.Option {
	return []scaffold.Option{{Name: "mode", Default: "quiet", Choices: []string{"quiet", "loud"}}}
}

func (modal) Spec(map[string]string) (scaffold.Spec, error) { return scaffold.Spec{}, nil }

func TestCheckValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		values  map[string]string
		wantErr error
	}{
		{name: "none", values: nil},
		{name: "a choice", values: map[string]string{"mode": "loud"}},
		{name: "an unknown option", values: map[string]string{"volume": "11"}, wantErr: scaffold.ErrUnknownOption},
		{name: "a value outside the choices", values: map[string]string{"mode": "shouty"}, wantErr: scaffold.ErrBadValue},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := scaffold.CheckValues(modal{}, tt.values)
			if tt.wantErr == nil {
				assert.NoError(t, err)

				return
			}

			assert.ErrorIs(t, err, tt.wantErr)
		})
	}
}

func TestWithDefaults(t *testing.T) {
	t.Parallel()

	assert.Equal(t, map[string]string{"mode": "quiet"}, scaffold.WithDefaults(modal{}, nil))
	assert.Equal(t, map[string]string{"mode": "loud"}, scaffold.WithDefaults(modal{}, map[string]string{"mode": "loud"}))
}

func TestSpecValidate(t *testing.T) {
	t.Parallel()

	good := scaffold.Spec{
		Consts: []scaffold.Const{{Name: "pluginKeySource", Value: "embedded", Doc: "where the key comes from"}},
		ToolFields: []scaffold.ToolField{{
			Field: "Plugins",
			Type:  "PluginsConfig",
			Values: []scaffold.FieldValue{
				{Name: "KeySource", Const: "pluginKeySource"},
				{Name: "Mode", PropsConst: "MCPDirect"},
				{Name: "Keys", Call: &scaffold.Call{Package: "internal/trustkeys", Func: "PluginKeys"}},
			},
		}},
	}
	require.NoError(t, good.Validate())

	tests := map[string]scaffold.Spec{
		"a const that is not an identifier": {Consts: []scaffold.Const{{Name: "plugin-key", Value: true}}},
		"a const of an unsupported type":    {Consts: []scaffold.Const{{Name: "k", Value: 1.5}}},
		"a field value with no source":      {ToolFields: []scaffold.ToolField{{Field: "F", Type: "T", Values: []scaffold.FieldValue{{Name: "A"}}}}},
		"a field value with two sources": {ToolFields: []scaffold.ToolField{{Field: "F", Type: "T", Values: []scaffold.FieldValue{
			{Name: "A", Const: "k", PropsConst: "X"},
		}}}},
		"a reference to an undeclared const": {ToolFields: []scaffold.ToolField{{Field: "F", Type: "T", Values: []scaffold.FieldValue{
			{Name: "A", Const: "missing"},
		}}}},
		"a file path that escapes the project": {Files: []scaffold.File{{Path: "../outside.go"}}},
		"an absolute file path":                {Files: []scaffold.File{{Path: "/etc/passwd"}}},
	}

	for name, spec := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.ErrorIs(t, spec.Validate(), scaffold.ErrInvalidSpec)
		})
	}
}

func TestRenderFiles(t *testing.T) {
	t.Parallel()

	spec := scaffold.Spec{Files: []scaffold.File{
		{Path: "cmd/{{.Name}}/plugins.go", Body: "package main\n\nimport _ \"{{.ModulePath}}/internal/trustkeys\"\n"},
		{Path: "internal/trustkeys/plugins/.gitkeep"},
	}}

	got, err := spec.RenderFiles(scaffold.Vars{Name: "tool", ModulePath: "example.com/tool"})
	require.NoError(t, err)
	assert.Equal(t, []scaffold.RenderedFile{
		{Path: "cmd/tool/plugins.go", Body: []byte("package main\n\nimport _ \"example.com/tool/internal/trustkeys\"\n")},
		{Path: "internal/trustkeys/plugins/.gitkeep", Body: []byte{}},
	}, got)

	_, err = scaffold.Spec{Files: []scaffold.File{{Path: "{{.Missing}}"}}}.RenderFiles(scaffold.Vars{})
	assert.ErrorIs(t, err, scaffold.ErrInvalidSpec)
}
