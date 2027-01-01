package mcp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/phpboyscout/go/mcp/cli"
	mcpcobra "gitlab.com/phpboyscout/go/mcp/cobra"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/mcp"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
	"gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

// flagTool is a tool whose `post` marks its own --force, and whose `store`
// group marks a persistent --wipe that `store drop` inherits and `store list`
// replaces with a flag of its own.
func flagTool(t *testing.T, mode props.MCPMode, extra ...cli.Option) *cobra.Command {
	t.Helper()

	post := leaf("post")
	post.Flags().Bool("force", false, "overwrite")
	post.Flags().String("channel", "", "target")
	setup.WithholdFlagFromMCP(post, "force")

	store := &cobra.Command{Use: "store", Short: "s", RunE: setup.GroupRunE}
	store.PersistentFlags().Bool("wipe", false, "wipe")
	setup.WithholdFlagFromMCP(store, "wipe")

	drop := leaf("drop")
	drop.Flags().String("name", "", "name")

	list := leaf("list")
	list.Flags().Bool("wipe", false, "wipe the screen first")
	store.AddCommand(drop, list)

	return flagToolWith(t, mode, []*cobra.Command{post, store}, extra...)
}

func flagToolWith(t *testing.T, mode props.MCPMode, commands []*cobra.Command, extra ...cli.Option) *cobra.Command {
	t.Helper()

	p := &props.Props{Tool: props.Tool{Name: "tool", MCP: props.MCPConfig{Mode: mode}}, Logger: logger.NewNoop(), Version: version.Info{Version: "1.2.3"}}

	root := &cobra.Command{Use: "tool", SilenceUsage: true, SilenceErrors: true}
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)

	for _, cmd := range commands {
		expose(cmd)
		root.AddCommand(cmd)
	}

	// A call that gets through runs this, never the test binary, which would
	// run the whole suite again.
	stub := filepath.Join(t.TempDir(), "stub")
	require.NoError(t, os.WriteFile(stub, []byte("#!/bin/sh\necho ran\n"), 0o700))

	options := append([]cli.Option{cli.WithBinding(mcpcobra.WithExecutable(stub)), cli.WithLogger(slog.New(slog.DiscardHandler))}, extra...)
	root.AddCommand(mcp.NewCmdMCP(p, &slog.LevelVar{}, options...).Command)

	return root
}

func expose(cmd *cobra.Command) {
	if cmd.HasSubCommands() {
		for _, child := range cmd.Commands() {
			expose(child)
		}

		return
	}

	setup.IncludeInMCP(setup.Wrap("", cmd))
}

func flagSession(t *testing.T, mode props.MCPMode) (*rpc, func()) {
	t.Helper()

	return sessionWith(t, func(extra cli.Option) *cobra.Command { return flagTool(t, mode, extra) })
}

// Spec 0228 D2, D3: a marked flag is off the surface for the command that
// declares it and the ones that inherit it, and a flag that only shares its
// name stays.
func TestNewCmdMCP_WithholdsAMarkedFlag(t *testing.T) {
	t.Parallel()

	assertSurface := func(t *testing.T, flagsOf func(string) map[string]json.RawMessage) {
		t.Helper()

		post := flagsOf("tool_post")
		assert.Contains(t, post, "channel", "the command's other flags are published")
		assert.NotContains(t, post, "force")

		drop := flagsOf("tool_store_drop")
		assert.Contains(t, drop, "name")
		assert.NotContains(t, drop, "wipe", "an inherited flag carries its mark")

		assert.Contains(t, flagsOf("tool_store_list"), "wipe", "a command's own flag of that name is not the marked one")
	}

	t.Run("direct", func(t *testing.T) {
		t.Parallel()

		client, stop := flagSession(t, props.MCPDirect)
		defer stop()

		var list struct {
			Tools []exported `json:"tools"`
		}
		require.NoError(t, json.Unmarshal(client.call(t, "tools/list", `{}`), &list))

		assertSurface(t, func(name string) map[string]json.RawMessage {
			for _, tool := range list.Tools {
				if tool.Name == name {
					return tool.Schema.Properties.Flags.Properties
				}
			}

			require.Fail(t, "not published", name)

			return nil
		})
	})

	t.Run("compact", func(t *testing.T) {
		t.Parallel()

		client, stop := flagSession(t, "")
		defer stop()

		assertSurface(t, func(name string) map[string]json.RawMessage {
			var detailed struct {
				Tool exported `json:"structuredContent"`
			}
			require.NoError(t, json.Unmarshal(client.call(t, "tools/call", `{"name":"get_tool_details","arguments":{"name":"`+name+`"}}`), &detailed))

			return detailed.Tool.Schema.Properties.Flags.Properties
		})
	})
}

func TestNewCmdMCP_RefusesACallSendingAMarkedFlag(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		mode props.MCPMode
		call string
	}{
		"direct":  {mode: props.MCPDirect, call: `{"name":"tool_post","arguments":{"flags":%s}}`},
		"compact": {call: `{"name":"call_tool","arguments":{"name":"tool_post","arguments":{"flags":%s}}}`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			client, stop := flagSession(t, tc.mode)
			defer stop()

			refused := string(client.call(t, "tools/call", fmt.Sprintf(tc.call, `{"channel":"news","force":true}`)))
			assert.Contains(t, refused, "invalid_arguments")
			assert.NotContains(t, refused, "ran", "the command does not run")

			ran := string(client.call(t, "tools/call", fmt.Sprintf(tc.call, `{"channel":"news"}`)))
			assert.Contains(t, ran, "ran", "the same call without the flag runs the command")
		})
	}
}

// Spec 0228 D9: no client could set the flag, so every call would fail.
func TestNewCmdMCP_RefusesToServeWhenACommandRequiresAMarkedFlag(t *testing.T) {
	t.Parallel()

	requiring := func(t *testing.T) *cobra.Command {
		t.Helper()

		post := leaf("post")
		post.Flags().String("token", "", "token")
		require.NoError(t, post.MarkFlagRequired("token"))
		setup.WithholdFlagFromMCP(post, "token")

		return post
	}

	for _, serving := range []string{"start", "stream", "tools"} {
		t.Run(serving, func(t *testing.T) {
			t.Parallel()

			root := flagToolWith(t, "", []*cobra.Command{requiring(t), leaf("list")})
			root.SetArgs([]string{"mcp", serving})

			// A server that wrongly starts stops here instead of hanging the run.
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()

			err := root.ExecuteContext(ctx)
			require.ErrorIs(t, err, mcp.ErrWithheldFlagRequired)
			assert.Contains(t, err.Error(), "post --token")
			assert.NotContains(t, err.Error(), "list")
		})
	}

	t.Run("inherited by the commands beneath", func(t *testing.T) {
		t.Parallel()

		store := &cobra.Command{Use: "store", Short: "s", RunE: setup.GroupRunE}
		store.PersistentFlags().String("token", "", "token")
		require.NoError(t, store.MarkPersistentFlagRequired("token"))
		setup.WithholdFlagFromMCP(store, "token")
		store.AddCommand(leaf("drop"))

		root := flagToolWith(t, "", []*cobra.Command{store})
		root.SetArgs([]string{"mcp", "tools"})

		err := root.Execute()
		require.ErrorIs(t, err, mcp.ErrWithheldFlagRequired)
		assert.Contains(t, err.Error(), "store/drop --token")
	})

	t.Run("not for a command that is off MCP", func(t *testing.T) {
		t.Parallel()

		root := flagToolWith(t, "", []*cobra.Command{leaf("list")})
		root.AddCommand(requiring(t))
		root.SetArgs([]string{"mcp", "tools", "--output", t.TempDir() + "/tools.json"})

		require.NoError(t, root.Execute())
	})
}

// Spec 0228 D2: a name the command does not declare withholds nothing, so the
// server refuses to start and names it. Nothing else in the tool is affected.
func TestNewCmdMCP_RefusesToServeWhenAMarkedFlagIsNotFound(t *testing.T) {
	t.Parallel()

	mistyped := func(ran *bool) *cobra.Command {
		post := leaf("post")
		post.Flags().Bool("force", false, "overwrite")
		setup.WithholdFlagFromMCP(post, "froce")
		setup.WithholdFlagFromMCP(post, "yse")

		post.RunE = func(*cobra.Command, []string) error {
			*ran = true

			return nil
		}

		return post
	}

	for _, serving := range []string{"start", "stream", "tools"} {
		t.Run(serving, func(t *testing.T) {
			t.Parallel()

			root := flagToolWith(t, "", []*cobra.Command{mistyped(new(bool)), leaf("list")})
			root.SetArgs([]string{"mcp", serving})

			// A server that wrongly starts stops here instead of hanging the run.
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()

			err := root.ExecuteContext(ctx)
			require.ErrorIs(t, err, mcp.ErrWithheldFlagNotFound)
			assert.Contains(t, err.Error(), "tool post --froce, tool post --yse")
		})
	}

	t.Run("an ordinary command still runs", func(t *testing.T) {
		t.Parallel()

		ran := false
		root := flagToolWith(t, "", []*cobra.Command{mistyped(&ran)})
		root.SetArgs([]string{"post", "--force"})

		require.NoError(t, root.Execute())
		assert.True(t, ran)
	})

	t.Run("on the root, or on a command that is off MCP", func(t *testing.T) {
		t.Parallel()

		root := flagToolWith(t, "", []*cobra.Command{leaf("list")})
		root.AddCommand(mistyped(new(bool)))
		setup.WithholdFlagFromMCP(root, "tokne")
		root.SetArgs([]string{"mcp", "tools"})

		err := root.Execute()
		require.ErrorIs(t, err, mcp.ErrWithheldFlagNotFound)
		assert.Contains(t, err.Error(), "tool --tokne, tool post --froce")
	})
}
