package pluginhost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestHasDownloadedMark_ReadsQuarantine(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "tool-heavy")
	require.NoError(t, os.WriteFile(path, []byte("plugin"), 0o700))

	marked, err := hasDownloadedMark(path)
	require.NoError(t, err)
	assert.False(t, marked)

	require.NoError(t, unix.Setxattr(path, quarantineAttr, []byte("0081;00000000;Safari;"), 0))

	marked, err = hasDownloadedMark(path)
	require.NoError(t, err)
	assert.True(t, marked)
	assert.Contains(t, clearMarkHint(path), "xattr -d com.apple.quarantine "+path)
}
