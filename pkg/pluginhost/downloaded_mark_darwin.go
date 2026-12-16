package pluginhost

import (
	"errors"

	"golang.org/x/sys/unix"
)

// quarantineAttr is the extended attribute macOS sets on a downloaded file.
const quarantineAttr = "com.apple.quarantine"

// hasDownloadedMark reports whether path carries macOS's quarantine mark.
func hasDownloadedMark(path string) (bool, error) {
	_, err := unix.Getxattr(path, quarantineAttr, nil)

	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, unix.ENOATTR):
		return false, nil
	default:
		return false, err
	}
}

// clearMarkHint is how to clear the mark, once the plugin's origin is trusted.
func clearMarkHint(path string) string {
	return "If you trust where it came from, clear the mark with `xattr -d " + quarantineAttr + " " + path + "`."
}
