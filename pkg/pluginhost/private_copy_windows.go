//go:build windows

package pluginhost

import (
	"golang.org/x/sys/windows"

	"gitlab.com/phpboyscout/go/errors"
)

// startPrivateCopy starts the plugin from a private copy of the bytes the host
// verified (spec 0223 D48): a file in the owner-only run directory, held open
// sharing only reads until the plugin has exited, so nothing can rewrite,
// rename or delete it while it runs. The returned func lets go of it.
func startPrivateCopy(binary []byte, dir runDir, name string, start func(path string) error) (func(), error) {
	path, err := fileCopy(binary, dir, name+".exe")
	if err != nil {
		return nil, err
	}

	hold, err := holdReadOnly(path)
	if err != nil {
		return nil, err
	}

	release := func() { _ = windows.CloseHandle(hold) }

	if err := start(path); err != nil {
		release()

		return nil, err
	}

	return release, nil
}

func holdReadOnly(path string) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, errors.Wrap(err, "holding the plugin's copy")
	}

	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return 0, errors.Wrap(err, "holding the plugin's copy")
	}

	return h, nil
}

// hideHostEnviron has nothing to do on Windows, which has no /proc.
func hideHostEnviron() {}
