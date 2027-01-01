package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"gitlab.com/phpboyscout/go-tool-base/pkg/telemetrytypes"
)

const (
	maxSpillFileSize = 1 << 20 // 1 MB
	maxSpillFiles    = 10
	spillPattern     = "telemetry-spill-*.json"
)

// spillToDisk writes the current buffer to a spill file and clears the buffer.
// It reports false when the events are still in the buffer.
// Must be called with c.mu held.
func (c *Collector) spillToDisk() bool {
	if c.dataDir == "" {
		c.enforceBufferBound()

		return false
	}

	data, err := json.Marshal(c.buffer)
	if err != nil {
		c.log.Debug("failed to marshal spill data", "error", err)
		c.enforceBufferBound()

		return false
	}

	// If the serialised buffer exceeds the file size cap, split into chunks
	// rather than truncating (which would produce invalid JSON).
	chunks := splitSpillData(c.buffer, data)

	c.pruneSpillFiles()

	if err := os.MkdirAll(c.dataDir, dirPermissions); err != nil {
		c.log.Debug("failed to create the telemetry directory", "error", err)
		c.enforceBufferBound()

		return false
	}

	var written []string

	for i, chunk := range chunks {
		filename := filepath.Join(c.dataDir, fmt.Sprintf("telemetry-spill-%d-%d.json", time.Now().UnixNano(), i))

		written = append(written, filename)

		if err := c.writeFile(filename, chunk, filePermissions); err != nil {
			c.log.Debug("failed to write spill file", "error", err)

			// The events stay in the buffer, so a file left here sends them twice.
			for _, name := range written {
				c.removeSpillFile(name)
			}

			c.enforceBufferBound()

			return false
		}
	}

	c.buffer = c.buffer[:0]

	return true
}

// enforceBufferBound keeps the in-memory buffer bounded when spill is
// unavailable, dropping the oldest events so a misconfigured or failing spill
// path cannot grow the buffer without limit. Newest events are retained as the
// most useful. Must be called with c.mu held.
func (c *Collector) enforceBufferBound() {
	if len(c.buffer) <= c.maxBuffer {
		return
	}

	drop := len(c.buffer) - c.maxBuffer
	c.buffer = append(c.buffer[:0], c.buffer[drop:]...)
	c.log.Debug("telemetry buffer overflow; dropped oldest events", "dropped", drop)
}

// splitSpillData splits the buffer into chunks that each fit within maxSpillFileSize.
// If the entire buffer fits, returns a single chunk. If individual events are
// larger than the cap, they are included as single-element chunks (best effort).
func splitSpillData(events []Event, fullData []byte) [][]byte {
	if len(fullData) <= maxSpillFileSize {
		return [][]byte{fullData}
	}

	var chunks [][]byte

	var batch []Event

	for _, e := range events {
		batch = append(batch, e)

		data, err := json.Marshal(batch)
		if err == nil && len(data) <= maxSpillFileSize {
			continue
		}

		chunks, batch = flushBatch(chunks, batch, e)
	}

	if len(batch) > 0 {
		if data, err := json.Marshal(batch); err == nil {
			chunks = append(chunks, data)
		}
	}

	return chunks
}

// flushBatch appends the current batch (minus the last event) to chunks and
// returns the updated chunks and a new batch starting with the overflow event.
func flushBatch(chunks [][]byte, batch []Event, overflow Event) ([][]byte, []Event) {
	if len(batch) > 1 {
		if prev, err := json.Marshal(batch[:len(batch)-1]); err == nil {
			chunks = append(chunks, prev)
		}

		return chunks, []Event{overflow}
	}

	// Single event exceeds cap — include it anyway (best effort)
	if single, err := json.Marshal(batch); err == nil {
		chunks = append(chunks, single)
	}

	return chunks, nil
}

// flushSpillFiles reads and sends all spill files, cleaning up after successful delivery.
// Delivery mode controls whether files are deleted before or after send.
func (c *Collector) flushSpillFiles(ctx context.Context) error {
	if c.dataDir == "" {
		return nil
	}

	files, err := filepath.Glob(filepath.Join(c.dataDir, spillPattern))
	if err != nil || len(files) == 0 {
		return err
	}

	sort.Strings(files)

	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			c.log.Debug("failed to read spill file", "error", err, "file", f)

			continue
		}

		var events []Event
		if err := json.Unmarshal(data, &events); err != nil {
			c.log.Debug("failed to unmarshal spill file", "error", err, "file", f)
			c.removeSpillFile(f)

			continue
		}

		if c.deliveryMode == telemetrytypes.DeliveryAtMostOnce {
			c.removeSpillFile(f)
		}

		if err := c.backend.Send(ctx, events); err != nil {
			c.log.Debug("failed to send spill file", "error", err, "file", f)

			continue
		}

		if c.deliveryMode == telemetrytypes.DeliveryAtLeastOnce {
			c.removeSpillFile(f)
		}
	}

	return nil
}

// removeSpillFile deletes the spill file at path and logs at WARN if
// the removal fails — so operators can see when files are accumulating
// due to permissions, read-only filesystems, or races. Logs only the
// basename, never the full path (which would leak the data directory
// location). Closes L-3 from
// docs/development/reports/security-audit-2026-04-17.md.
func (c *Collector) removeSpillFile(path string) {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		c.log.Warn("failed to remove spill file",
			"file", filepath.Base(path),
			"error", err)
	}
}

// deleteSpillFiles removes all spill files. Used by Drop() on consent withdrawal.
func (c *Collector) deleteSpillFiles() error {
	if c.dataDir == "" {
		return nil
	}

	files, _ := filepath.Glob(filepath.Join(c.dataDir, spillPattern))
	for _, f := range files {
		c.removeSpillFile(f)
	}

	return nil
}

// pruneSpillFiles removes the oldest spill files when the count reaches
// maxSpillFiles, bounding on-disk usage. This is the cap that bounds the
// DeliveryAtLeastOnce guarantee: the discarded files were never sent, so each
// prune is a bounded, deliberate breach of at-least-once delivery and is logged
// at WARN so operators can see events being dropped (typically a long-offline
// machine whose backend is unreachable).
//
// The prune frees room for exactly one incoming file. A single spill may write
// several chunk files, so a multi-chunk spill can re-breach the cap it just
// pruned for; the cap self-corrects on the next spill cycle. Must be called
// with c.mu held.
func (c *Collector) pruneSpillFiles() {
	if c.dataDir == "" {
		return
	}

	files, _ := filepath.Glob(filepath.Join(c.dataDir, spillPattern))
	if len(files) < maxSpillFiles {
		return
	}

	sort.Strings(files)

	doomed := files[:len(files)-maxSpillFiles+1]

	c.log.Warn("telemetry spill cap reached; discarding oldest un-sent spill files",
		"discarded", len(doomed),
		"cap", maxSpillFiles,
		"delivery", string(c.deliveryMode))

	for _, f := range doomed {
		c.removeSpillFile(f)
	}
}
