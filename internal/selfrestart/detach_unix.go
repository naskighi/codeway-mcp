//go:build !windows

package selfrestart

import (
	"os/exec"
	"syscall"
)

// detach puts the child in its own session so it survives the parent and terminal hang-ups.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
