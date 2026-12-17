package pluginhost

import (
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

func flagNamed(name, short string, persistent bool) *pluginv1.Flag {
	return &pluginv1.Flag{Name: name, Shorthand: short, Persistent: persistent, Type: pluginv1.Flag_TYPE_BOOL}
}

func treeWith(rootFlags, childFlags []*pluginv1.Flag) *pluginv1.Command {
	return &pluginv1.Command{
		Name:  "noddy",
		Flags: rootFlags,
		Commands: []*pluginv1.Command{{
			Name:     "tools",
			Flags:    childFlags,
			Runnable: true,
		}},
	}
}

func TestCheckFlagTree_RefusesWhatCobraCannotBuild(t *testing.T) {
	t.Parallel()

	for name, root := range map[string]*pluginv1.Command{
		"a duplicate name":              treeWith([]*pluginv1.Flag{flagNamed("x", "", false), flagNamed("x", "", true)}, nil),
		"a two-letter shorthand":        treeWith(nil, []*pluginv1.Flag{flagNamed("x", "xy", false)}),
		"a shorthand that is not ASCII": treeWith(nil, []*pluginv1.Flag{flagNamed("x", "é", false)}),
		"no name":                       treeWith(nil, []*pluginv1.Flag{flagNamed("", "", false)}),
		"a shorthand used twice":        treeWith([]*pluginv1.Flag{flagNamed("verbose", "v", false), flagNamed("version", "v", false)}, nil),
		"a shorthand its parent passes down": treeWith(
			[]*pluginv1.Flag{flagNamed("verbose", "v", true)},
			[]*pluginv1.Flag{flagNamed("version", "v", false)},
		),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, checkFlagTree("noddy", root), ErrPluginRefused)

			assert.NotPanics(t, func() { exerciseDisplay(displayTree("tool", "noddy", root)) },
				"help and completion skip what a hand-edited trust record breaks")
		})
	}
}

func TestCheckFlagTree_AllowsWhatCobraBuilds(t *testing.T) {
	t.Parallel()

	root := treeWith(
		[]*pluginv1.Flag{flagNamed("verbose", "v", true), flagNamed("quiet", "q", false)},
		[]*pluginv1.Flag{flagNamed("quiet", "q", false), flagNamed("verbose", "v", false), flagNamed("x", "", false)},
	)

	require.NoError(t, checkFlagTree("noddy", root), "a child may reuse a shorthand its parent keeps to itself, or redeclare an inherited flag")

	tools, _, err := displayTree("tool", "noddy", root).Find([]string{"tools"})
	require.NoError(t, err)
	assert.NotNil(t, tools.Flags().Lookup("quiet"))
	assert.NotPanics(t, func() { exerciseDisplay(tools.Root()) })
}

// exerciseDisplay builds the help and completion of every command, which is
// where cobra merges inherited flags and panics on a clash.
func exerciseDisplay(c *cobra.Command) {
	_ = c.UsageString()
	_ = c.InheritedFlags()

	for _, sub := range c.Commands() {
		exerciseDisplay(sub)
	}
}
