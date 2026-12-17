//go:build windows

package pluginhost

import "syscall"

// detachedProcAttr has nothing to set on Windows: a child cannot leave the
// plugin's job, but it still holds the plugin's stderr.
func detachedProcAttr() *syscall.SysProcAttr { return nil }
