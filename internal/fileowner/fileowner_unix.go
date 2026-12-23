//go:build unix

package fileowner

import (
	"io/fs"
	"os"
	"strconv"
	"syscall"

	"github.com/spf13/afero"
)

// Other names the account that owns path, or the link at path, when it is
// neither the running user nor root. It is empty for a filesystem that keeps
// no owners.
func Other(afs afero.Fs, path string) (string, error) {
	if l, ok := afs.(afero.Lstater); ok {
		info, _, err := l.LstatIfPossible(path)
		if err != nil {
			return "", err
		}

		if owner := otherOwner(info); owner != "" {
			return owner, nil
		}
	}

	info, err := afs.Stat(path)
	if err != nil {
		return "", err
	}

	return otherOwner(info), nil
}

func otherOwner(info fs.FileInfo) string {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid == 0 || int(stat.Uid) == os.Getuid() {
		return ""
	}

	return "user " + strconv.FormatUint(uint64(stat.Uid), 10)
}
