//go:build !windows

package supervisor

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type processHandle struct {
	pgid int
}

func prepareCommand(command string, args []string, pathEnv string) (*exec.Cmd, error) {
	resolved := command
	if p, err := lookPathWithEnv(command, pathEnv); err == nil {
		resolved = p
	}
	cmd := exec.Command(resolved, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
	return cmd, nil
}

func augmentedPath(basePath string) string {
	seen := make(map[string]bool)
	var parts []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p != "" && !seen[p] {
			seen[p] = true
			parts = append(parts, p)
		}
	}
	for _, p := range strings.Split(basePath, string(os.PathListSeparator)) {
		add(p)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		add(filepath.Join(home, ".local", "bin"))
		add(filepath.Join(home, ".cargo", "bin"))
	}
	add("/usr/local/bin")
	return strings.Join(parts, string(os.PathListSeparator))
}

func lookPathWithEnv(command, pathEnv string) (string, error) {
	if p, err := exec.LookPath(command); err == nil {
		return p, nil
	}
	if pathEnv == "" || strings.ContainsRune(command, '/') {
		return "", exec.ErrNotFound
	}
	for _, dir := range strings.Split(pathEnv, string(os.PathListSeparator)) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		cand := filepath.Join(dir, command)
		if info, err := os.Stat(cand); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return cand, nil
		}
	}
	return "", exec.ErrNotFound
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
