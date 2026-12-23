//go:build unix || windows

package pluginhost

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gitlab.com/phpboyscout/go/errorhandling"
	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

// stderrSettle is how long the host waits for a plugin that ended its run
// without an exit event to exit, so its stderr is complete.
const stderrSettle = time.Second

// ErrPluginEnded is a plugin that stopped without saying how its run ended
// (D37). Its exit code is 70, which a plugin may also report itself; the
// message tells the two apart.
var ErrPluginEnded = errors.NewSentinel("gtb.pluginhost.plugin_ended", "the plugin ended without reporting how its run went")

// Run launches the prepared plugin, runs the command args name, and relays its
// output to stdout and stderr. The error carries the plugin's exit code
// (D37). When ctx is cancelled the plugin is asked to stop, then killed after
// the grace period, and Run returns ctx's error, which the root reports as
// the signal's exit code.
func (h *Host) Run(ctx context.Context, p Prepared, args []string, stdout, stderr io.Writer) error {
	r, err := h.launch(ctx, p, inUserFolder)
	if err != nil {
		return err
	}

	grace := h.settingDuration(settingGracePeriod)

	defer func() {
		if err := r.Close(grace); err != nil {
			h.Logger.Warn("the plugin's run did not end cleanly", slog.String("plugin", p.Plugin.Name), slog.Any("error", err))
		}

		h.Logger.Debug("plugin stderr", slog.String("plugin", p.Plugin.Name), slog.String("stderr", r.stderr.String()))
	}()

	// Deferred after Close, so it is removed before Close reaps the plugin
	// and frees its process group for reuse.
	defer h.ForceQuit.Add(r.forceKill)()

	desc, err := h.describeRunning(ctx, r, p.Plugin.Name)
	if err != nil {
		return err
	}

	if err := h.checkDefinition(p.Plugin.Name, desc, p.Selection.Record.ApprovedSecrets); err != nil {
		return err
	}

	start, err := startFor(desc.GetRoot(), args)
	if err != nil {
		return errorhandling.WithExitCode(err, errorhandling.ExitCodeUsage)
	}

	if start.Config, err = h.payload(ctx, stderr, p.Plugin.Name, desc, p.Selection.Record); err != nil {
		return err
	}

	// The stream outlives ctx, so a cancelled run can still say so and hear
	// the plugin's answer.
	streamCtx, stopStream := context.WithCancel(context.WithoutCancel(ctx))
	defer stopStream()

	stream, err := r.Run(streamCtx)
	if err == nil {
		err = stream.Send(&pluginv1.RunRequest{Kind: &pluginv1.RunRequest_Start{Start: start}})
	}

	if err != nil {
		return h.ended(r, p.Plugin.Name, errors.Wrap(err, "starting the run"))
	}

	relay := &runRelay{
		host: h, r: r, name: p.Plugin.Name,
		secrets: secretGrant{listed: desc.GetSecrets(), approved: p.Selection.Record.ApprovedSecrets},
		stream:  stream, stdout: stdout, stderr: stderr, grace: grace,
	}

	return relay.loop(ctx)
}

// describe launches the plugin and asks what it offers.
func (h *Host) describe(ctx context.Context, p Prepared) (*pluginv1.DescribeResponse, error) {
	r, err := h.launch(ctx, p, inRunDir)
	if err != nil {
		return nil, err
	}

	defer func() { _ = r.Close(h.settingDuration(settingGracePeriod)) }()

	return h.describeRunning(ctx, r, p.Plugin.Name)
}

// describeRunning asks a launched plugin what it offers, within the describe
// timeout (spec 0223 D17).
func (h *Host) describeRunning(ctx context.Context, r *running, name string) (*pluginv1.DescribeResponse, error) {
	describeCtx, stop := context.WithTimeout(ctx, h.settingDuration(settingDescribeTimeout))
	defer stop()

	desc, err := r.Describe(describeCtx, &pluginv1.DescribeRequest{})
	if err == nil {
		return desc, nil
	}

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	return nil, h.ended(r, name, errors.Wrap(err, "describing the plugin"))
}

// runStream is the host's end of a Run call.
type runStream interface {
	Send(*pluginv1.RunRequest) error
	Recv() (*pluginv1.RunResponse, error)
}

// runRelay relays one run. Only loop sends on the stream, which gRPC
// requires of a stream's sends.
type runRelay struct {
	host    *Host
	r       *running
	name    string
	secrets secretGrant
	stream  runStream
	stdout  io.Writer
	stderr  io.Writer
	grace   time.Duration
	done    chan struct{}
}

type received struct {
	msg *pluginv1.RunResponse
	err error
}

func (rr *runRelay) loop(ctx context.Context) error {
	events := rr.receive()
	defer rr.stopReceiving()

	var (
		cancelled   = ctx.Done()
		graceOver   <-chan time.Time
		again       <-chan os.Signal
		stopSignals = func() {}
	)

	defer func() { stopSignals() }()

	for {
		select {
		case ev := <-events:
			if finished, err := rr.onEvent(ctx, ev); finished {
				return err
			}
		case <-cancelled:
			cancelled = nil

			_ = rr.stream.Send(&pluginv1.RunRequest{Kind: &pluginv1.RunRequest_Cancel{Cancel: &pluginv1.Cancel{}}})

			graceOver = time.After(rr.grace)
			again, stopSignals = rr.host.secondSignal()
		case <-graceOver:
			rr.host.Logger.Warn("plugin did not stop within the grace period, killing it",
				slog.String("plugin", rr.name), slog.Duration("grace_period", rr.grace))
			rr.r.kill()
		case <-again:
			rr.r.kill()
		}
	}
}

// receive reads the stream until it ends or the run's exit event, or until
// stopReceiving.
func (rr *runRelay) receive() <-chan received {
	events := make(chan received)
	rr.done = make(chan struct{})

	go func() {
		for {
			msg, err := rr.stream.Recv()

			select {
			case events <- received{msg, err}:
			case <-rr.done:
				return
			}

			if err != nil || msg.GetExit() != nil {
				return
			}
		}
	}()

	return events
}

func (rr *runRelay) stopReceiving() { close(rr.done) }

// onEvent handles one event, and reports whether it ended the run and how. A
// cancelled run ends with ctx's error whatever the plugin says.
func (rr *runRelay) onEvent(ctx context.Context, ev received) (bool, error) {
	switch {
	case ev.err != nil:
		return true, rr.endedOr(ctx, ev.err)
	case ev.msg.GetExit() != nil && ctx.Err() != nil:
		return true, ctx.Err()
	case ev.msg.GetExit() != nil:
		return true, exitError(rr.name, ev.msg.GetExit())
	}

	rr.handle(ctx, ev.msg)

	return false, nil
}

// endedOr reports a stream that ended before the exit event: the run's own
// cancellation if there was one, else the plugin ending unannounced.
func (rr *runRelay) endedOr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}

	return rr.host.ended(rr.r, rr.name, err)
}

func (rr *runRelay) handle(ctx context.Context, msg *pluginv1.RunResponse) {
	switch {
	case msg.GetOutput() != nil:
		out := rr.stdout
		if msg.GetOutput().GetStream() == pluginv1.Output_STREAM_STDERR {
			out = rr.stderr
		}

		_, _ = out.Write(msg.GetOutput().GetData())
	case msg.GetLog() != nil:
		rr.log(ctx, msg.GetLog())
	case msg.GetProgress() != nil:
		p := msg.GetProgress()
		rr.host.Logger.Debug(p.GetMessage(), slog.String("plugin", rr.name),
			slog.Uint64("current", p.GetCurrent()), slog.Uint64("total", p.GetTotal()))
	case msg.GetSecretRequest() != nil:
		resp := rr.host.answerSecret(ctx, rr.name, rr.secrets, msg.GetSecretRequest())
		_ = rr.stream.Send(&pluginv1.RunRequest{Kind: &pluginv1.RunRequest_Secret{Secret: resp}})
	}
}

func (rr *runRelay) log(ctx context.Context, l *pluginv1.Log) {
	attrs := make([]slog.Attr, 0, 1+len(l.GetAttrs()))
	attrs = append(attrs, slog.String("plugin", rr.name))

	for k, v := range l.GetAttrs() {
		attrs = append(attrs, slog.String(k, v))
	}

	rr.host.Logger.LogAttrs(ctx, logLevel(l.GetLevel()), l.GetMessage(), attrs...)
}

func logLevel(l pluginv1.Log_Level) slog.Level {
	switch l {
	case pluginv1.Log_LEVEL_DEBUG:
		return slog.LevelDebug
	case pluginv1.Log_LEVEL_WARN:
		return slog.LevelWarn
	case pluginv1.Log_LEVEL_ERROR:
		return slog.LevelError
	case pluginv1.Log_LEVEL_INFO, pluginv1.Log_LEVEL_UNSPECIFIED:
		return slog.LevelInfo
	}

	return slog.LevelInfo
}

// secondSignal reports the next interrupt or terminate signal, so a second
// Ctrl-C kills the plugin at once (D39) in a tool that handles signals itself.
// Under the root, its force-quit hook kills the plugin first, whichever sees
// the signal first.
func (h *Host) secondSignal() (<-chan os.Signal, func()) {
	if h.signals != nil {
		return h.signals, func() {}
	}

	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)

	return ch, func() { signal.Stop(ch) }
}

// ended is the host's own error for a plugin that stopped without an exit
// event, with what it wrote to stderr, and exit code 70 (D37).
func (h *Host) ended(r *running, name string, cause error) error {
	r.waitBriefly()

	err := r.withStderr(errors.Wrapf(ErrPluginEnded, "%s: %v", name, cause))

	return errorhandling.WithExitCode(err, plugin.ExitSoftware)
}

// exitError is the plugin's own report of how its run ended (D37).
func exitError(name string, exit *pluginv1.Exit) error {
	code := int(exit.GetCode())
	if code == 0 && exit.GetError() == "" {
		return nil
	}

	msg := exit.GetError()
	if msg == "" {
		msg = name + " failed"
	}

	err := errors.New(msg)
	if exit.GetHint() != "" {
		err = errors.WithHint(err, exit.GetHint())
	}

	switch {
	case code == 0:
		code = 1
	case code < 1 || code > maxExitCode:
		// A process exit code is one byte, so 256 would exit 0.
		err = errors.Wrapf(err, "%s reported exit code %d, outside 1 to %d", name, code, maxExitCode)
		code = plugin.ExitSoftware
	}

	return errorhandling.WithExitCode(err, code)
}

// maxExitCode is the largest exit code a process can report.
const maxExitCode = 255
