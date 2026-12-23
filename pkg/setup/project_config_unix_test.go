//go:build unix

package setup_test

import (
	iofs "io/fs"
	"syscall"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

const strangerUID = 424242

// ownedFs reports the owners it is given, as another user's file would have.
type ownedFs struct {
	afero.Fs
	owners map[string]uint32
}

type ownedInfo struct {
	iofs.FileInfo
	uid uint32
}

func (i ownedInfo) Sys() any { return &syscall.Stat_t{Uid: i.uid} }

func (f ownedFs) Stat(name string) (iofs.FileInfo, error) {
	info, err := f.Fs.Stat(name)
	if uid, ok := f.owners[name]; ok && err == nil {
		return ownedInfo{FileInfo: info, uid: uid}, nil
	}

	return info, err
}

func TestFindProjectConfig_AnotherUsersFileNeedsTrust(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	t.Setenv("XDG_CONFIG_HOME", "")

	const theirs, own = "/srv/shared/sub/.mytool.yaml", "/srv/shared/.mytool.yaml"

	tool := props.Tool{Name: "mytool"}
	fs := ownedFs{Fs: afero.NewMemMapFs(), owners: map[string]uint32{theirs: strangerUID, own: 0}}
	require.NoError(t, fs.MkdirAll("/srv/shared/.git", 0o755))
	require.NoError(t, afero.WriteFile(fs, theirs, []byte("a: 1\n"), 0o644))

	got, err := setup.FindProjectConfig(fs, tool, "/srv/shared/sub", nil)
	require.NoError(t, err)
	assert.Empty(t, got.Path)
	assert.Equal(t, []setup.IgnoredProjectConfig{{Path: theirs, Reason: "it belongs to user 424242", Trustable: true}}, got.Ignored)

	require.NoError(t, afero.WriteFile(fs, own, []byte("a: 2\n"), 0o644))
	got, err = setup.FindProjectConfig(fs, tool, "/srv/shared/sub", nil)
	require.NoError(t, err)
	assert.Equal(t, own, got.Path, "a stranger's file does not hide one that counts, and root's counts")

	require.NoError(t, setup.TrustProjectConfig(fs, tool, theirs))
	got, err = setup.FindProjectConfig(fs, tool, "/srv/shared/sub", nil)
	require.NoError(t, err)
	assert.Equal(t, theirs, got.Path)
	assert.Empty(t, got.Ignored)

	require.NoError(t, afero.WriteFile(fs, theirs, []byte("a: 3\n"), 0o644))
	got, err = setup.FindProjectConfig(fs, tool, "/srv/shared/sub", nil)
	require.NoError(t, err)
	assert.Equal(t, own, got.Path, "trust ends when the file changes")
}
