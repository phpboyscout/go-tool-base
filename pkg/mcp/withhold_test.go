package mcp_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/phpboyscout/go/mcp/cli"
	mcpcobra "gitlab.com/phpboyscout/go/mcp/cobra"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/mcp"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

func leaf(use string) *cobra.Command {
	return &cobra.Command{Use: use, Short: use, Run: func(*cobra.Command, []string) {}}
}

// surface binds a tree holding a built-in with two subcommands, a command
// attached from another module, a group whose one child is stamped as
// included, two commands kept off MCP as the plugin host keeps its own, and
// one the author excluded,
// and returns the names of the operations the tool's lists leave.
func surface(t *testing.T, lists props.MCPConfig) []string {
	t.Helper()

	root := &cobra.Command{Use: "tool"}

	config := setup.Wrap(props.ConfigCmd, &cobra.Command{Use: "config", Short: "c", RunE: setup.GroupRunE})
	config.Register(setup.Wrap(props.ConfigCmd, leaf("get")), setup.Wrap(props.ConfigCmd, leaf("trust")))

	keys := setup.Wrap("", &cobra.Command{Use: "keys", Short: "k", RunE: setup.GroupRunE})
	keys.Register(setup.Wrap("", leaf("mint")), setup.IncludeInMCP(setup.Wrap("", leaf("publish"))))

	plugin := setup.Wrap("plugins", &cobra.Command{Use: "plugin", Short: "p", RunE: setup.GroupRunE})
	plugin.Register(setup.IncludeInMCP(setup.Wrap("plugins", leaf("trust"))))
	setup.KeepOffMCP(plugin.Command)

	root.AddCommand(config.Command, keys.Command, setup.Wrap("", leaf("sign")).Command, leaf("post"),
		plugin.Command, setup.KeepOffMCP(leaf("deploy")), setup.ExcludeFromMCP(setup.Wrap("", leaf("draft"))).Command)

	p := &props.Props{Tool: props.Tool{Name: "tool", MCP: lists}, Logger: logger.NewNoop()}

	binding, err := mcpcobra.Bind(root, append(mcp.BindingOptions(p), mcpcobra.WithExecutable(os.Args[0]))...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = binding.Shutdown(context.Background()) })

	names := make([]string, 0, len(binding.Operations()))
	for _, operation := range binding.Operations() {
		names = append(names, operation.Definition.Name)
	}

	slices.Sort(names)

	return names
}

// unstamped are surface's commands that carry no enable of their own.
var unstamped = []string{"config/get", "config/trust", "keys/mint", "post", "sign"}

// Spec 0213 D2: a listed path covers its subtree and no annotation overrules
// it. Spec 0232 D1: nor does the enable list.
func TestBindingOptions_WithholdsListedCommands(t *testing.T) {
	t.Parallel()

	everything := []string{"tool_config_get", "tool_config_trust", "tool_keys_mint", "tool_keys_publish", "tool_post", "tool_sign"}

	for name, tc := range map[string]struct {
		withhold []string
		gone     []string
	}{
		"an empty list withholds nothing":                  {},
		"a built-in's subcommand":                          {withhold: []string{"config/trust"}, gone: []string{"tool_config_trust"}},
		"a command attached from another module":           {withhold: []string{"sign"}, gone: []string{"tool_sign"}},
		"a command the tool wrote itself":                  {withhold: []string{"post"}, gone: []string{"tool_post"}},
		"a group takes its subtree, an included child too": {withhold: []string{"keys"}, gone: []string{"tool_keys_mint", "tool_keys_publish"}},
		"a command stamped as included":                    {withhold: []string{"keys/publish"}, gone: []string{"tool_keys_publish"}},
		"several paths":                                    {withhold: []string{"sign", "config/trust", "keys"}, gone: []string{"tool_sign", "tool_config_trust", "tool_keys_mint", "tool_keys_publish"}},
		"a path is whole segments, not a prefix":           {withhold: []string{"key", "config/tru", "pos"}},
		"a path is anchored at the root":                   {withhold: []string{"trust", "publish"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			want := slices.DeleteFunc(slices.Clone(everything), func(operation string) bool { return slices.Contains(tc.gone, operation) })
			assert.Equal(t, want, surface(t, props.MCPConfig{Enable: unstamped, Withhold: tc.withhold}))
		})
	}
}

// Spec 0232 D1: only a command that is itself enabled is on the surface.
func TestBindingOptions_ExposesOnlyWhatIsEnabled(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		enable []string
		want   []string
	}{
		"nothing listed leaves the stamped command": {want: []string{"tool_keys_publish"}},
		"a listed command":                          {enable: []string{"config/get", "post"}, want: []string{"tool_config_get", "tool_keys_publish", "tool_post"}},
		"a listed parent enables no child":          {enable: []string{"config", "keys"}, want: []string{"tool_keys_publish"}},
		"a path is anchored at the root":            {enable: []string{"get", "mint"}, want: []string{"tool_keys_publish"}},
		"a path is whole segments, not a prefix":    {enable: []string{"config/ge", "pos"}, want: []string{"tool_keys_publish"}},
		"an excluded command stays off, listed":     {enable: []string{"draft"}, want: []string{"tool_keys_publish"}},
		"a command kept off stays off, listed":      {enable: []string{"deploy", "plugin/trust"}, want: []string{"tool_keys_publish"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, surface(t, props.MCPConfig{Enable: tc.enable}))
		})
	}
}

// Spec 0213 D8: a typo guarding a command fails the author's first run
// instead of shipping.
func TestNewCmdMCP_RefusesToServeOnAStalePath(t *testing.T) {
	t.Parallel()

	for _, serving := range []string{"start", "stream", "tools"} {
		t.Run(serving, func(t *testing.T) {
			t.Parallel()

			err := runMCP(t, props.Tool{Name: "tool", MCP: props.MCPConfig{Withhold: []string{"config/get", "sgin", "config/nope"}}}, serving)
			require.ErrorIs(t, err, mcp.ErrWithheldPathNotFound)
			assert.Contains(t, err.Error(), "sgin")
			assert.Contains(t, err.Error(), "config/nope")
			assert.NotContains(t, err.Error(), "config/get", "a path that names a command is not reported")
		})
	}
}

// Spec 0232 D4: a mistyped enable fails the author's first run rather than
// leaving the command quietly off.
func TestNewCmdMCP_RefusesToServeOnAStaleEnabledPath(t *testing.T) {
	t.Parallel()

	err := runMCP(t, props.Tool{Name: "tool", MCP: props.MCPConfig{Enable: []string{"secret", "pots"}}}, "tools")
	require.ErrorIs(t, err, mcp.ErrEnabledPathNotFound)
	assert.Contains(t, err.Error(), "pots")
	assert.NotContains(t, err.Error(), "secret", "a path that names a command is not reported")

	names, err := exportedNames(t, props.Tool{Name: "tool", MCP: props.MCPConfig{Enable: []string{"secret"}}})
	require.NoError(t, err)
	assert.Equal(t, []string{"tool_config_get", "tool_post", "tool_secret"}, names)
}

// Spec 0232 D10: the plugin host's commands never reach the surface, so an
// enable naming one fails the author's first run rather than doing nothing.
func TestNewCmdMCP_RefusesToServeOnAnEnabledPathKeptOff(t *testing.T) {
	t.Parallel()

	for _, serving := range []string{"start", "stream", "tools"} {
		t.Run(serving, func(t *testing.T) {
			t.Parallel()

			err := runMCP(t, props.Tool{Name: "tool", MCP: props.MCPConfig{Enable: []string{"post", "deploy", "plugin/trust"}}}, serving)
			require.ErrorIs(t, err, mcp.ErrEnabledPathKeptOff)
			assert.Contains(t, err.Error(), "deploy, plugin/trust")
			assert.NotContains(t, err.Error(), "post", "a path that may be published is not reported")
		})
	}
}

// Spec 0232 D8: an exclusion in the code beats an enable for the same command,
// and beats the framework's own defaults beneath it.
func TestNewCmdMCP_AnExclusionHolds(t *testing.T) {
	t.Parallel()

	build := func(t *testing.T, enable ...string) (*cobra.Command, interface{ Contains(string) bool }, string) {
		t.Helper()

		log := logger.NewBuffer()
		p := &props.Props{Tool: props.Tool{Name: "tool", MCP: props.MCPConfig{Enable: enable}}, Logger: log}

		config := setup.Wrap(props.ConfigCmd, &cobra.Command{Use: "config", Short: "c", RunE: setup.GroupRunE})
		config.Register(
			setup.IncludeInMCPByDefault(setup.Wrap(props.ConfigCmd, leaf("get"))),
			setup.IncludeInMCPByDefault(setup.Wrap(props.ConfigCmd, leaf("list"))),
			setup.IncludeInMCP(setup.Wrap(props.ConfigCmd, leaf("show"))),
			setup.IncludeInMCP(setup.ExcludeFromMCP(setup.Wrap(props.ConfigCmd, leaf("edit")))),
		)
		setup.ExcludeFromMCP(config)

		root := &cobra.Command{Use: "tool", SilenceUsage: true, SilenceErrors: true}
		root.AddCommand(config.Command, setup.ExcludeFromMCP(setup.Wrap("", leaf("post"))).Command,
			mcp.NewCmdMCP(p, &slog.LevelVar{}, cli.WithBinding(mcpcobra.WithExecutable(os.Args[0]))).Command)

		out := filepath.Join(t.TempDir(), "tools.json")
		root.SetArgs([]string{"mcp", "tools", "--output", out})
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)

		return root, log, out
	}

	served := func(t *testing.T, out string) []string {
		t.Helper()

		raw, err := os.ReadFile(out)
		require.NoError(t, err)

		return toolNames(t, []byte(`{"tools":`+string(raw)+`}`))
	}

	t.Run("over the defaults beneath it", func(t *testing.T) {
		t.Parallel()

		root, log, out := build(t)
		require.NoError(t, root.Execute())
		assert.Equal(t, []string{"tool_config_show"}, served(t, out))
		assert.True(t, log.Contains("on: config/edit."), "a command both excluded and included is named")
	})

	t.Run("but a subcommand enabled by path is on", func(t *testing.T) {
		t.Parallel()

		root, _, out := build(t, "config/get")
		require.NoError(t, root.Execute())
		assert.Equal(t, []string{"tool_config_get", "tool_config_show"}, served(t, out))
	})

	t.Run("an enabled path naming the excluded command is refused", func(t *testing.T) {
		t.Parallel()

		root, _, _ := build(t, "post", "config/get")
		err := root.Execute()
		require.ErrorIs(t, err, mcp.ErrEnabledPathExcluded)
		assert.Contains(t, err.Error(), "post")
		assert.NotContains(t, err.Error(), "config/get")
	})
}

func runMCP(t *testing.T, author props.Tool, args ...string) error {
	t.Helper()

	root, _ := toolFor(t, author)
	root.SetArgs(append([]string{"mcp"}, args...))
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)

	return root.Execute()
}

func exportedNames(t *testing.T, author props.Tool) ([]string, error) {
	t.Helper()

	out := filepath.Join(t.TempDir(), "tools.json")

	if err := runMCP(t, author, "tools", "--output", out); err != nil {
		return nil, err
	}

	raw, err := os.ReadFile(out)
	require.NoError(t, err)

	return toolNames(t, []byte(`{"tools":`+string(raw)+`}`)), nil
}

func TestNewCmdMCP_ServesWithTheListApplied(t *testing.T) {
	t.Parallel()

	names, err := exportedNames(t, props.Tool{Name: "tool", MCP: props.MCPConfig{Withhold: []string{"config"}}})
	require.NoError(t, err)
	assert.Equal(t, []string{"tool_post"}, names)
}

// The root registers no command for a feature that is off, so its path
// matching nothing is not a typo.
func TestNewCmdMCP_APathUnderAFeatureThatIsOffIsNotStale(t *testing.T) {
	t.Parallel()

	withheld := props.MCPConfig{Withhold: []string{"update"}}

	_, err := exportedNames(t, props.Tool{Name: "tool", MCP: withheld, Features: props.SetFeatures(props.Disable(props.UpdateCmd))})
	require.NoError(t, err)

	_, err = exportedNames(t, props.Tool{Name: "tool", MCP: withheld})
	require.ErrorIs(t, err, mcp.ErrWithheldPathNotFound, "update is on by default, and this tree has no update command")
}
