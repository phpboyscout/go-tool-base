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
		return &pluginv1.DescribeResponse{Secrets: []string{"plugins.Noddy.token"}}, nil
	}

	_, err := h.Trust(t.Context(), "noddy", TrustOptions{Scope: ScopeUser})
	require.ErrorIs(t, err, ErrSecretRefused, "D42")
}

func TestTrust_RefusesAConfigKeyItWouldRefuseAtRun(t *testing.T) {
	t.Parallel()

	for name, desc := range map[string]*pluginv1.DescribeResponse{
		"a key above a secret":     {Secrets: []string{"plugins.noddy.token"}, ConfigKeys: []*pluginv1.ConfigKey{{Key: "plugins.noddy", Field: "name"}}},
		"another plugin's section": {ConfigKeys: []*pluginv1.ConfigKey{{Key: "plugins.other.token", Field: "name"}}},
		"a host credential":        {ConfigKeys: []*pluginv1.ConfigKey{{Key: "github.auth.value", Field: "name"}}},
		"a message holding one":    {Config: credentialTestSchema(t), ConfigKeys: []*pluginv1.ConfigKey{{Key: "github", Field: "forge_auth"}}},
		"a field read whole":       {Config: credentialTestSchema(t), ConfigKeys: []*pluginv1.ConfigKey{{Key: "github", Field: "extra"}}},
		"a recursive message":      {Config: credentialTestSchema(t), ConfigKeys: []*pluginv1.ConfigKey{{Key: "github", Field: "node"}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h, p := testLaunchHost(t, "1.2.3")
			installNoddy(t, h, p.Binary)

			h.describer = func(context.Context, Prepared) (*pluginv1.DescribeResponse, error) { return desc, nil }

			_, err := h.Trust(t.Context(), "noddy", TrustOptions{Scope: ScopeUser})
			require.ErrorIs(t, err, ErrConfigRefused, "refused where the user is looking, not only at every run")
		})
	}
}
