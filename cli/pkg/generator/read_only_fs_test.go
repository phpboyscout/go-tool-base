package generator

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func TestReadOnlyFS_RefusesAndRecordsEveryChange(t *testing.T) {
	t.Parallel()

	for name, change := range map[string]func(fs *readOnlyFS) error{
		"create":     func(fs *readOnlyFS) error { _, err := fs.Create("/p/f"); return err },
		"write file": func(fs *readOnlyFS) error { return afero.WriteFile(fs, "/p/f", nil, DefaultFileMode) },
		"append": func(fs *readOnlyFS) error {
			_, err := fs.OpenFile("/p/f", os.O_APPEND|os.O_WRONLY, 0)

			return err
		},
		"truncate": func(fs *readOnlyFS) error {
			_, err := fs.OpenFile("/p/f", os.O_TRUNC, 0)

			return err
		},
		"mkdir":      func(fs *readOnlyFS) error { return fs.Mkdir("/p/d", 0o755) },
		"mkdir all":  func(fs *readOnlyFS) error { return fs.MkdirAll("/p/d/e", 0o755) },
		"remove":     func(fs *readOnlyFS) error { return fs.Remove("/p/f") },
		"remove all": func(fs *readOnlyFS) error { return fs.RemoveAll("/p") },
		"rename":     func(fs *readOnlyFS) error { return fs.Rename("/p/f", "/p/g") },
		"chmod":      func(fs *readOnlyFS) error { return fs.Chmod("/p/f", 0o600) },
		"chown":      func(fs *readOnlyFS) error { return fs.Chown("/p/f", 1, 1) },
		"chtimes":    func(fs *readOnlyFS) error { return fs.Chtimes("/p/f", time.Now(), time.Now()) },
		"symlink":    func(fs *readOnlyFS) error { return fs.SymlinkIfPossible("/p/f", "/p/l") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			base := afero.NewMemMapFs()
			require.NoError(t, afero.WriteFile(base, "/p/f", []byte("mine"), DefaultFileMode))

			var log writeLog

			guarded, ok := readOnly(base, &log).(*readOnlyFS)
			require.True(t, ok)

			require.ErrorIs(t, change(guarded), ErrOutsideGate)
			assert.Len(t, log.all(), 1)

			got, err := afero.ReadFile(guarded, "/p/f")
			require.NoError(t, err)
			assert.Equal(t, "mine", string(got))
		})
	}
}

func TestReadOnlyFS_StillReadsLinks(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	link := filepath.Join(dir, "link")
	require.NoError(t, os.Symlink("target", link))

	guarded, ok := readOnly(afero.NewOsFs(), &writeLog{}).(*readOnlyFS)
	require.True(t, ok)

	info, used, err := guarded.LstatIfPossible(link)
	require.NoError(t, err)
	assert.True(t, used)
	assert.NotZero(t, info.Mode()&os.ModeSymlink)

	target, err := guarded.ReadlinkIfPossible(link)
	require.NoError(t, err)
	assert.Equal(t, "target", target)
}

// A generator's own handle is read-only, a staged run's too, and the caller
// keeps the filesystem it passed in.
func TestGenerator_HoldsAReadOnlyFilesystem(t *testing.T) {
	t.Parallel()

	p := &props.Props{FS: afero.NewMemMapFs(), Logger: logger.NewNoop()}
	g := New(p, &Config{})

	assert.IsType(t, &readOnlyFS{}, g.props.FS)
	assert.IsType(t, &afero.MemMapFs{}, g.writable())
	assert.IsType(t, &afero.MemMapFs{}, p.FS)
	assert.Same(t, g.props.FS, New(g.props, &Config{}).props.FS)

	restore := g.swapFS(newStagedFS(g.writable()))

	assert.IsType(t, &readOnlyFS{}, g.props.FS)
	assert.IsType(t, &stagedFS{}, g.writable())
	restore()
	assert.IsType(t, &afero.MemMapFs{}, g.writable())
}
