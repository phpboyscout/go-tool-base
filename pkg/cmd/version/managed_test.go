package version

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/errorhandling"
	"gitlab.com/phpboyscout/go/features"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
	ver "gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

// Spec 0217 D3: a managed install's version makes no probe and gives no
// reminder; --check is an explicit question, so it still asks, and both say
// who manages the install.
func TestNewCmdVersion_ManagedInstall(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv(setup.InstallManagerEnvVariable, "mise")
	t.Setenv(setup.InstallUpgradeEnvVariable, "mise upgrade test-tool")

	run := func(t *testing.T, args ...string) (string, interface{ Contains(string) bool }) {
		t.Helper()

		l := logger.NewBuffer()
		props := &p.Props{
			Tool: p.Tool{Name: "test-tool", ReleaseSource: p.ReleaseSource{Type: "github", Owner: "owner", Repo: "repo"},
				ReleaseProvider: releaseProvider("v9.0.0")},
			Logger: l, FS: afero.NewMemMapFs(), Config: testutil.StoreFromYAML(t, testConfig),
			Version:      ver.NewInfo("v1.0.0", "", ""),
			ErrorHandler: errorhandling.New(logger.ToSlog(l), nil),
		}

		var out bytes.Buffer

		cmd := NewCmdVersion(props)
		cmd.Flags().String("output", "json", "")
		cmd.SetOut(&out)
		cmd.SetArgs(args)
		require.NoError(t, cmd.Execute())

		return out.String(), l
	}

	out, l := run(t)
	assert.NotContains(t, out, `"latest"`, "no release-source call was made")
	assert.False(t, l.Contains("a new version is available"))
	assert.Contains(t, out, `"managed_by": "mise"`)
	assert.Contains(t, out, `"upgrade": "mise upgrade test-tool"`)

	out, _ = run(t, "--check")
	assert.Contains(t, out, `"latest": "v9.0.0"`, "--check still asks")
	assert.Contains(t, out, `"managed_by": "mise"`)
}

func TestPrintVersionText_Managed(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	printVersionText(&out, &VersionInfo{Version: "v1.0.0", Latest: "v9.0.0", ManagedBy: "mise", Upgrade: "mise upgrade test-tool"})
	assert.Contains(t, out.String(), "Latest:  v9.0.0 (update available)")
	assert.Contains(t, out.String(), "Managed: mise (upgrade with: mise upgrade test-tool)")

	out.Reset()
	printVersionText(&out, &VersionInfo{Version: "v1.0.0", Current: true, ManagedBy: "mise"})
	assert.Contains(t, out.String(), "Managed: mise\n")
}

func TestNewCmdVersion_SaysWhenPluginsAreUnverified(t *testing.T) {
	// Serial (no t.Parallel): uses t.Setenv via newTestProps.
	props := newTestProps(t, failingReleaseProvider())
	props.Version = ver.NewInfo("v1.2.3-dev", "abc123", "2026-06-20")
	props.Tool.Plugins.Unverified = true

	text, err := runVersionCmd(t, props, "text")
	require.NoError(t, err)
	assert.Contains(t, text, "Plugins: verification off")

	js, err := runVersionCmd(t, props, "json")
	require.NoError(t, err)
	assert.Contains(t, js, `"plugins_unverified": true`)
}

func TestPrintVersionText_PluginsUnverified(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	printVersionText(&out, &VersionInfo{Version: "v1.0.0", Current: true})
	assert.NotContains(t, out.String(), "Plugins:")

	printVersionText(&out, &VersionInfo{Version: "v1.0.0", Current: true, PluginsUnverified: true})
	assert.Contains(t, out.String(), "Plugins: verification off")
}

// pluginHostFeatures is a resolved set in which the plugin host is linked.
func pluginHostFeatures(t *testing.T) features.Set {
	t.Helper()

	r := features.NewRegistry()
	features.MustDeclare(r, p.FeatureDescriptor{ID: p.PluginsCmd, Kind: p.KindLink, Default: true, OptIn: true})

	set, err := features.Resolve(r.Snapshot(), nil)
	require.NoError(t, err)

	return set
}

// Spec 0223 D69 and D71: a host says it is a preview, and a host with no
// plugin key says it refuses every plugin. A tool that hosts none says neither.
func TestNewCmdVersion_SaysWhatAPluginHostIs(t *testing.T) {
	// Serial (no t.Parallel): uses t.Setenv via newTestProps.
	for _, tc := range []struct {
		name          string
		host          bool
		keys          [][]byte
		preview, none bool
	}{
		{name: "no host"},
		{name: "host without a key", host: true, preview: true, none: true},
		{name: "host with a key", host: true, keys: [][]byte{[]byte("key")}, preview: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			props := newTestProps(t, failingReleaseProvider())
			props.Version = ver.NewInfo("v1.2.3-dev", "abc123", "2026-06-20")
			props.Tool.Plugins.Keys = tc.keys

			if tc.host {
				props.Features = pluginHostFeatures(t)
			}

			text, err := runVersionCmd(t, props, "text")
			require.NoError(t, err)
			assert.Equal(t, tc.preview, strings.Contains(text, "Plugins: a preview feature"), text)
			assert.Equal(t, tc.none, strings.Contains(text, "Plugins: no plugin key"), text)
		})
	}
}
