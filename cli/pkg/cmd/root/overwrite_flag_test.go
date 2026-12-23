package root_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd/root"
	ver "gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

// Every verb that changes an existing project asks before it replaces an edited
// file, and takes the answer up front as --overwrite (spec 0234 D9).
func TestEveryVerbTakesOverwriteAndAsksByDefault(t *testing.T) {
	t.Parallel()

	verbs := [][]string{
		{"annotate"},
		{"attach", "adapter"},
		{"attach", "command"},
		{"detach", "command"},
		{"disable"},
		{"disable", "mcp"},
		{"disable", "signing"},
		{"enable"},
		{"enable", "mcp"},
		{"enable", "plugins"},
		{"enable", "signing"},
		{"generate", "add-flag"},
		{"regenerate", "project"},
		{"set"},
		{"template", "add"},
		{"template", "remove"},
		{"template", "update"},
		{"unset"},
		{"wizard"},
	}

	rootCmd, _, err := root.NewCmdRoot(ver.Info{Version: "test"})
	require.NoError(t, err)

	for _, path := range verbs {
		cmd, rest, err := rootCmd.Find(path)
		require.NoError(t, err)
		require.Empty(t, rest, "gtb has no %v", path)

		flag := cmd.Flags().Lookup("overwrite")
		if assert.NotNil(t, flag, "%s has no --overwrite", cmd.CommandPath()) {
			assert.Equal(t, "ask", flag.DefValue, cmd.CommandPath())
		}
	}
}
