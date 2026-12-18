//go:build unix

package pluginhost

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A FIFO's size reads as zero, so only the bound on the read itself stops
// one that yields more than the limit, as a file that grows after the size
// check would.
func TestReadBounded_RefusesMoreThanTheLimitWhenRead(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "grows")
	require.NoError(t, syscall.Mkfifo(path, 0o600))

	go func() {
		w, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			return
		}
		defer func() { _ = w.Close() }()

		_, _ = w.WriteString(strings.Repeat("x", 64))
	}()

	_, err := readBounded(path, 16)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "gave more than 16 bytes when read")
}
