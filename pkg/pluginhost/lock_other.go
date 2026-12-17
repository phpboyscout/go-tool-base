//go:build !unix && !windows

package pluginhost

import "os"

// lockFile takes no lock where the host has no file lock to take.
func lockFile(string, os.FileMode) (func(), error) { return func() {}, nil }
