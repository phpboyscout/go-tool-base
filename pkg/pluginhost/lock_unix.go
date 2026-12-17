//go:build unix

package pluginhost

import (
	"os"

	"golang.org/x/sys/unix"
)

// lockFile holds an exclusive lock on path, creating it with perm, until the
// returned func is called.
func lockFile(path string, perm os.FileMode) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, perm)
	if err != nil {
		return nil, err
	}

	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX); err != nil {
		_ = f.Close()

		return nil, err
	}

	return func() { _ = f.Close() }, nil
}
