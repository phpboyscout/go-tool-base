package pluginhost

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRefuseDownloaded(t *testing.T) {
	t.Parallel()

	plugin := Plugin{Name: "heavy", Target: "/plugins/tool-heavy", checked: "/plugins/tool-heavy"}

	marked := &Host{downloadedMark: func(string) (bool, error) { return true, nil }}
	err := marked.refuseDownloaded(plugin)
	require.ErrorIs(t, err, ErrPluginDownloaded, "spec 0223 D47")
	assert.Contains(t, err.Error(), "/plugins/tool-heavy")

	clean := &Host{downloadedMark: func(string) (bool, error) { return false, nil }}
	require.NoError(t, clean.refuseDownloaded(plugin))

	unreadable := &Host{downloadedMark: func(string) (bool, error) { return false, errors.New("io") }}
	require.ErrorIs(t, unreadable.refuseDownloaded(plugin), ErrPluginRefused, "a mark that cannot be read is not a clean file")
}

// The mark is read from the file the checks ran on, not through the link the
// plugin was named by, which could be repointed after the read (#294).
func TestRefuseDownloaded_AsksAboutTheCheckedFile(t *testing.T) {
	t.Parallel()

	var asked string

	h := &Host{downloadedMark: func(path string) (bool, error) { asked = path; return false, nil }}
	require.NoError(t, h.refuseDownloaded(Plugin{Name: "heavy", Target: "/plugins/tool-heavy", checked: "/opt/heavy/bin"}))
	assert.Equal(t, "/opt/heavy/bin", asked)
}
