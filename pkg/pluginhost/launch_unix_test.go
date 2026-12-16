//go:build unix

package pluginhost

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/plugin"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// The host versions the test plugin treats specially.
const (
	refusedHostVersion  = "0.0.1-refused"
	crashingHostVersion = "0.0.1-crash"
)

// TestMain makes the test binary a plugin when a host launches it: the host
// sets the transport and passes no arguments, which no test run does.
func TestMain(m *testing.M) {
	if os.Getenv(plugin.EnvTransport) != "" {
		plugin.Main(testPlugin())
	}

	os.Exit(m.Run())
}

func testPlugin() *plugin.Plugin {
	return &plugin.Plugin{
		Name:    "noddy",
		Host:    "tool",
		Version: "1.0.0",
		Commands: []*plugin.Command{{
			Name: "echo",
			Run:  func(context.Context, *plugin.Invocation) error { return nil },
		}},
		CheckHost: func(info plugin.HostInfo) error {
			switch info.Version {
			case refusedHostVersion:
				return errors.New("this plugin needs a newer host")
			case crashingHostVersion:
				_, _ = fmt.Fprintln(os.Stderr, "noddy fell over")
				os.Exit(3)
			}

			return nil
		},
	}
}

func testLaunchHost(t *testing.T, version string) (*Host, Prepared) {
	t.Helper()

	self, err := os.Executable()
	require.NoError(t, err)

	binary, err := os.ReadFile(self)
	require.NoError(t, err)

	// A short root keeps the socket path under the 104-byte sun_path limit.
	root, err := os.MkdirTemp("", "plh")
	require.NoError(t, err)

	t.Cleanup(func() { _ = os.RemoveAll(root) })

	h := &Host{
		Tool:    props.Tool{Name: "tool"},
		Logger:  slog.New(slog.DiscardHandler),
		Version: version,
		Getenv:  func(string) string { return "" },
		RunRoot: root,
	}

	return h, Prepared{Plugin: Plugin{Name: "noddy"}, Binary: binary}
}

func TestLaunch_ConnectsOnEachTransport(t *testing.T) {
	t.Parallel()

	for _, pin := range []Transport{TransportUnix, TransportTCP, TransportStdio} {
		t.Run(string(pin), func(t *testing.T) {
			t.Parallel()

			h, p := testLaunchHost(t, "1.2.3")
			p.Selection.Record.Transport = pin

			r, err := h.launch(t.Context(), p)
			require.NoError(t, err)

			assert.Equal(t, pin, r.Transport)

			desc, err := r.Describe(t.Context(), &pluginv1.DescribeRequest{})
			require.NoError(t, err)
			assert.Equal(t, "1.0.0", desc.GetVersion())

			dir := r.dir.path
			require.NoError(t, r.Close(5*time.Second))
			assert.NoDirExists(t, dir, "the run directory goes with the plugin")
		})
	}
}

func TestHost_RunsPluginsUnderTheTempDirByDefault(t *testing.T) {
	t.Parallel()

	assert.Equal(t, os.TempDir(), (&Host{}).runRoot())
}

func TestLaunch_TriesUnixFirstWhenNothingIsPinned(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")

	r, err := h.launch(t.Context(), p)
	require.NoError(t, err)

	t.Cleanup(func() { _ = r.Close(5 * time.Second) })

	assert.Equal(t, TransportUnix, r.Transport, "spec 0223 D7")
}

func TestLaunch_APluginThatRefusesTheHostDoesNotStart(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, refusedHostVersion)
	p.Selection.Record.Transport = TransportUnix

	_, err := h.launch(t.Context(), p)
	require.ErrorIs(t, err, ErrPluginStart)
	assert.Contains(t, err.Error(), "this plugin needs a newer host", "the launch message reached the plugin (D66)")

	entries, err := os.ReadDir(h.RunRoot)
	require.NoError(t, err)
	assert.Empty(t, entries, "a failed launch leaves no run directory")
}

func TestLaunch_ShowsTheStderrOfAPluginThatCrashes(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, crashingHostVersion)

	_, err := h.launch(t.Context(), p)
	require.ErrorIs(t, err, ErrPluginStart)
	assert.Contains(t, err.Error(), "noddy fell over")
	assert.Contains(t, err.Error(), "unix", "every transport tried is reported")
	assert.Contains(t, err.Error(), "stdio")
}

func TestLaunch_APinnedTransportDoesNotFallBack(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, crashingHostVersion)
	p.Selection.Record.Transport = TransportTCP

	_, err := h.launch(t.Context(), p)
	require.ErrorIs(t, err, ErrPluginStart)
	assert.NotContains(t, err.Error(), "unix:")
	assert.NotContains(t, err.Error(), "stdio:")
}

func TestCheckListening_RefusesWhatTheHostDidNotAskFor(t *testing.T) {
	t.Parallel()

	dir := runDir{path: "/run/dir"}
	sock := filepath.Join(dir.path, "plugin.sock")

	tests := []struct {
		name string
		line plugin.Listening
		t    Transport
		want error
	}{
		{"its socket", plugin.Listening{Major: pluginv1.Major, Transport: plugin.TransportUnix, Address: sock}, TransportUnix, nil},
		{"loopback", plugin.Listening{Major: pluginv1.Major, Transport: plugin.TransportTCP, Address: "127.0.0.1:4000"}, TransportTCP, nil},
		{"another major", plugin.Listening{Major: pluginv1.Major + 1, Transport: plugin.TransportUnix, Address: sock}, TransportUnix, ErrProtocolMajor},
		{"another transport", plugin.Listening{Major: pluginv1.Major, Transport: plugin.TransportTCP, Address: "127.0.0.1:4000"}, TransportUnix, errAny},
		{"another socket", plugin.Listening{Major: pluginv1.Major, Transport: plugin.TransportUnix, Address: "/tmp/elsewhere.sock"}, TransportUnix, errAny},
		{"off loopback", plugin.Listening{Major: pluginv1.Major, Transport: plugin.TransportTCP, Address: "10.0.0.1:4000"}, TransportTCP, errAny},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := checkListening(tt.line, tt.t, dir)
			if tt.want == nil {
				require.NoError(t, err)

				return
			}

			require.Error(t, err)

			if !errors.Is(tt.want, errAny) {
				require.ErrorIs(t, err, tt.want)
			}
		})
	}
}

var errAny = errors.New("any error")
