//go:build unix || windows

package pluginhost

import (
	"os"

	"gitlab.com/phpboyscout/go/errors"
)

// privateCopyPerm lets only the host's user read and run the copy.
const privateCopyPerm = 0o700

// fileCopy writes binary to the run directory, readable and runnable only by
// the user the plugin runs as. A process of that user can still rewrite it, which D3
// already leaves outside the plugin's defence.
func fileCopy(binary []byte, dir runDir, name string) (string, error) {
	path := dir.join(name)

	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, privateCopyPerm)
	if err != nil {
		return "", errors.Wrap(err, "copying the plugin to run")
	}

	if _, err := f.Write(binary); err != nil {
		_ = f.Close()

		return "", errors.Wrap(err, "copying the plugin to run")
	}

	if err := f.Close(); err != nil {
		return "", errors.Wrap(err, "copying the plugin to run")
	}

	if err := dir.giveToOwner(path); err != nil {
		return "", err
	}

	return path, nil
}
