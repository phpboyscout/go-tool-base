//go:build unix || windows

package pluginhost

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin"
	"gitlab.com/phpboyscout/go/plugin/channel"
	"gitlab.com/phpboyscout/go/plugin/host"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

// startTimeout bounds a plugin's start, from exec to an accepted launch
// message, so a plugin that never listens or never answers cannot hang the
// host (spec 0223 D11). D24's slowest first launch took 1.03 s.
const startTimeout = 10 * time.Second

// stderrLimit caps the plugin stderr the host keeps, shown only at debug level
// or on a crash (D38).
const stderrLimit = 64 << 10

var (
	// ErrPluginStart is a plugin that did not start and connect.
	ErrPluginStart = errors.NewSentinel("gtb.pluginhost.plugin_start", "the plugin did not start")
	// ErrHostRefused is a plugin that will not run on this version of the
	// tool, or with its settings, by the plugin's own check.
	ErrHostRefused = errors.NewSentinel("gtb.pluginhost.host_refused", "the plugin refused to start")
	// ErrProtocolMajor is a plugin speaking another major of the protocol
	// (spec 0223 D20).
	ErrProtocolMajor = errors.NewSentinel("gtb.pluginhost.protocol_major",
		"the plugin speaks another version of the plugin protocol")
)

// running is a launched plugin: its process, and the connection the launch
// message has already gone down.
type running struct {
	*host.Conn

	Transport Transport

	cmd     *exec.Cmd
	group   processGroup
	stdin   io.WriteCloser
	stderr  *cappedBuffer
	dir     runDir
	release func() error

	exited  chan struct{}
	waitErr error

	closeOnce sync.Once
}

// startFolder is the folder a plugin process starts in (spec 0223 D77).
type startFolder int

const (
	// inRunDir is the run's private directory, for a plugin that is only
	// described.
	inRunDir startFolder = iota
	// inUserFolder is the folder the user ran the tool from.
	inUserFolder
)

// launch starts the prepared plugin over the transport its record pins, or
// the first of D7's order that works, and connects to it (D13).
func (h *Host) launch(ctx context.Context, p Prepared, folder startFolder) (*running, error) {
	hideHostEnviron()

	dir, err := newRunDir(h.runRoot(), h.Tool.Name, h.euid(), p.RunAs)
	if err != nil {
		return nil, err
	}

	pin := p.Selection.Record.Transport
	order := transportOrder(pin)

	var tried []error

	for _, t := range order {
		r, err := h.startOn(ctx, p, dir, t, folder)
		if err == nil {
			h.Logger.Debug("plugin connected", slog.String("plugin", p.Plugin.Name), slog.String("transport", string(t)))

			return r, nil
		}

		if saidNo(err) {
			_ = dir.Close()

			return nil, errors.Wrapf(err, "%s", p.Plugin.Name)
		}

		tried = append(tried, errors.Wrapf(err, "%s", t))

		if len(order) > 1 && ctx.Err() == nil {
			h.Logger.Info("plugin transport unavailable, trying the next",
				slog.String("plugin", p.Plugin.Name), slog.String("transport", string(t)), slog.String("error", err.Error()))
		}
	}

	_ = dir.Close()

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	err = errors.Wrapf(ErrPluginStart, "%s: %s", p.Plugin.Name, joinErrors(tried))
	if pin != "" && pin != TransportAuto {
		return nil, errors.WithHint(err, "The trust record pins the "+string(pin)+" transport, and a pinned transport does not fall back.")
	}

	return nil, err
}

// saidNo reports an answer from the plugin itself, which it would repeat on
// every other transport.
func saidNo(err error) bool {
	return errors.Is(err, ErrProtocolMajor) || errors.Is(err, ErrHostRefused)
}

// transportOrder is the pinned transport alone, or D7's order.
func transportOrder(pin Transport) []Transport {
	if pin == "" || pin == TransportAuto {
		return []Transport{TransportUnix, TransportTCP, TransportStdio}
	}

	return []Transport{pin}
}

func (h *Host) runRoot() string {
	if h.RunRoot != "" {
		return h.RunRoot
	}

	return os.TempDir()
}

// startOn starts the plugin on one transport and connects to it.
func (h *Host) startOn(ctx context.Context, p Prepared, dir runDir, t Transport, folder startFolder) (*running, error) {
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()

	token, err := channel.NewToken()
	if err != nil {
		return nil, errors.Wrap(err, "making the run's token")
	}

	r, stdout, err := h.spawn(ctx, p, dir, t, folder)
	if err != nil {
		return nil, err
	}

	raw, err := r.dial(ctx, t, dir, token, stdout)
	if err != nil {
		return nil, h.failed(ctx, r, err)
	}

	conn, err := host.Connect(ctx, raw, token, h.withRevocationLists(ctx, h.launchRequest()))
	if err != nil {
		_ = raw.Close()

		return nil, h.failed(ctx, r, err)
	}

	r.Conn = conn
	r.Transport = t

	return r, nil
}

// failed ends a plugin that did not connect, and is why it did not: a wrong
// protocol major, whether the host or the plugin noticed it, or err.
func (h *Host) failed(ctx context.Context, r *running, err error) error {
	if ctx.Err() == nil && !errors.Is(err, ErrProtocolMajor) {
		r.waitBriefly()
	}

	r.kill()

	refused := r.cmd.ProcessState.ExitCode() == plugin.ExitProtocol
	if refused || errors.Is(err, plugin.ErrProtocol) {
		err = errors.WithHintf(errors.Wrapf(ErrProtocolMajor, "%v", err),
			"Update whichever is older, the plugin or %s.", h.Tool.Name)
	}

	if why, ok := launchRefusal(err); ok {
		err = why
	}

	return r.withStderr(err)
}

// launchRefusal is what the plugin said when it refused the launch message,
// which gRPC wraps in a status. A plugin puts its hint on a line of its own.
func launchRefusal(err error) (error, bool) {
	var refused interface{ GRPCStatus() *status.Status }
	if !errors.As(err, &refused) || refused.GRPCStatus().Code() != codes.FailedPrecondition {
		return nil, false
	}

	reason, hint, _ := strings.Cut(refused.GRPCStatus().Message(), "\nhint: ")
	err = errors.Wrap(ErrHostRefused, reason)

	if hint != "" {
		err = errors.WithHint(err, hint)
	}

	return err, true
}

// waitBriefly gives a plugin that is ending time to exit by itself, so its
// exit code and last words are its own.
func (r *running) waitBriefly() {
	select {
	case <-r.exited:
	case <-time.After(stderrSettle):
	}
}

// spawn execs the plugin's private copy with the environment the host built
// (D64), in its own process group (D39), or on Windows its own job (D41).
func (h *Host) spawn(ctx context.Context, p Prepared, dir runDir, t Transport, folder startFolder) (*running, io.ReadCloser, error) {
	address := ""

	switch t {
	case TransportUnix:
		address = dir.join("plugin.sock")
	case TransportTCP:
		address = "127.0.0.1:0"
	case TransportStdio, TransportAuto:
	}

	r := &running{dir: dir, stderr: &cappedBuffer{limit: stderrLimit}, exited: make(chan struct{})}

	var stdout io.ReadCloser

	// A Cmd whose Start failed cannot be started again, so each attempt the
	// private copy makes gets its own.
	release, err := startPrivateCopy(p.Binary, dir, "plugin-"+string(t), func(path string) error {
		// path names the private copy of verified bytes, never anything a
		// user typed. It always holds a slash, so no PATH lookup runs. A
		// cancel asks the plugin to stop and only the grace period kills it
		// (D39), so the command is not bound to ctx's cancellation.
		cmd := exec.CommandContext(context.WithoutCancel(ctx), path)
		cmd.Args = []string{p.Plugin.Name}
		cmd.Env = pluginEnv(h.getenv, dir.path, string(t), address)

		// The child inherits the user's folder: starting it there by name
		// fails when a parent of the folder cannot be read.
		if folder == inUserFolder {
			cmd.Env = append(cmd.Env, userFolderEnv()...)
		} else {
			cmd.Dir = dir.path
		}

		cmd.Stderr = r.stderr
		// A child the plugin detached may hold stderr long after the plugin
		// exits; wait for its last words only briefly.
		cmd.WaitDelay = stderrSettle
		cmd.SysProcAttr = pluginProcAttr(p.RunAs)

		stdin, err := cmd.StdinPipe()
		if err != nil {
			return errors.Wrap(err, "connecting the plugin's stdin")
		}

		out, err := cmd.StdoutPipe()
		if err != nil {
			return errors.Wrap(err, "connecting the plugin's stdout")
		}

		if err := cmd.Start(); err != nil {
			return err
		}

		group, err := startGroup(cmd)
		if err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()

			return err
		}

		r.cmd, r.group, r.stdin, stdout = cmd, group, stdin, out

		return nil
	})
	if err != nil {
		return nil, nil, errors.Wrap(err, "starting the plugin")
	}

	r.release = sync.OnceValue(func() error {
		err := r.group.close()

		release()

		return err
	})
	cmd := r.cmd

	go func() {
		r.waitErr = cmd.Wait()
		close(r.exited)
	}()

	return r, stdout, nil
}

// dial writes the token and reaches the plugin: through the address its
// listening line names, or over its stdin and stdout for stdio.
func (r *running) dial(ctx context.Context, t Transport, dir runDir, token []byte, stdout io.ReadCloser) (net.Conn, error) {
	if err := plugin.WriteToken(r.stdin, token); err != nil {
		return nil, errors.Wrap(err, "writing the token")
	}

	if t == TransportStdio {
		return pipeConn{r: stdout, w: r.stdin}, nil
	}

	line, err := r.readListening(ctx, stdout)
	if err != nil {
		return nil, err
	}

	if err := checkListening(line, t, dir); err != nil {
		return nil, err
	}

	var d net.Dialer

	conn, err := d.DialContext(ctx, string(line.Transport), line.Address)
	if err != nil {
		return nil, errors.Wrap(err, "dialling the plugin")
	}

	return conn, nil
}

// listeningLineLimit bounds the listening line, which a plugin that writes
// without a newline would otherwise grow for the whole start timeout.
const listeningLineLimit = 4096

// readListening waits for the plugin's listening line, or for ctx, or for the
// plugin to exit first. Whatever the plugin writes to stdout after it goes
// with its stderr, so stray output cannot fill the pipe and stop the plugin.
func (r *running) readListening(ctx context.Context, stdout io.Reader) (plugin.Listening, error) {
	type result struct {
		line plugin.Listening
		err  error
	}

	got := make(chan result, 1)

	go func() {
		out := bufio.NewReaderSize(stdout, listeningLineLimit)

		raw, err := out.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			got <- result{err: errors.Newf("the plugin wrote more than %d bytes without a newline", listeningLineLimit)}

			return
		}

		if err != nil {
			got <- result{err: err}

			return
		}

		line, err := plugin.ReadListening(bufio.NewReader(bytes.NewReader(raw)))
		got <- result{line, err}

		_, _ = io.Copy(r.stderr, out)
	}()

	select {
	case res := <-got:
		if res.err != nil {
			return plugin.Listening{}, errors.Wrap(res.err, "reading where the plugin listens")
		}

		return res.line, nil
	case <-r.exited:
		return plugin.Listening{}, errors.New("the plugin exited before it listened")
	case <-ctx.Done():
		return plugin.Listening{}, errors.Wrap(ctx.Err(), "waiting for the plugin to listen")
	}
}

func anotherMajor(major uint32) error {
	older := "the plugin"
	if major > pluginv1.Major {
		older = "this tool"
	}

	return errors.WithHintf(errors.Wrapf(ErrProtocolMajor, "the plugin speaks %d, the host %d", major, pluginv1.Major),
		"Update %s.", older)
}

// checkListening refuses a listening line the host did not ask for: another
// protocol major (D20), another transport, a socket outside the run
// directory, or a port off loopback (D11).
func checkListening(line plugin.Listening, t Transport, dir runDir) error {
	if line.Major != pluginv1.Major {
		return anotherMajor(line.Major)
	}

	if Transport(line.Transport) != t {
		return errors.Newf("the plugin listens on %s, not %s", line.Transport, t)
	}

	switch t {
	case TransportUnix:
		if line.Address != dir.join("plugin.sock") {
			return errors.Newf("the plugin listens at %s, outside its run directory", line.Address)
		}
	case TransportTCP:
		host, _, err := net.SplitHostPort(line.Address)
		if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
			return errors.Newf("the plugin listens at %s, not on loopback", line.Address)
		}
	case TransportStdio, TransportAuto:
	}

	return nil
}

// withStderr adds what the plugin wrote to stderr to an error it caused.
func (r *running) withStderr(err error) error {
	if tail := r.stderr.String(); tail != "" {
		return errors.Wrapf(err, "plugin stderr: %s", tail)
	}

	return err
}

// kill ends the plugin's process group at once, and waits for it. A plugin
// that has exited is not signalled, since its group ID may be reused.
func (r *running) kill() {
	r.forceKill()
	<-r.exited
	_ = r.release()
}

// forceKill kills the plugin's process group without waiting for it, for a
// process that is about to end.
func (r *running) forceKill() {
	select {
	case <-r.exited:
	default:
		r.group.kill()
	}
}

// Close ends the plugin and removes its run directory: the connection and
// its stdin close, which ends a plugin that answers, and a kill ends one that
// does not within wait.
func (r *running) Close(wait time.Duration) error {
	var err error

	r.closeOnce.Do(func() {
		if r.Conn != nil {
			_ = r.Conn.Close()
		}

		_ = r.stdin.Close()

		select {
		case <-r.exited:
		case <-time.After(wait):
			r.kill()
		}

		err = errors.Join(r.release(), r.dir.Close())
	})

	return err
}

// cappedBuffer keeps the first limit bytes written to it.
type cappedBuffer struct {
	mu    sync.Mutex
	buf   []byte
	limit int
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if room := b.limit - len(b.buf); room > 0 {
		b.buf = append(b.buf, p[:min(room, len(p))]...)
	}

	return len(p), nil
}

func (b *cappedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return string(b.buf)
}
