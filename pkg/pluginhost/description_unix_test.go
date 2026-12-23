//go:build unix

package pluginhost

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

// installNoddy puts the test plugin in a fresh tool directory of h's, as the
// plugin "noddy", with verification off so it needs no signature.
func installNoddy(t *testing.T, h *Host, binary []byte) {
	t.Helper()

	h.UserDir = privateDir(t)
	h.Tool.Plugins.Unverified = true

	dir := h.PluginDir()
	require.NoError(t, os.Mkdir(dir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, h.Tool.Name+"-noddy"), binary, 0o700))
}

func TestTrust_RecordsTheTreeAndWhatThePluginAsksFor(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")
	installNoddy(t, h, p.Binary)

	record, err := h.Trust(t.Context(), "noddy", TrustOptions{Scope: ScopeUser})
	require.NoError(t, err)

	assert.Equal(t, []string{"plugins.noddy.token"}, record.ApprovedSecrets, "spec 0223 D35")

	files, err := h.TrustFiles()
	require.NoError(t, err)

	tree, err := files.User.Plugins["noddy"].CachedTree()
	require.NoError(t, err)
	require.NotNil(t, tree, "D45")
	assert.Equal(t, "noddy", tree.GetName())

	var names []string
	for _, c := range tree.GetCommands() {
		names = append(names, c.GetName())
	}

	assert.Contains(t, names, "echo")
}

func TestRecord_CachedTreeIsNilWithoutOne(t *testing.T) {
	t.Parallel()

	tree, err := Record{}.CachedTree()
	require.NoError(t, err)
	assert.Nil(t, tree)
}

func TestTrust_RefusesASecretOutsideThePluginsSection(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")
	installNoddy(t, h, p.Binary)

	h.describer = func(context.Context, Prepared) (*pluginv1.DescribeResponse, error) {
		return withCommand(&pluginv1.DescribeResponse{Secrets: []string{"plugins.Noddy.token"}}), nil
	}

	_, err := h.Trust(t.Context(), "noddy", TrustOptions{Scope: ScopeUser})
	require.ErrorIs(t, err, ErrPluginDefinition, "D42")
	require.ErrorContains(t, err, "plugins.Noddy.token")
}

func TestTrust_RefusesAConfigKeyItWouldRefuseAtRun(t *testing.T) {
	t.Parallel()

	filling := func(key, field string, secrets ...string) *pluginv1.DescribeResponse {
		return &pluginv1.DescribeResponse{
			Config: credentialTestSchema(t), Secrets: secrets, ConfigKeys: []*pluginv1.ConfigKey{{Key: key, Field: field}},
		}
	}

	for name, tc := range map[string]struct {
		desc *pluginv1.DescribeResponse
		is   error
		want string
	}{
		"a key above a secret":     {filling("plugins.noddy", "forge", "plugins.noddy.token"), ErrPluginDefinition, "would carry the secret plugins.noddy.token"},
		"another plugin's section": {filling("plugins.other", "forge"), ErrPluginDefinition, "outside the plugin's own section"},
		"a host credential":        {filling("github.auth", "forge"), ErrConfigRefused, "host credential github.auth.url"},
		"a message holding one":    {filling("github", "forge_auth"), ErrConfigRefused, "host credential github.auth.value"},
		"a field read whole":       {filling("github", "extra"), ErrPluginDefinition, "read whole at github"},
		"a recursive message":      {filling("github", "node"), ErrPluginDefinition, "read whole at github.auth"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h, p := testLaunchHost(t, "1.2.3")
			installNoddy(t, h, p.Binary)
			DescribeAs(h, withCommand(tc.desc))

			_, err := h.Trust(t.Context(), "noddy", TrustOptions{Scope: ScopeUser})
			require.ErrorIs(t, err, tc.is, "refused where the user is looking, not only at every run")
			require.ErrorContains(t, err, tc.want)
		})
	}
}
