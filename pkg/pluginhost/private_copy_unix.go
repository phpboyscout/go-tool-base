//go:build unix

package pluginhost

import (
	"io/fs"
	"syscall"

	"gitlab.com/phpboyscout/go/errors"
)

// startPrivateCopy starts the plugin from a private copy of the bytes the host
// verified (spec 0223 D48): a sealed memory file where the system runs one,
// else a file in the run directory named name, which goes with it. start is given the
// path to execute. The returned func releases the memory file once the plugin
// has exited.
func startPrivateCopy(binary []byte, dir runDir, name string, start func(path string) error) (func(), error) {
	if path, release, err := memoryCopy(binary); err == nil {
		err = start(path)
		if err == nil {
			return release, nil
		}

		release()

		if !refusedToRun(err) {
			return nil, err
		}
	}

	path, err := fileCopy(binary, dir, name)
	if err != nil {
		return nil, err
	}

	if err := start(path); err != nil {
		return nil, err
	}

	return func() {}, nil
}

// refusedToRun is the system declining to execute the memory file, as a
// noexec policy does, rather than the plugin failing to start.
func refusedToRun(err error) bool {
	return errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM)
}
