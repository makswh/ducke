//go:build !windows

package scrapers

import (
	"os/exec"
	"syscall"
	"time"
)

func configureCmdProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
}

func killProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if err := syscall.Kill(-pid, syscall.SIGTERM); err == nil {
		time.Sleep(3 * time.Second)
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
}
