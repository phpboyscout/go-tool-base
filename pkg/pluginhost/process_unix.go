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

func pluginProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true}
}

func startGroup(cmd *exec.Cmd) (processGroup, error) {
	return processGroup{pid: cmd.Process.Pid}, nil
}

// kill ends every process in the group.
func (g processGroup) kill() {
	_ = syscall.Kill(-g.pid, syscall.SIGKILL)
}

func (processGroup) close() error { return nil }
