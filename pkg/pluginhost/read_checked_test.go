package pluginhost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The host holds a plugin's whole binary to run the bytes it verified, so a
// binary past the cap is refused before any of it is read (#296).
func TestReadChecked_RefusesABinaryPastTheCap(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "tool-heavy")
	f, err := os.Create(path)
	require.NoError(t, err)
	require.NoError(t, f.Truncate(maxPluginSize+1), "sparse, so the test writes nothing")
	require.NoError(t, f.Close())

	_, err = readChecked(Plugin{Name: "heavy", Target: path, checked: path})
	require.ErrorIs(t, err, ErrPluginRefused)
	assert.Contains(t, err.Error(), "is 1073741825 bytes", "refused on its size, before reading")
}
