//go:build unix

package fileowner_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"testing/fstest"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/internal/fileowner"
)

// ownedFS reports chosen owners for a link and for the file it points at.
type ownedFS struct {
	afero.Fs

	link, target uint32
}

func (o ownedFS) LstatIfPossible(name string) (fs.FileInfo, bool, error) {
	info, err := o.stat(name, o.link)

	return info, true, err
}

func (o ownedFS) Stat(name string) (fs.FileInfo, error) { return o.stat(name, o.target) }

func (o ownedFS) stat(name string, uid uint32) (fs.FileInfo, error) {
	info, err := o.Fs.Stat(name)

	return ownedInfo{FileInfo: info, uid: uid}, err
}

type ownedInfo struct {
	fs.FileInfo

	uid uint32
}

func (i ownedInfo) Sys() any { return &syscall.Stat_t{Uid: i.uid} }

func TestOther_NamesAnotherAccount(t *testing.T) {
	t.Parallel()

	info, err := os.Stat(t.TempDir())
	require.NoError(t, err)

	stat, ok := info.Sys().(*syscall.Stat_t)
	require.True(t, ok)

	self, other := stat.Uid, stat.Uid+1

	mem := afero.NewMemMapFs()
	require.NoError(t, afero.WriteFile(mem, "f", nil, 0o600))

	for name, tt := range map[string]struct {
		link, target uint32
		foreign      bool
	}{
		"the running user":                   {link: self, target: self},
		"root":                               {link: 0, target: 0},
		"somebody else":                      {link: other, target: other, foreign: true},
		"their link to the user's file":      {link: other, target: self, foreign: true},
		"the user's link to somebody's file": {link: self, target: other, foreign: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			owner, err := fileowner.Other(ownedFS{Fs: mem, link: tt.link, target: tt.target}, "f")
			require.NoError(t, err)

			if tt.foreign {
				assert.Regexp(t, `^user \d+$`, owner)
			} else {
				assert.Empty(t, owner)
			}
		})
	}
}

func TestOther_AFileTheUserWrote(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "f")
	require.NoError(t, os.WriteFile(path, nil, 0o600))

	owner, err := fileowner.Other(afero.NewOsFs(), path)
	require.NoError(t, err)
	assert.Empty(t, owner)
}

func TestOther_AFilesystemWithoutOwners(t *testing.T) {
	t.Parallel()

	owner, err := fileowner.Other(afero.FromIOFS{FS: fstest.MapFS{"f": {}}}, "f")
	require.NoError(t, err)
	assert.Empty(t, owner)
}

func TestOther_AFileItCannotRead(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dangling := filepath.Join(dir, "dangling")
	require.NoError(t, os.Symlink(filepath.Join(dir, "gone"), dangling))

	for name, path := range map[string]string{"missing": filepath.Join(dir, "gone"), "a link to nothing": dangling} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := fileowner.Other(afero.NewOsFs(), path)
			require.ErrorIs(t, err, fs.ErrNotExist)
		})
	}
}
