//go:build unix

package pluginhost

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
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
		Secrets: []string{"plugins.noddy.token"},
		// FlagValue stands in for a plugin's own config message: a string
		// field and a repeated one.
		Config:     &pluginv1.FlagValue{},
		ConfigKeys: []plugin.ConfigKey{{Key: "greeting", Field: "name"}},
		Commands: []*plugin.Command{
			{
				Name: "config",
				Run: func(_ context.Context, inv *plugin.Invocation) error {
					cfg := &pluginv1.FlagValue{}
					if err := inv.Config(cfg); err != nil {
						return err
					}

					_, err := fmt.Fprintf(inv.Stdout(), "name=%s values=%s\n", cfg.GetName(), strings.Join(cfg.GetValues(), ","))

					return err
				},
			},
			{
				Name:  "echo",
				Flags: []plugin.Flag{{Name: "shout", Type: plugin.Bool}, {Name: "prefix", Shorthand: "p", Type: plugin.String}},
				Run:   noddyEcho,
			},
			{
				Name: "secret",
				Run: func(ctx context.Context, inv *plugin.Invocation) error {
					v, err := inv.Secret(ctx, "plugins.noddy.token")
					if err != nil {
						return err
					}

					_, err = fmt.Fprintf(inv.Stdout(), "secret=%s\n", v)

					return err
				},
			},
			{
				Name: "fail",
				Run: func(context.Context, *plugin.Invocation) error {
					return plugin.Exit(4, errors.New("the key is locked"), "unlock it and run again")
				},
			},
			{
				Name: "vanish",
				Run: func(context.Context, *plugin.Invocation) error {
					_, _ = fmt.Fprintln(os.Stderr, "noddy vanished")
					os.Exit(5)

					return nil
				},
			},
			{
				Name: "log",
				Run: func(_ context.Context, inv *plugin.Invocation) error {
					inv.Logger().Warn("careful now", "thing", "kettle")

					return inv.Progress("boiling", 1, 2)
				},
			},
			{
				Name: "wait",
				Run: func(ctx context.Context, inv *plugin.Invocation) error {
					_, _ = fmt.Fprintln(inv.Stdout(), "waiting")
					<-ctx.Done()

					return ctx.Err()
				},
			},
			{
				Name: "hang",
				Run: func(_ context.Context, inv *plugin.Invocation) error {
					_, _ = fmt.Fprintln(inv.Stdout(), "waiting")

					time.Sleep(time.Hour)

					return nil
				},
			},
			{
				Name:  "tools",
				Flags: []plugin.Flag{{Name: "verbose", Shorthand: "v", Type: plugin.Bool, Persistent: true}},
				Commands: []*plugin.Command{{
					Name:    "deep",
					Aliases: []string{"d"},
					Run:     noddyEcho,
				}},
			},
		},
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

// noddyEcho prints its arguments and the flags it was given.
func noddyEcho(_ context.Context, inv *plugin.Invocation) error {
	out := strings.Join(inv.Args, " ")

	if prefix, _ := inv.String("prefix"); prefix != "" {
		out = prefix + out
	}

	if shout, _ := inv.Bool("shout"); shout {
		out = strings.ToUpper(out)
	}

	if verbose, err := inv.Bool("verbose"); err == nil && verbose {
		out += " (verbose)"
	}

	_, _ = fmt.Fprintln(inv.Stderr(), "to stderr")
	_, err := fmt.Fprintln(inv.Stdout(), out)

	return err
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
