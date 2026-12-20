//go:build unix

package pluginhost

import (
	"os/exec"
	"syscall"
)

// processGroup is the plugin's own process group (spec 0223 D39).
type processGroup struct {
	pid int
}

// pluginProcAttr puts the plugin in its own process group, and runs it as the
// named user, if there is one (spec 0223 D55).
func pluginProcAttr(as *RunAs) *syscall.SysProcAttr {
	attr := &syscall.SysProcAttr{Setpgid: true}
	if as != nil {
		attr.Credential = &syscall.Credential{Uid: as.UID, Gid: as.GID, Groups: as.Groups}
	}

	return attr
}

func startGroup(cmd *exec.Cmd) (processGroup, error) {
	return processGroup{pid: cmd.Process.Pid}, nil
}

// kill ends every process in the group.
func (g processGroup) kill() {
	_ = syscall.Kill(-g.pid, syscall.SIGKILL)
}

func (processGroup) close() error { return nil }
