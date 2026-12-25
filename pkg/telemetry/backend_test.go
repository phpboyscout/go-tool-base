package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/telemetrytypes"
)

func TestNoopBackend(t *testing.T) {
	t.Parallel()

	b := NewNoopBackend()

	if err := b.Send(context.Background(), []Event{{Name: "test"}}); err != nil {
		t.Errorf("noop send: %v", err)
	}

	if err := b.Close(); err != nil {
		t.Errorf("noop close: %v", err)
	}
}

func TestStdoutBackend(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	b := NewStdoutBackend(&buf)

	events := []Event{
		{
			Timestamp: time.Date(2026, 3, 30, 10, 0, 0, 0, time.UTC),
			Type:      telemetrytypes.EventCommandInvocation,
			Name:      "generate",
			ToolName:  "mytool",
		},
	}

	if err := b.Send(context.Background(), events); err != nil {
		t.Fatalf("stdout send: %v", err)
	}

	var parsed []Event
	if err := json.Unmarshal(buf.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid JSON output: %v", err)
	}

	if len(parsed) != 1 {
		t.Fatalf("expected 1 event, got %d", len(parsed))
	}

	if parsed[0].Name != "generate" {
		t.Errorf("name = %q, want %q", parsed[0].Name, "generate")
	}
}

func TestFileBackend(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "telemetry.log")
	b := NewFileBackend(path)

	events := []Event{
		{Type: telemetrytypes.EventCommandInvocation, Name: "first"},
		{Type: telemetrytypes.EventCommandError, Name: "second"},
	}

	if err := b.Send(context.Background(), events); err != nil {
		t.Fatalf("file send: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(lines))
	}

	var e1, e2 Event

	if err := json.Unmarshal([]byte(lines[0]), &e1); err != nil {
		t.Fatalf("unmarshal line 0: %v", err)
	}

	if err := json.Unmarshal([]byte(lines[1]), &e2); err != nil {
		t.Fatalf("unmarshal line 1: %v", err)
	}

	if e1.Name != "first" {
		t.Errorf("first event name = %q", e1.Name)
	}

	if e2.Name != "second" {
		t.Errorf("second event name = %q", e2.Name)
	}
}

func TestHTTPBackend_Success(t *testing.T) {
	t.Parallel()

	var received []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received, _ = io.ReadAll(r.Body)

		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("content-type = %q, want application/json", ct)
		}

		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	b := NewHTTPBackend(srv.URL, logger.ToSlog(logger.NewNoop()))

	events := []Event{{Type: telemetrytypes.EventCommandInvocation, Name: "test"}}
	if err := b.Send(context.Background(), events); err != nil {
		t.Fatalf("http send: %v", err)
	}

	var parsed []Event
	if err := json.Unmarshal(received, &parsed); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	if len(parsed) != 1 || parsed[0].Name != "test" {
		t.Errorf("unexpected payload: %s", received)
	}
}

func TestHTTPBackend_Non2xx(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	b := NewHTTPBackend(srv.URL, logger.ToSlog(logger.NewNoop()))

	// A non-2xx response is a delivery failure: it must surface so the
	// at-least-once spill layer retains the batch rather than dropping it.
	err := b.Send(context.Background(), []Event{{Name: "test"}})
	if err == nil {
		t.Error("expected an error for non-2xx status, got nil")
	}
}

func TestHTTPBackend_NetworkError(t *testing.T) {
	t.Parallel()

	// Closed server — connection refused
	b := NewHTTPBackend("http://127.0.0.1:1", logger.ToSlog(logger.NewNoop()))

	// A transport failure must surface (not be swallowed) so the spill/retry
	// layer can honour at-least-once delivery.
	err := b.Send(context.Background(), []Event{{Name: "test"}})
	if err == nil {
		t.Error("expected an error for network failure, got nil")
	}
}

func TestBackend_CloseIsNoop(t *testing.T) {
	t.Parallel()

	backends := []Backend{
		NewStdoutBackend(&strings.Builder{}),
		NewFileBackend(filepath.Join(t.TempDir(), "t.log")),
		NewHTTPBackend("https://example.invalid", logger.ToSlog(logger.NewNoop())),
	}

	for _, b := range backends {
		if err := b.Close(); err != nil {
			t.Errorf("%T.Close() = %v, want nil", b, err)
		}
	}
}

func TestFileBackend_Send_OpenError(t *testing.T) {
	t.Parallel()

	b := NewFileBackend(t.TempDir())

	err := b.Send(context.Background(), []Event{{Name: "e"}})
	if err == nil {
		t.Fatal("expected an error opening a directory as the telemetry log")
	}

	if !strings.Contains(err.Error(), "opening telemetry log") {
		t.Errorf("error = %v, want wrap 'opening telemetry log'", err)
	}
}

func TestHTTPBackend_Send_DrainsLargeResponse(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		// Write a sizeable body to exercise the limited drain.
		_, _ = w.Write([]byte(strings.Repeat("a", 4096)))
	}))
	defer srv.Close()

	b := NewHTTPBackend(srv.URL, logger.ToSlog(logger.NewNoop()))
	if err := b.Send(context.Background(), []Event{{Name: "x"}}); err != nil {
		t.Fatalf("send: %v", err)
	}
}

func TestFileBackend_Send_DirectoryError(t *testing.T) {
	t.Parallel()

	notADir := filepath.Join(t.TempDir(), "regular")
	require.NoError(t, os.WriteFile(notADir, []byte("x"), 0o600))

	err := NewFileBackend(filepath.Join(notADir, "child.log")).Send(t.Context(), []Event{{Name: "e"}})
	require.ErrorContains(t, err, "creating the telemetry log directory")
}
