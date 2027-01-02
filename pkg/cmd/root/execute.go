package root

import (
	"context"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"

	"github.com/spf13/cobra"

	"gitlab.com/phpboyscout/go/errorhandling"
	"gitlab.com/phpboyscout/go/errors"

	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// executeOptions carries the injectable seams execute needs so tests can
// drive signal handling without raising real OS signals or terminating the
// test process. The zero value wires real signals and os.Exit.
type executeOptions struct {
	// signals is the signal source. When nil, execute subscribes to
	// subscribedSignals via signal.Notify.
	signals chan os.Signal

	// terminate ends a run that a signal ended: after the drain, and at once on
	// a second signal. It is given the signal and its 128+signum code. Defaults
	// to terminateBySignal, which re-raises the signal so the process dies by it
	// (spec 0207 D1).
	terminate func(os.Signal, int)

	// exitProcess terminates the process with the exit code a reported fatal
	// error asked for. Defaults to os.Exit.
	//
	// This used to belong to the error handler, which called os.Exit itself;
	// errorhandling v0.2.0 reports and returns the code instead, leaving the
	// exit to its caller.
	//
	// It is deliberately NOT the same seam as terminate. The two mark different
	// events — "a signal ended the run" versus "the run finished and failed" —
	// and the process must end differently for each.
	exitProcess func(int)

	// disableSignals suppresses the framework's signal handling entirely, so the
	// tool owns SIGINT/SIGTERM itself. The zero value wires signals on.
	disableSignals bool
}

// ExecuteOption customises how Execute runs the command tree.
type ExecuteOption func(*executeOptions)

// WithoutSignals stops the framework installing its SIGINT/SIGTERM/SIGHUP handler, so
// the tool owns signal disposition itself.
//
// Signal disposition is process-global: whichever layer registers a handler
// becomes an owner of it, and signal.Notify is additive, so two owners means two
// shutdown drivers racing on one Ctrl-C. The framework claims that ownership by
// default because it has framework-wide work to do on interruption — flushing
// buffered telemetry, cleaning up a half-written self-update — and most commands
// have nothing of their own to run.
//
// Reach for this only when the tool genuinely needs to own signals; having done
// so, it is responsible for the whole contract the framework otherwise provides:
// cancelling the command context, flushing telemetry, and choosing an exit code.
//
// Note that a service supervisor such as gitlab.com/phpboyscout/go/controls is
// NOT a reason to opt out. It observes the context the framework cancels, which
// is exactly the intended arrangement.
func WithoutSignals() ExecuteOption {
	return func(o *executeOptions) { o.disableSignals = true }
}

// Execute runs the root command with centralized error handling and a
// signal-aware execution context. SIGINT, SIGTERM and SIGHUP cancel
// cmd.Context() so commands can unwind gracefully; a second signal ends the run
// immediately (kubectl/docker UX). A run a signal ended dies by that signal once
// it has drained, so a shell sees 128+signum and a process manager sees a clean
// stop; a drain that returned its own error exits with that error's code
// instead (spec 0207).
//
// It silences Cobra's default error output and reports any error returned by
// the command tree through ErrorHandler.Fatal. Since errorhandling v0.2.0 the
// handler reports and returns an exit code rather than exiting itself, so THIS
// function owns process termination — which keeps the decision at the outermost
// frame, where a deferred cleanup can still run before it. The buffered
// telemetry flush runs on every path — success, error, and cancellation —
// before any exit fires.
func Execute(rootCmd *setup.Command, props *p.Props, opts ...ExecuteOption) {
	var o executeOptions

	for _, opt := range opts {
		opt(&o)
	}

	execute(rootCmd, props, o)
}

func execute(rootCmd *setup.Command, props *p.Props, opts executeOptions) {
	// Uphold the Props.Collector invariant for the Execute-only entry point:
	// NewCmdRootWithOptions already defaults it, but a caller may build the root
	// command tree by another route and only call Execute. Defaulting here keeps
	// flushTelemetry and every other consumer free of nil-checks.
	if props.Collector == nil {
		props.Collector = p.NoopCollector{}
	}

	rootCmd.SilenceErrors = true
	rootCmd.SilenceUsage = true

	rootCmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return errors.WithHintf(err, "Run '%s --help' for usage.", cmd.CommandPath())
	})

	// Flush exactly once: explicitly before each exit below, and via defer for
	// the paths that return normally.
	//
	// The once-guard is still load-bearing after errorhandling v0.2.0, for a
	// different reason than before. A real os.Exit skips the defer, so the
	// fatal paths must flush themselves; but the injected test exit RETURNS,
	// and then the defer also runs. Without the guard that is a double flush
	// on every fatal path a test drives.
	var flushOnce sync.Once

	flush := func() { flushOnce.Do(func() { flushTelemetry(props) }) }
	defer flush()

	// exit terminates the process with a reported error's code. Injectable so
	// tests can observe the code instead of ending the test binary.
	exit := opts.exitProcess
	if exit == nil {
		exit = os.Exit
	}

	if opts.terminate == nil {
		opts.terminate = terminateBySignal
	}

	// The root checked when it was built; this finds a mistake recorded since.
	refusal := startRefusal(nil)
	if refusal == nil {
		refusal = refuseOldSigningDefaults(currentOldSigningDefaults())
	}

	if refusal != nil {
		code := props.ErrorHandler.Fatal(context.Background(), refusal)

		flush()
		exit(code)

		return
	}

	ctx, receivedSignal := signalAwareContext(props, opts)

	// Seed a cleanup slot the pre-run's config watcher publishes its stop func
	// into. The command tree runs between construction and here, so execute
	// cannot see the per-invocation rootState where the stop is retained; the
	// slot bridges the two. Invoking it explicitly stops the fsnotify/poll
	// goroutines even when the run was driven with a background context that
	// never cancels — with context cancellation (below) as the backstop.
	cleanup := &watchCleanup{}
	ctx = withWatchCleanup(ctx, cleanup)

	err := rootCmd.ExecuteContext(ctx)

	cleanup.run()

	if sig := receivedSignal(); sig != nil && isCancellation(ctx, err) {
		// An interrupt is a deliberate choice, not a failure, so the notice is
		// logged at debug (Quietly). A drain that failed falls through to the
		// ordinary error path below instead (spec 0207 D4).
		code := props.ErrorHandler.Fatal(
			ctx,
			errorhandling.WithExitCode(
				errors.Newf("interrupted by signal: %v", sig),
				signalExitCode(sig),
			),
			errorhandling.Quietly(),
		)

		flush()
		opts.terminate(sig, code)

		return
	}

	if err != nil {
		// An unknown subcommand is cobra's own error and reaches here bare;
		// give it the hint and the usage exit code an unknown flag gets.
		err = hintUnknownCommand(rootCmd, err)

		// No special case for ErrUpdateComplete. It carries an Outcome saying
		// "exit zero, report at warn, and use this message", which Fatal honours
		// — so a completed self-update reports itself and returns 0 through the
		// same path as anything else. See spec 0002 D10.
		code := props.ErrorHandler.Fatal(ctx, err)

		flush()

		if code != 0 {
			exit(code)
		}
	}
}

// signalAwareContext derives the cancellable execution context for the
// command tree. The first signal cancels the context (graceful shutdown);
// a second signal ends the run immediately so a hung cleanup can never trap
// the user. The returned func reports the first signal received, if any —
// call it only after the command tree has returned.
//
// The watcher goroutine is released when the calling function returns (via
// the registered cleanup), so it never outlives the run.
func signalAwareContext(props *p.Props, opts executeOptions) (context.Context, func() os.Signal) {
	ctx, cancel := context.WithCancel(context.Background())

	// Opted out: hand back a plain cancellable context and register nothing.
	// The cleanup still cancels, so the watch teardown below is unaffected.
	if opts.disableSignals {
		return ctx, func() os.Signal {
			cancel()

			return nil
		}
	}

	sigCh := opts.signals
	if sigCh == nil {
		// Buffer two signals: the graceful first and the force-exit second.
		sigCh = make(chan os.Signal, signalBuffer)
		signal.Notify(sigCh, subscribedSignals(signal.Ignored)...)
	}

	done := make(chan struct{})

	var (
		mu       sync.Mutex
		received os.Signal
	)

	go func() {
		select {
		case sig := <-sigCh:
			mu.Lock()
			received = sig
			mu.Unlock()

			props.Logger.Warn("received signal — shutting down gracefully (press again to force quit)", "signal", sig)
			cancel()
		case <-done:
			return
		}

		select {
		case sig := <-sigCh:
			// Second signal: end the run immediately, mirroring kubectl/docker.
			props.ForceQuit.Run()
			opts.terminate(sig, signalExitCode(sig))
		case <-done:
		}
	}()

	return ctx, func() os.Signal {
		// Stop watching, restore default disposition, and release the watcher.
		if opts.signals == nil {
			signal.Stop(sigCh)
		}

		close(done)
		cancel()

		mu.Lock()
		defer mu.Unlock()

		return received
	}
}

// isCancellation reports whether err is how a command says it stopped because
// its context was cancelled: nil, or an error wrapping the cancellation. Any
// other error means the drain itself failed.
func isCancellation(ctx context.Context, err error) bool {
	return err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.Cause(ctx))
}

// signalExitCode maps a termination signal to the conventional 128+signum
// process exit code (130 for SIGINT, 143 for SIGTERM). Non-syscall signals
// fall back to the SIGINT code.
func signalExitCode(sig os.Signal) int {
	if s, ok := sig.(syscall.Signal); ok {
		return signalExitBase + int(s)
	}

	return signalExitBase + int(syscall.SIGINT)
}

const (
	// signalExitBase is the conventional offset added to a signal number to
	// form the process exit code of a signal-terminated run.
	signalExitBase = 128

	// signalBuffer sizes the notification channel for the two signals the
	// lifecycle distinguishes: graceful (first) and force-exit (second).
	signalBuffer = 2
)

// watchCleanup is a one-shot slot execute seeds into the command context so the
// pre-run's config watcher can publish its stop func back up to the shutdown
// path. The command tree runs between the two, and execute never sees the
// per-invocation rootState where the stop is retained, so the watcher registers
// its teardown here and execute invokes it once the run returns.
type watchCleanup struct {
	mu   sync.Mutex
	stop func()
}

// register records the watcher teardown to run at shutdown.
func (w *watchCleanup) register(stop func()) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.stop = stop
}

// run invokes the registered teardown at most once. Safe to call when nothing
// was registered (the watch never started, or an embedder drove the tree
// without seeding a slot).
func (w *watchCleanup) run() {
	w.mu.Lock()
	stop := w.stop
	w.stop = nil
	w.mu.Unlock()

	if stop != nil {
		stop()
	}
}

// watchCleanupKey types the context value carrying the *watchCleanup slot.
type watchCleanupKey struct{}

// withWatchCleanup returns ctx carrying the cleanup slot.
func withWatchCleanup(ctx context.Context, w *watchCleanup) context.Context {
	return context.WithValue(ctx, watchCleanupKey{}, w)
}

// watchCleanupFrom returns the cleanup slot seeded into ctx by execute, or nil
// when the run was not framework-driven (a raw ExecuteContext embedder).
func watchCleanupFrom(ctx context.Context) *watchCleanup {
	w, _ := ctx.Value(watchCleanupKey{}).(*watchCleanup)

	return w
}

// flushTelemetry sends any buffered telemetry events and shuts down the
// backend. Uses a bounded background context so command-context cancellation
// does not interrupt the flush.
func flushTelemetry(props *p.Props) {
	// Gate on the collector's resolved enabled state, not the raw config key:
	// the collector may have been enabled via the TELEMETRY_ENABLED env var or
	// the tool-author ForceEnabled path even when telemetry.enabled is false,
	// and those buffered events must still be flushed.
	if !props.Collector.Enabled() {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), telemetryFlushTimeout)
	defer cancel()

	_ = props.Collector.Close(ctx)
}

// hintUnknownCommand gives cobra's "unknown command" error the usage hint
// and exit code the flag-error path already gives an unknown flag; every
// other error passes through unchanged.
func hintUnknownCommand(rootCmd *setup.Command, err error) error {
	if !strings.HasPrefix(err.Error(), "unknown command ") {
		return err
	}

	return errorhandling.WithExitCode(
		errors.WithHintf(err, "Run '%s --help' for usage.", rootCmd.CommandPath()),
		errorhandling.ExitCodeUsage)
}
