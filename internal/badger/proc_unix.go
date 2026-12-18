//go:build !windows

package badger

import (
	"os/exec"
	"syscall"
)

// configureProcess puts the Badger MCP child in its own process group so a
// timeout kills the whole tree (wrapper scripts, PyInstaller bootloaders, ...).
func configureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func killProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	_ = cmd.Process.Kill()
}
