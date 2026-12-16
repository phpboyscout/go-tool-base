//go:build unix

package pluginhost

import (
	"bytes"
	"context"
	"testing"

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
