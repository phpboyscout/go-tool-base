package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/httpclient"
)

const (
	// filePermissions is the permission mode for telemetry data files.
	filePermissions = 0o600
	// dirPermissions keeps a created data directory to the user.
	dirPermissions = 0o700
	// httpTimeout is the timeout for telemetry HTTP requests.
	httpTimeout = 5 * time.Second
	// httpErrorThreshold is the HTTP status code threshold for error logging.
	httpErrorThreshold = 400
	// maxTelemetryResponseBytes caps the bytes read from a telemetry
	// backend response body. Closes M-4 from
	// docs/development/reports/security-audit-2026-04-17.md — a hostile
	// or malfunctioning endpoint cannot stream an unbounded response
	// that would exhaust memory. 1 MiB is more than enough for the
	// JSON status payloads these backends return.
	maxTelemetryResponseBytes int64 = 1 << 20 // 1 MiB
)

// Backend is the interface for telemetry data sinks.
// Implementations must be safe for concurrent use.
// Send must be non-blocking or short-timeout to avoid impacting CLI performance.
type Backend interface {
	Send(ctx context.Context, events []Event) error
	Close() error
}

// --- Noop backend ---

type noopBackend struct{}

// NewNoopBackend returns a backend that silently discards all events.
func NewNoopBackend() Backend                                  { return &noopBackend{} }
func (n *noopBackend) Send(_ context.Context, _ []Event) error { return nil }
func (n *noopBackend) Close() error                            { return nil }

// --- Stdout backend (debugging) ---

type stdoutBackend struct{ w io.Writer }

// NewStdoutBackend returns a backend that writes events as pretty-printed JSON.
func NewStdoutBackend(w io.Writer) Backend { return &stdoutBackend{w: w} }

func (s *stdoutBackend) Send(_ context.Context, events []Event) error {
	enc := json.NewEncoder(s.w)
	enc.SetIndent("", "  ")

	return enc.Encode(events)
}

func (s *stdoutBackend) Close() error { return nil }

// --- File backend (local-only mode) ---

type fileBackend struct {
	path string
	mu   sync.Mutex
}

// NewFileBackend returns a backend that appends events as newline-delimited JSON.
func NewFileBackend(path string) Backend { return &fileBackend{path: path} }

func (f *fileBackend) Send(_ context.Context, events []Event) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(f.path), dirPermissions); err != nil {
		return errors.Wrap(err, "creating the telemetry log directory")
	}

	file, err := os.OpenFile(f.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, filePermissions)
	if err != nil {
		return errors.Wrap(err, "opening telemetry log")
	}

	defer func() { _ = file.Close() }()

	enc := json.NewEncoder(file)
	for _, event := range events {
		if err := enc.Encode(event); err != nil {
			return errors.Wrap(err, "writing telemetry event")
		}
	}

	return nil
}

func (f *fileBackend) Close() error { return nil }

// --- HTTP backend ---

type httpBackend struct {
	endpoint string
	client   *http.Client
	log      *slog.Logger
}

// NewHTTPBackend returns a backend that POSTs events as JSON to the given endpoint.
//
// Send returns transport-level failures (a refused connection, a timeout, a
// non-2xx status) so the spill/retry layer can honour the configured
// DeliveryMode: under DeliveryAtLeastOnce a failed batch's spill file is
// retained for the next flush rather than deleted as if delivered. This does
// not block the user — callers (Flush, flushSpillFiles) log the error at
// debug/warn and continue; the error only informs the retain-vs-delete
// decision. Non-2xx responses are additionally logged at debug level via the
// provided logger.
func NewHTTPBackend(endpoint string, log *slog.Logger) Backend {
	return &httpBackend{
		endpoint: endpoint,
		client:   httpclient.NewClient(httpclient.WithTimeout(httpTimeout)),
		log:      log,
	}
}

func (h *httpBackend) Send(ctx context.Context, events []Event) error {
	body, err := json.Marshal(events)
	if err != nil {
		return errors.Wrap(err, "marshalling telemetry events")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.Wrap(err, "creating telemetry request")
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := h.client.Do(req)
	if err != nil {
		// Return the transport failure so the at-least-once spill layer
		// retains the batch instead of treating it as delivered. The caller
		// never blocks on this — it logs and continues.
		return errors.Wrap(err, "sending telemetry batch")
	}

	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxTelemetryResponseBytes))
		_ = resp.Body.Close()
	}()

	if resp.StatusCode >= httpErrorThreshold {
		h.log.Debug("telemetry endpoint returned non-success status",
			"status", resp.StatusCode, "endpoint", h.endpoint)

		return errors.Newf("telemetry endpoint returned status %d", resp.StatusCode)
	}

	return nil
}

func (h *httpBackend) Close() error { return nil }
