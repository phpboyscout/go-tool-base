//go:build unix

package pluginhost

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

// Not parallel: they change the process's folder.

func TestUserFolderEnv_NamesTheFolderAsTheShellDoes(t *testing.T) {
	dir := t.TempDir()
	real, link := filepath.Join(dir, "real"), filepath.Join(dir, "link")
	require.NoError(t, os.Mkdir(real, 0o700))
	require.NoError(t, os.Symlink(real, link))
	t.Chdir(link)

	assert.Equal(t, []string{"PWD=" + link}, userFolderEnv())
}

func TestLaunch_StartsWhenTheUsersFolderIsGone(t *testing.T) {
	h, p := testLaunchHost(t, "1.2.3")
	dir := filepath.Join(t.TempDir(), "gone")
	require.NoError(t, os.Mkdir(dir, 0o700))
	t.Chdir(dir)
	require.NoError(t, os.Remove(dir))
	assert.Empty(t, userFolderEnv())

	r, err := h.launch(t.Context(), p, inUserFolder)
	require.NoError(t, err)

	_, err = r.Describe(t.Context(), &pluginv1.DescribeRequest{})
	require.NoError(t, err)
	require.NoError(t, r.Close(5*time.Second))
}
