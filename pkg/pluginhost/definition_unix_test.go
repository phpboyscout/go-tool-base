//go:build unix

package pluginhost

import (
	"io"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

// A trust record can be edited by hand, so the secrets it approves are kept
// out of the config at the run as well (spec 0223 D80).
func TestRun_ChecksTheDefinitionWithTheApprovedSecrets(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")
	p.Selection.Record.ApprovedSecrets = []string{"plugins.noddy.name"}

	res := runNoddy(t, t.Context(), h, p, "echo", "hi")
	require.ErrorIs(t, res.err, ErrPluginDefinition)
	assert.Contains(t, res.err.Error(), "would read the secret plugins.noddy.name")
	assert.Empty(t, res.stdout)
}

func TestCheckDefinition_RefusesAFlagTheToolTakesForItself(t *testing.T) {
	t.Parallel()

	toolFlags := pflag.NewFlagSet("tool", pflag.ContinueOnError)
	toolFlags.StringP("region", "r", "", "")

	for name, tc := range map[string]struct {
		flag *pluginv1.Flag
		want string
	}{
		"its name":      {&pluginv1.Flag{Name: "region"}, "--region, which tool takes for itself"},
		"its shorthand": {&pluginv1.Flag{Name: "recursive", Shorthand: "r"}, "-r, which tool takes for itself"},
		"neither":       {&pluginv1.Flag{Name: "regions", Shorthand: "R"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h := &Host{toolFlags: toolFlags}
			h.Tool.Name = "tool"

			err := h.checkDefinition("noddy", &pluginv1.DescribeResponse{Root: treeWith(nil, []*pluginv1.Flag{tc.flag})}, nil)
			if tc.want == "" {
				require.NoError(t, err)

				return
			}

			require.ErrorIs(t, err, ErrPluginDefinition)
			assert.Contains(t, err.Error(), `the command "noddy tools" has the flag `+tc.want)
		})
	}
}

// Both commands learn the tool's flags from the root they run under.
func TestCommands_RefuseAFlagTheToolTakesForItself(t *testing.T) {
	t.Parallel()

	run := func(h *Host, args ...string) error {
		root := &cobra.Command{Use: "tool", SilenceErrors: true, SilenceUsage: true}
		root.PersistentFlags().Bool("shout", false, "")
		root.AddCommand(pluginCommand(h, "noddy").Command, h.Command().Command)
		root.SetOut(io.Discard)
		root.SetArgs(args)

		return root.ExecuteContext(t.Context())
	}

	h, p := testLaunchHost(t, "1.2.3")
	installNoddy(t, h, p.Binary)

	require.ErrorIs(t, run(h, "plugin", "trust", "noddy"), ErrPluginDefinition)

	require.ErrorIs(t, run(trustedNoddy(t), "noddy", "echo", "hi"), ErrPluginDefinition, "a tool that gained the flag after the trust")
}
