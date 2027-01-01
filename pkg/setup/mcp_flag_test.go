package setup

import (
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWithholdFlagFromMCP(t *testing.T) {
	t.Parallel()

	parent := &cobra.Command{Use: "store"}
	parent.PersistentFlags().Bool("wipe", false, "")

	child := &cobra.Command{Use: "drop"}
	child.Flags().Bool("force", false, "")
	child.Flags().Bool("quiet", false, "")
	parent.AddCommand(child)

	WithholdFlagFromMCP(child, "force")
	assert.True(t, IsFlagWithheldFromMCP(child.Flags().Lookup("force")))
	assert.False(t, IsFlagWithheldFromMCP(child.Flags().Lookup("quiet")))

	WithholdFlagFromMCP(parent, "wipe")
	assert.True(t, IsFlagWithheldFromMCP(child.InheritedFlags().Lookup("wipe")), "one mark covers the subtree")
	assert.Empty(t, MCPFlagsNotFound(child))
}

func TestWithholdFlagFromMCP_RemembersAFlagTheCommandDoesNotDeclare(t *testing.T) {
	t.Parallel()

	parent := &cobra.Command{Use: "store"}
	parent.PersistentFlags().Bool("wipe", false, "")

	child := &cobra.Command{Use: "drop", Run: func(*cobra.Command, []string) {}}
	parent.AddCommand(child)

	WithholdFlagFromMCP(child, "froce")

	// Parsing merges the parent's flags into the child's own set.
	require.NoError(t, child.ParseFlags(nil))
	WithholdFlagFromMCP(child, "wipe")

	assert.Equal(t, []string{"froce", "wipe"}, MCPFlagsNotFound(child), "an inherited flag is marked where it is declared")
	assert.False(t, IsFlagWithheldFromMCP(parent.PersistentFlags().Lookup("wipe")))

	assert.NotPanics(t, func() { WithholdFlagFromMCP(nil, "force") })
	assert.Empty(t, MCPFlagsNotFound(nil))
	assert.False(t, IsFlagWithheldFromMCP(nil))
}
