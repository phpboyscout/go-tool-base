//go:build unix || windows

package pluginhost

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/config"
	"gitlab.com/phpboyscout/go/errorhandling"
	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

type runResult struct {
	err            error
	stdout, stderr string
	log            string
}

func runNoddy(t *testing.T, ctx context.Context, h *Host, p Prepared, args ...string) runResult {
	t.Helper()

	var stdout, stderr, log syncWriter

	h.Logger = slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))

	err := h.Run(ctx, p, args, &stdout, &stderr)

	return runResult{err: err, stdout: stdout.String(), stderr: stderr.String(), log: log.String()}
}

func withSettings(t *testing.T, h *Host, yaml string) {
	t.Helper()

	store, err := config.NewStore(t.Context(), config.WithReaders(config.NamedSource{Name: "settings", Content: []byte(yaml)}))
	require.NoError(t, err)

	h.Config = func() config.Reader { return store.View() }
}

func TestRun_RelaysOutputAndFlags(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")

	res := runNoddy(t, t.Context(), h, p, "echo", "--shout", "-p", "say: ", "hello", "--", "--world")
	require.NoError(t, res.err)

	assert.Equal(t, "SAY: HELLO --WORLD\n", res.stdout)
	assert.Equal(t, "to stderr\n", res.stderr)
}

func TestRun_FollowsSubcommandsAndPersistentFlags(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")

	res := runNoddy(t, t.Context(), h, p, "tools", "d", "-v", "deeper")
	require.NoError(t, res.err)
	assert.Equal(t, "deeper (verbose)\n", res.stdout)
}

func TestRun_AMisusedCommandIsAUsageError(t *testing.T) {
	t.Parallel()

	for name, args := range map[string][]string{
		"unknown flag":    {"echo", "--loud"},
		"missing value":   {"echo", "--prefix"},
		"group only":      {"tools"},
		"no command":      {},
		"unknown command": {"brew"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h, p := testLaunchHost(t, "1.2.3")

			res := runNoddy(t, t.Context(), h, p, args...)
			require.ErrorIs(t, res.err, ErrPluginUsage)
			assert.Equal(t, errorhandling.ExitCodeUsage, errorhandling.ExitCode(res.err))
		})
	}
}

func TestRun_ReportsThePluginsOwnFailure(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")

	res := runNoddy(t, t.Context(), h, p, "fail")
	require.Error(t, res.err)

	assert.Equal(t, 4, errorhandling.ExitCode(res.err), "spec 0223 D37")
	assert.Contains(t, res.err.Error(), "the key is locked")
	assert.Contains(t, errors.FlattenHints(res.err), "unlock it and run again")
	assert.NotErrorIs(t, res.err, ErrPluginEnded)
}

func TestRun_APluginThatEndsUnannouncedExitsSeventy(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")

	res := runNoddy(t, t.Context(), h, p, "vanish")
	require.ErrorIs(t, res.err, ErrPluginEnded)

	assert.Equal(t, 70, errorhandling.ExitCode(res.err), "D37")
	assert.Contains(t, res.err.Error(), "noddy vanished", "stderr is shown on a crash (D38)")
}

func TestRun_RelaysLogsAndProgress(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")

	res := runNoddy(t, t.Context(), h, p, "log")
	require.NoError(t, res.err)

	assert.Contains(t, res.log, `level=WARN msg="careful now" plugin=noddy thing=kettle`)
	assert.Contains(t, res.log, `msg=boiling plugin=noddy current=1 total=2`)
}

func TestRun_AnswersASecretFromConfig(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")
	withSettings(t, h, "plugins:\n  noddy:\n    token:\n      value: s3cret\n")
	p.Selection.Record.ApprovedSecrets = []string{"plugins.noddy.token"}

	res := runNoddy(t, t.Context(), h, p, "secret")
	require.NoError(t, res.err)
	assert.Equal(t, "secret=s3cret\n", res.stdout)
}

func TestRun_ASecretTheTrustRecordDoesNotApproveIsRefused(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")
	withSettings(t, h, "plugins:\n  noddy:\n    token:\n      value: s3cret\n")

	res := runNoddy(t, t.Context(), h, p, "secret")
	require.Error(t, res.err)
	assert.NotContains(t, res.stdout, "s3cret", "spec 0223 D35")
	assert.Contains(t, res.err.Error(), "not approved")
}

func TestRun_ASecretThatIsNotSetFailsTheRunNamingIt(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")
	p.Selection.Record.ApprovedSecrets = []string{"plugins.noddy.token"}

	res := runNoddy(t, t.Context(), h, p, "secret")
	require.Error(t, res.err)
	assert.Contains(t, res.err.Error(), "plugins.noddy.token")
}

func TestRun_ACancelledRunStopsWithinTheGracePeriod(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")

	ctx, cancel := context.WithCancel(t.Context())

	var stdout syncWriter

	h.Logger = slog.New(slog.DiscardHandler)

	done := make(chan error, 1)

	go func() { done <- h.Run(ctx, p, []string{"wait"}, &stdout, &syncWriter{}) }()

	waitFor(t, &stdout, "waiting")
	cancel()

	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled, "the root turns this into 130 or 143")
	case <-time.After(5 * time.Second):
		t.Fatal("the run did not end after its cancel")
	}
}

func TestRun_APluginThatIgnoresCancelIsKilledAfterTheGracePeriod(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")
	withSettings(t, h, "plugin_host:\n  grace_period: 200ms\n")

	took, err := runHang(t, h, p, nil)
	require.ErrorIs(t, err, context.Canceled)
	assert.Less(t, took, 5*time.Second)
}

// The root runs the force-quit hooks before a second signal ends the process,
// and a run's hook kills its plugin, even one that ignores every cancel.
func TestRun_TheForceQuitHookKillsThePlugin(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")
	h.ForceQuit = &props.ForceQuit{}

	var stdout syncWriter

	done := make(chan error, 1)

	go func() { done <- h.Run(t.Context(), p, []string{"hang"}, &stdout, &syncWriter{}) }()

	waitFor(t, &stdout, "waiting")
	h.ForceQuit.Run()

	select {
	case err := <-done:
		require.Error(t, err, "a killed plugin ends without its exit event")
	case <-time.After(5 * time.Second):
		t.Fatal("the force-quit hook did not end the plugin")
	}

	h.ForceQuit.Run()
}

func TestRun_ASecondSignalKillsAtOnce(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")
	withSettings(t, h, "plugin_host:\n  grace_period: 1h\n")

	signals := make(chan os.Signal, 1)
	h.signals = signals

	took, err := runHang(t, h, p, func() { signals <- syscall.SIGINT })
	require.ErrorIs(t, err, context.Canceled)
	assert.Less(t, took, 5*time.Second)
}

func TestRun_AKilledPluginsChildrenEndWithIt(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")
	withSettings(t, h, "plugin_host:\n  grace_period: 200ms\n")

	self, err := os.Executable()
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var stdout syncWriter

	done := make(chan error, 1)

	go func() {
		done <- h.Run(ctx, p, []string{"spawn", self}, &stdout, &syncWriter{})
	}()

	waitForChild(t, &stdout, done)

	address := strings.TrimPrefix(strings.TrimSpace(stdout.String()), "child=")

	conn, err := net.Dial("tcp", address)
	require.NoError(t, err)

	t.Cleanup(func() { _ = conn.Close() })

	cancel()

	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(10 * time.Second):
		t.Fatal("the plugin was not killed")
	}

	require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))

	_, err = conn.Read(make([]byte, 1))
	assert.False(t, isTimeout(err),
		"D41: the kill reaches the plugin's children (its process group, or its job on Windows), so the child's connection closes")
}

func isTimeout(err error) bool {
	var ne net.Error

	return errors.As(err, &ne) && ne.Timeout()
}

func TestRun_AChildHoldingStderrDoesNotHoldTheRun(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")

	var hostLog syncWriter

	h.Logger = slog.New(slog.NewTextHandler(&hostLog, nil))

	var stdout syncWriter

	done := make(chan error, 1)

	self, err := os.Executable()
	require.NoError(t, err)

	go func() { done <- h.Run(t.Context(), p, []string{"detach", self}, &stdout, &syncWriter{}) }()

	waitForChild(t, &stdout, done)

	var pid int

	_, err = fmt.Sscanf(strings.TrimSpace(stdout.String()), "child=%d", &pid)
	require.NoError(t, err)

	t.Cleanup(func() {
		if child, err := os.FindProcess(pid); err == nil {
			_ = child.Kill()
		}
	})

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("the run waited on a child that holds the plugin's stderr")
	}

	left, err := os.ReadDir(h.RunRoot)
	require.NoError(t, err)
	assert.Empty(t, left, "the run directory is removed, though a child ran from the private copy; child alive after the run: %t; host log:\n%s",
		processAlive(pid), hostLog.String())
	assert.NotContains(t, hostLog.String(), "did not end cleanly")
}

// runHang runs a command that ignores cancel, cancels it once it is running,
// then calls after, and reports how long the run took to end.
func runHang(t *testing.T, h *Host, p Prepared, after func()) (time.Duration, error) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())

	var stdout syncWriter

	h.Logger = slog.New(slog.DiscardHandler)

	done := make(chan error, 1)

	go func() { done <- h.Run(ctx, p, []string{"hang"}, &stdout, &syncWriter{}) }()

	waitFor(t, &stdout, "waiting")

	began := time.Now()

	cancel()

	if after != nil {
		after()
	}

	select {
	case err := <-done:
		return time.Since(began), err
	case <-time.After(10 * time.Second):
		t.Fatal("the plugin was not killed")

		return 0, nil
	}
}

func TestSettingDuration_DefaultsWhenUnsetOrNotPositive(t *testing.T) {
	t.Parallel()

	assert.Equal(t, 10*time.Second, (&Host{}).settingDuration(settingGracePeriod), "spec 0223 D39")

	h := &Host{}
	withSettings(t, h, "plugin_host:\n  grace_period: -1s\n  describe_timeout: 3s\n")

	assert.Equal(t, 10*time.Second, h.settingDuration(settingGracePeriod))
	assert.Equal(t, 3*time.Second, h.settingDuration(settingDescribeTimeout))
}

// syncWriter is a buffer the relay writes while a test reads it.
type syncWriter struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (w *syncWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.buf.Write(p)
}

func (w *syncWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.buf.String()
}

// waitFor waits until w holds want, so a test cancels a run only once the
// plugin is running it.
func waitFor(t *testing.T, w *syncWriter, want string) {
	t.Helper()

	require.Eventually(t, func() bool { return strings.Contains(w.String(), want) }, 10*time.Second, 10*time.Millisecond)
}

// waitForChild waits for the plugin to name the child it started, and fails at
// once with the run's own error when the run ends first. done keeps its value.
func waitForChild(t *testing.T, stdout *syncWriter, done chan error) {
	t.Helper()

	named := func() bool { return strings.Contains(stdout.String(), "\n") }
	deadline := time.After(10 * time.Second)

	for !named() {
		select {
		case err := <-done:
			if !named() {
				t.Fatalf("the run ended before the plugin started its child: %v", err)
			}

			done <- err
		case <-deadline:
			t.Fatal("the plugin did not name its child")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestLogLevel_MapsThePluginsLevels(t *testing.T) {
	t.Parallel()

	assert.Equal(t, slog.LevelDebug, logLevel(pluginv1.Log_LEVEL_DEBUG))
	assert.Equal(t, slog.LevelInfo, logLevel(pluginv1.Log_LEVEL_INFO))
	assert.Equal(t, slog.LevelInfo, logLevel(pluginv1.Log_LEVEL_UNSPECIFIED))
	assert.Equal(t, slog.LevelWarn, logLevel(pluginv1.Log_LEVEL_WARN))
	assert.Equal(t, slog.LevelError, logLevel(pluginv1.Log_LEVEL_ERROR))
}

func TestExitError_TakesThePluginsCode(t *testing.T) {
	t.Parallel()

	require.NoError(t, exitError("noddy", &pluginv1.Exit{}))

	silent := exitError("noddy", &pluginv1.Exit{Code: 3})
	assert.Equal(t, 3, errorhandling.ExitCode(silent))
	assert.Equal(t, "noddy failed", silent.Error())

	uncoded := exitError("noddy", &pluginv1.Exit{Error: "it broke"})
	assert.Equal(t, 1, errorhandling.ExitCode(uncoded), "an error is never a success")
}

// A process exit code is one byte, so a code outside 1 to 255 would wrap: 256
// would exit 0. The host exits 70 instead, as for a plugin that broke the
// protocol (D37, #296).
func TestExitError_RefusesACodeOutsideOneTo255(t *testing.T) {
	t.Parallel()

	for _, code := range []int32{256, 512, -1, 1000} {
		err := exitError("noddy", &pluginv1.Exit{Code: code, Error: "it broke"})
		assert.Equal(t, plugin.ExitSoftware, errorhandling.ExitCode(err), code)
		assert.Contains(t, err.Error(), fmt.Sprintf("exit code %d", code))
		assert.Contains(t, err.Error(), "it broke")
	}

	assert.Equal(t, 255, errorhandling.ExitCode(exitError("noddy", &pluginv1.Exit{Code: 255})))
}

func TestRun_CancelledBeforeItStartsReportsTheCancel(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	res := runNoddy(t, ctx, h, p, "echo")
	require.ErrorIs(t, res.err, context.Canceled, "the root turns this into the signal's exit code")
}
