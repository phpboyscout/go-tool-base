//go:build unix

package pluginhost

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

func trustedNoddy(t *testing.T) *Host {
	t.Helper()

	h, p := testLaunchHost(t, "1.2.3")
	installNoddy(t, h, p.Binary)

	_, err := h.Trust(t.Context(), "noddy", TrustOptions{Scope: ScopeUser})
	require.NoError(t, err)

	return h
}

func helpText(t *testing.T, h *Host, args ...string) string {
	t.Helper()

	var out bytes.Buffer
	require.NoError(t, h.help(t.Context(), "noddy", args, &out))

	return out.String()
}

func TestHelp_PrintsTheCachedTree(t *testing.T) {
	t.Parallel()

	h := trustedNoddy(t)
	h.describer = func(context.Context, Prepared) (*pluginv1.DescribeResponse, error) {
		t.Fatal("help launched the plugin (spec 0223 D50)")

		return nil, nil
	}

	root := helpText(t, h)
	assert.Contains(t, root, "tool noddy [command]")
	assert.Contains(t, root, "echo")

	echo := helpText(t, h, "echo")
	assert.Contains(t, echo, "tool noddy echo")
	assert.Contains(t, echo, "--shout")
	assert.Contains(t, echo, "-p, --prefix string")
}

func TestHelp_APluginNeverTrustedNamesTheTrustCommand(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")
	installNoddy(t, h, p.Binary)
	h.Tool.Plugins.Unverified = false

	assert.Contains(t, helpText(t, h), "tool plugin trust noddy")
}

func TestHelp_UnverifiedWithNothingCachedAsksThePlugin(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")
	installNoddy(t, h, p.Binary)

	assert.Contains(t, helpText(t, h), "echo", "D50's exception")
}

func TestComplete_OffersFromTheCacheOnly(t *testing.T) {
	t.Parallel()

	h := trustedNoddy(t)

	assert.Contains(t, h.complete("noddy", nil, "e"), "echo")
	assert.NotContains(t, h.complete("noddy", nil, "e"), "secret")
	assert.Contains(t, h.complete("noddy", []string{"echo"}, "--"), "--shout")

	untrusted, p := testLaunchHost(t, "1.2.3")
	installNoddy(t, untrusted, p.Binary)
	assert.Empty(t, untrusted.complete("noddy", nil, ""), "D31: nothing cached, nothing offered")
}

func TestHelpArgs(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		args  []string
		rest  []string
		asked bool
	}{
		"no help":          {args: []string{"echo", "hi"}},
		"long":             {args: []string{"echo", "--shout", "--help"}, rest: []string{"echo", "--shout"}, asked: true},
		"short":            {args: []string{"-h"}, asked: true},
		"after the dashes": {args: []string{"echo", "--", "--help"}, rest: []string{"echo"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			rest, asked := helpArgs(tc.args)
			assert.Equal(t, tc.asked, asked)

			if tc.asked {
				assert.Equal(t, tc.rest, rest)
			}
		})
	}
}

func TestHelp_AFlagValueIsNotACommandWord(t *testing.T) {
	t.Parallel()

	h := trustedNoddy(t)

	assert.Contains(t, helpText(t, h, "echo", "--prefix", "tools", "--shout"), "tool noddy echo")
}

// throughRoot runs args through a tool root holding the plugin command, as a
// shell's completion or `<tool> help` would, and returns what it printed.
func throughRoot(t *testing.T, h *Host, args ...string) string {
	t.Helper()

	root := &cobra.Command{Use: "mytool"}
	root.PersistentFlags().Bool("ci", false, "")
	root.PersistentFlags().String("config", "", "")
	root.AddCommand(pluginCommand(h, "noddy").Command)

	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(io.Discard)
	root.SetArgs(args)
	require.NoError(t, root.ExecuteContext(t.Context()))

	return out.String()
}

func TestComplete_OffersAPersistentFlagWhereItApplies(t *testing.T) {
	t.Parallel()

	h := trustedNoddy(t)

	assert.Contains(t, h.complete("noddy", []string{"tools"}, "-"), "--verbose", "declared on tools")
	assert.Contains(t, h.complete("noddy", []string{"tools", "deep"}, "-"), "--verbose", "inherited from tools")
	assert.Contains(t, throughRoot(t, h, "__complete", "noddy", "tools", "deep", "-"), "--verbose")
}

func TestComplete_TheToolsOwnFlagsAreNotThePlugins(t *testing.T) {
	t.Parallel()

	h := trustedNoddy(t)

	for _, args := range [][]string{
		{"__complete", "noddy", "--ci", "echo", "-"},
		{"__complete", "noddy", "--config", "/etc/mytool.yaml", "echo", "-"},
		{"__complete", "noddy", "echo", "--ci", "-"},
	} {
		assert.Contains(t, throughRoot(t, h, args...), "--shout", "as a run reads them: %q", args)
	}
}

func TestHelp_TheHelpCommandShowsThePluginsTree(t *testing.T) {
	t.Parallel()

	assert.Contains(t, throughRoot(t, trustedNoddy(t), "help", "noddy"), "echo")
}

// Cobra's help command shows a command it never executed, whose context is
// nil, so help must not hand that on (#296).
func TestHelp_TheHelpFuncRunsWithoutAContext(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")
	installNoddy(t, h, p.Binary)

	asked, withContext := false, false

	h.describer = func(ctx context.Context, _ Prepared) (*pluginv1.DescribeResponse, error) {
		asked, withContext = true, ctx != nil

		return &pluginv1.DescribeResponse{}, nil
	}

	cmd := pluginCommand(h, "noddy").Command
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	require.Nil(t, cmd.Context())

	cmd.HelpFunc()(cmd, nil)
	require.True(t, asked)
	assert.True(t, withContext, "the plugin is asked with a context")
}
