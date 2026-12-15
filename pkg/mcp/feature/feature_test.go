package feature_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/mcp/feature"
	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
)

func TestSpec_SetsTheModeOnlyWhenDirect(t *testing.T) {
	t.Parallel()

	f := feature.Feature{}

	compact, err := f.Spec(scaffold.WithDefaults(f, nil))
	require.NoError(t, err)
	assert.Equal(t, []string{"mcp"}, compact.Commands)
	assert.Empty(t, compact.ToolFields, "compact is props.MCPConfig's zero value")

	direct, err := f.Spec(map[string]string{"mode": "direct"})
	require.NoError(t, err)
	assert.Equal(t, []scaffold.ToolField{{
		Field: "MCP", Type: "MCPConfig", Values: []scaffold.FieldValue{{Name: "Mode", PropsConst: "MCPDirect"}},
	}}, direct.ToolFields)
	require.NoError(t, direct.Validate())
}

func TestSpec_RefusesAnotherMode(t *testing.T) {
	t.Parallel()

	_, err := feature.Feature{}.Spec(map[string]string{"mode": "chatty"})
	assert.ErrorIs(t, err, scaffold.ErrBadValue)
}
