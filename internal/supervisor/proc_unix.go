//go:build !windows

package supervisor

import (
	"os/exec"
	"syscall"
	"time"
)

type processHandle struct {
	pgid int
}

func prepareCommand(command string, args []string) (*exec.Cmd, error) {
	cmd := exec.Command(command, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
	return cmd, nil
}

func attachProcessGroup(cmd *exec.Cmd) (*processHandle, error) {
	if cmd.Process == nil {
		return nil, nil
	}
	return &processHandle{pgid: cmd.Process.Pid}, nil
}

func terminateProcessGroup(cmd *exec.Cmd, handle *processHandle) {
	if handle != nil && handle.pgid > 0 {
		_ = syscall.Kill(-handle.pgid, syscall.SIGTERM)
		time.Sleep(150 * time.Millisecond)
		_ = syscall.Kill(-handle.pgid, syscall.SIGKILL)
		return
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	return syscall.Kill(pid, 0) == nil
}
