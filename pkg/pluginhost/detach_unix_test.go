//go:build unix

package pluginhost

import "syscall"

// detachedProcAttr puts a child in a session of its own, out of the plugin's
// process group, as a daemon does.
func detachedProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}
