//go:build windows

package pluginhost

import (
	"os"

	"golang.org/x/sys/windows"
)

// lockFile holds an exclusive lock on path, creating it with perm, until the
// returned func is called.
func lockFile(path string, perm os.FileMode) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, perm)
	if err != nil {
		return nil, err
	}

	var whole windows.Overlapped

	if err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &whole); err != nil {
		_ = f.Close()

		return nil, err
	}

	return func() { _ = f.Close() }, nil
}
