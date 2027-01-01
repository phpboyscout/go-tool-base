//go:build unix || windows

package pluginhost

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	hinterrors "gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
	minisign "gitlab.com/phpboyscout/go/signing-minisign"
	"gitlab.com/phpboyscout/go/signing-trust/revocation"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// envChild makes the test binary a child the plugin started, which holds a
// connection open until it is ended.
const envChild = "NODDY_CHILD"

// childLinger makes the child sleep holding the plugin's stderr.
const childLinger = "linger"

// The host versions the test plugin treats specially.
const (
	refusedHostVersion  = "0.0.1-refused"
	crashingHostVersion = "0.0.1-crash"
	revokedHostVersion  = "0.0.1-revoked"
)

// futurePlugin is the PATH that makes the test plugin refuse the host's
// protocol, as one of a later major does. An emulated runner can replace the
// plugin's argv[0], but not its environment, and every platform inherits PATH.
const futurePlugin = "future"

// TestMain makes the test binary a plugin when a host launches it: the host
// sets the transport and passes no arguments, which no test run does.
func TestMain(m *testing.M) {
	switch os.Getenv(envChild) {
	case "":
	case childLinger:
		time.Sleep(time.Hour)
		os.Exit(0)
	default:
		holdOpen()
	}

	if os.Getenv(plugin.EnvTransport) != "" {
		if os.Getenv("PATH") == futurePlugin {
			_, _ = fmt.Fprintln(os.Stderr, "speaks 2, accepted "+os.Getenv(plugin.EnvProtocols))

			// The host sees the output close before the exit code is known.
			_ = os.Stdout.Close()

			time.Sleep(100 * time.Millisecond)
			os.Exit(plugin.ExitProtocol)
		}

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
			// whoami says in its description who described it, for D55's test.
			{Name: "whoami", Short: fmt.Sprintf("uid=%d gid=%d", os.Getuid(), os.Getgid()), Run: func(context.Context, *plugin.Invocation) error { return nil }},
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
				Args:  plugin.Args{Unbounded: true},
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
				Name:   "spawn",
				Args:   plugin.Args{Min: 1, Max: 1},
				Hidden: true,
				Run:    noddySpawn,
			},
			{
				Name:   "detach",
				Args:   plugin.Args{Min: 1, Max: 1},
				Hidden: true,
				Run:    noddyDetach,
			},
			{
				Name:     "size",
				Flags:    []plugin.Flag{{Name: "human", Shorthand: "h", Type: plugin.Bool, Persistent: true}},
				Run:      noddySize,
				Commands: []*plugin.Command{{Name: "all", Flags: []plugin.Flag{{Name: "help", Type: plugin.Bool}}, Run: noddySize}},
			},
			{
				Name:  "tools",
				Flags: []plugin.Flag{{Name: "verbose", Shorthand: "v", Type: plugin.Bool, Persistent: true}},
				Commands: []*plugin.Command{{
					Name:    "deep",
					Aliases: []string{"d"},
					Args:    plugin.Args{Max: 1},
					Run:     noddyEcho,
				}},
			},
		},
		CheckHost: func(info plugin.HostInfo) error {
			switch info.Version {
			case refusedHostVersion:
				return errors.New("this plugin needs a newer host")
			case revokedHostVersion:
				return fmt.Errorf("revoked by %d list(s)\nhint: update mytool", len(info.RevocationLists))
			case crashingHostVersion:
				_, _ = fmt.Fprintln(os.Stderr, "noddy fell over")
				os.Exit(5)
			}

			return nil
		},
	}
}

// holdOpen is the child's whole life: it prints the address it listens on,
// then holds the one connection it accepts until the child ends.
func holdOpen() {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(1)
	}

	_, _ = fmt.Println(l.Addr().String())

	conn, err := l.Accept()
	if err != nil {
		os.Exit(1)
	}

	time.Sleep(time.Hour)

	_ = conn.Close()

	os.Exit(0)
}

// noddySpawn starts a child that holds a connection open, relays the
// child's address, then ignores cancel, so only the host's kill ends the
// plugin and its child.
func noddySpawn(ctx context.Context, inv *plugin.Invocation) error {
	self, err := childBinary(inv)
	if err != nil {
		return err
	}

	child := exec.CommandContext(context.WithoutCancel(ctx), self)
	child.Env = append(os.Environ(), envChild+"=1")

	out, err := child.StdoutPipe()
	if err != nil {
		return err
	}

	if err := child.Start(); err != nil {
		return err
	}

	address, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		return err
	}

	_, _ = fmt.Fprintf(inv.Stdout(), "child=%s", address)

	time.Sleep(time.Hour)

	return nil
}

// noddyDetach leaves a child holding the plugin's stderr, outside the
// plugin's process group where the platform has one, names it, and returns.
func noddyDetach(ctx context.Context, inv *plugin.Invocation) error {
	self, err := childBinary(inv)
	if err != nil {
		return err
	}

	child := exec.CommandContext(context.WithoutCancel(ctx), self)
	child.Env = append(os.Environ(), envChild+"="+childLinger)
	child.Stderr = os.Stderr
	child.SysProcAttr = detachedProcAttr()

	if err := child.Start(); err != nil {
		return err
	}

	_, err = fmt.Fprintf(inv.Stdout(), "child=%d\n", child.Process.Pid)

	return err
}

// childBinary is a path that starts this binary again. On Linux that is the
// test binary the test named: the plugin may run from a memory copy, which an
// emulated runner can't start a child from. Elsewhere the child runs from the
// plugin's private copy, which Windows won't delete while it is in use.
func childBinary(inv *plugin.Invocation) (string, error) {
	if runtime.GOOS == "linux" {
		return inv.Args[0], nil
	}

	return os.Executable()
}

// noddySize prints whether it was given --human.
func noddySize(_ context.Context, inv *plugin.Invocation) error {
	human, err := inv.Bool("human")
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(inv.Stdout(), "human=%t\n", human)

	return err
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

// testBinary is read once: the race detector makes each copy cost several
// times its size, and the launch tests run in parallel.
var testBinary = sync.OnceValues(func() ([]byte, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}

	return os.ReadFile(self)
})

func testLaunchHost(t *testing.T, version string) (*Host, Prepared) {
	t.Helper()

	binary, err := testBinary()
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

			r, err := h.launch(t.Context(), p, inRunDir)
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

func TestLaunch_StartsInTheFolderItIsTold(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")
	p.Selection.Record.Transport = TransportStdio

	for folder, dir := range map[startFolder]func(*running) string{
		inRunDir:     func(r *running) string { return r.dir.path },
		inUserFolder: func(*running) string { return "" },
	} {
		r, err := h.launch(t.Context(), p, folder)
		require.NoError(t, err)
		assert.Equal(t, dir(r), r.cmd.Dir)
		assert.True(t, filepath.IsAbs(r.dir.path))

		for _, set := range userFolderEnv() {
			if folder == inUserFolder {
				assert.Contains(t, r.cmd.Env, set)
			} else {
				assert.NotContains(t, r.cmd.Env, set)
			}
		}

		require.NoError(t, r.Close(5*time.Second))
	}

	assert.NotEmpty(t, userFolderEnv(), "this folder can be read, so there is something to pass")
}

// A plugin in the user's folder would resolve a relative HOME or TMPDIR from
// there, and could move away from it.
func TestNewRunDir_IsAbsoluteUnderARelativeRoot(t *testing.T) {
	t.Chdir(t.TempDir())

	dir, err := newRunDir(".", "widget", os.Getuid(), nil)
	require.NoError(t, err)
	assert.True(t, filepath.IsAbs(dir.path), dir.path)
}

func TestHost_RunsPluginsUnderTheTempDirByDefault(t *testing.T) {
	t.Parallel()

	assert.Equal(t, os.TempDir(), (&Host{}).runRoot())
}

func TestLaunch_TriesUnixFirstWhenNothingIsPinned(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")

	r, err := h.launch(t.Context(), p, inRunDir)
	require.NoError(t, err)

	t.Cleanup(func() { _ = r.Close(5 * time.Second) })

	assert.Equal(t, TransportUnix, r.Transport, "spec 0223 D7")
}

func TestLaunch_APluginThatRefusesTheHostDoesNotStart(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, refusedHostVersion)

	_, err := h.launch(t.Context(), p, inRunDir)
	require.ErrorIs(t, err, ErrHostRefused)
	assert.Contains(t, err.Error(), "this plugin needs a newer host: the plugin refused to start", "the launch message reached the plugin (D66)")
	assert.NotContains(t, err.Error(), "rpc error")

	entries, err := os.ReadDir(h.RunRoot)
	require.NoError(t, err)
	assert.Empty(t, entries, "a failed launch leaves no run directory")
}

func TestLaunch_PassesOnTheSignedListsAndShowsThePluginsHint(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, revokedHostVersion)
	h.Tool.Name, h.UserDir = "mytool", t.TempDir()

	public, private, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	key, err := minisign.NewPublicKey(public)
	require.NoError(t, err)

	h.Tool.Plugins.RevocationAuthority = key.Encode()
	list, signature, err := revocation.Sign(private, revocation.List{
		Schema: revocation.Schema, Tool: "mytool", Epoch: 1, IssuedAt: time.Now(),
		HostVersions: []revocation.HostVersion{{Version: revokedHostVersion, Since: time.Now()}},
	}, nil)
	require.NoError(t, err)

	_, err = h.revocations().Learn(t.Context(), RevocationList{From: "a test", List: list, Signature: signature})
	require.NoError(t, err)

	_, err = h.launch(t.Context(), p, inRunDir)
	require.ErrorIs(t, err, ErrHostRefused)
	assert.Contains(t, err.Error(), "revoked by 1 list(s)")
	assert.Equal(t, "update mytool", hinterrors.FlattenHints(err))
}

func TestLaunch_ShowsTheStderrOfAPluginThatCrashes(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, crashingHostVersion)

	_, err := h.launch(t.Context(), p, inRunDir)
	require.ErrorIs(t, err, ErrPluginStart)
	assert.Contains(t, err.Error(), "noddy fell over")
	assert.Contains(t, err.Error(), "unix", "every transport tried is reported")
	assert.Contains(t, err.Error(), "stdio")
}

func TestLaunch_AnotherProtocolMajorEndsTheLaunch(t *testing.T) {
	t.Parallel()

	for _, pin := range []Transport{TransportAuto, TransportStdio} {
		t.Run(string(pin), func(t *testing.T) {
			t.Parallel()

			var log syncWriter

			h, p := testLaunchHost(t, "1.2.3")
			h.Logger = slog.New(slog.NewTextHandler(&log, nil))
			h.Getenv = func(key string) string {
				if key == "PATH" {
					return futurePlugin
				}

				return ""
			}
			p.Selection.Record.Transport = pin

			_, err := h.launch(t.Context(), p, inRunDir)
			require.ErrorIs(t, err, ErrProtocolMajor, "spec 0223 D79")
			require.NotErrorIs(t, err, ErrPluginStart)
			assert.Equal(t, 1, strings.Count(err.Error(), "speaks 2, accepted 1"), "the plugin's own reason")
			assert.Contains(t, hinterrors.FlattenHints(err), "the plugin or tool")
			assert.NotContains(t, log.String(), "trying the next", "another transport reaches the same plugin")

			entries, err := os.ReadDir(h.RunRoot)
			require.NoError(t, err)
			assert.Empty(t, entries)
		})
	}
}

func TestFailed_AMajorTheHostNoticedOnTheConnection(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")

	dir, err := newRunDir(h.runRoot(), h.Tool.Name, h.euid(), nil)
	require.NoError(t, err)

	r, _, err := h.spawn(t.Context(), p, dir, TransportStdio, inRunDir)
	require.NoError(t, err)

	err = h.failed(t.Context(), r, fmt.Errorf("%w: the plugin does not serve major 1", plugin.ErrProtocol))
	require.ErrorIs(t, err, ErrProtocolMajor)
	assert.Contains(t, err.Error(), "does not serve major 1")
}

func TestCheckListening_SaysWhichSideOfAnotherMajorToUpdate(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		major uint32
		hint  string
	}{
		"a newer plugin": {pluginv1.Major + 1, "Update this tool."},
		"an older one":   {pluginv1.Major - 1, "Update the plugin."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := checkListening(plugin.Listening{Major: tt.major, Transport: plugin.TransportTCP, Address: "127.0.0.1:4000"}, TransportTCP, runDir{})
			require.ErrorIs(t, err, ErrProtocolMajor)
			assert.Equal(t, tt.hint, hinterrors.FlattenHints(err))
		})
	}
}

func TestLaunch_APinnedTransportDoesNotFallBack(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, crashingHostVersion)
	p.Selection.Record.Transport = TransportTCP

	_, err := h.launch(t.Context(), p, inRunDir)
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

func TestReadListening_RefusesALineWithNoEnd(t *testing.T) {
	t.Parallel()

	r := &running{stderr: &cappedBuffer{limit: stderrLimit}, exited: make(chan struct{})}

	_, err := r.readListening(t.Context(), strings.NewReader(strings.Repeat("x", 10*listeningLineLimit)))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "without a newline")
}

func TestReadListening_DrainsStdoutAfterTheLine(t *testing.T) {
	t.Parallel()

	r := &running{stderr: &cappedBuffer{limit: stderrLimit}, exited: make(chan struct{})}
	stdout, plugged := io.Pipe()

	t.Cleanup(func() { _ = plugged.Close() })

	go func() { _, _ = fmt.Fprintf(plugged, "%d|tcp|127.0.0.1:1\n", pluginv1.Major) }()

	line, err := r.readListening(t.Context(), stdout)
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:1", line.Address)

	wrote := make(chan error, 1)

	go func() {
		_, err := plugged.Write(make([]byte, 200<<10))
		wrote <- err
	}()

	select {
	case err := <-wrote:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("nothing read what the plugin wrote after its listening line")
	}
}
