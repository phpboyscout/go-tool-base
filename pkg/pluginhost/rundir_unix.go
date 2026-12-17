//go:build unix

package pluginhost

import (
	"os"
	"syscall"

	"gitlab.com/phpboyscout/go/errors"
)

// restrictRunDir has nothing to add on Unix, where the mode keeps other users
// out.
func restrictRunDir(string) error { return nil }

// removalRefusedForNow is false on Unix, where a running file can be removed.
func removalRefusedForNow(error) bool { return false }

func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)

	return err == nil || errors.Is(err, syscall.EPERM)
}

func ownedDir(path string, uid int) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return false
	}

	stat, ok := info.Sys().(*syscall.Stat_t)

	return ok && int(stat.Uid) == uid
}
