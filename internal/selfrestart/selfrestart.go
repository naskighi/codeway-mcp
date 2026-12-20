// Package selfrestart restarts the running codeway-mcp process so that a freshly installed
// binary (auto-update) takes effect, without the user closing and reopening the app by hand.
//
// Strategy ("respawn"): start a detached copy of the same executable and arguments, then let the
// current process shut down. The copy is told which ports the old process used and waits until
// they are free before binding them (WaitIfRestarted).
//
// When a supervisor already restarts the process (Docker, systemd) the mode is "exit": the process
// only exits and the supervisor starts the new binary.
package selfrestart

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	// EnvPorts carries the comma-separated ports the previous process held. Set by Respawn,
	// consumed (and removed) by WaitIfRestarted in the new process.
	EnvPorts = "CODEWAY_RESTART_PORTS"
	// EnvMode forces the restart mode: "exit" or "respawn".
	EnvMode = "CODEWAY_RESTART_MODE"

	ModeRespawn = "respawn"
	ModeExit    = "exit"

	waitTimeout = 30 * time.Second
)

// Mode returns how a restart must be performed in this environment.
func Mode() string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(EnvMode))) {
	case ModeExit:
		return ModeExit
	case ModeRespawn:
		return ModeRespawn
	}
	// A container or a systemd unit is restarted by its supervisor; a detached child would be
	// killed together with the old process group or leave the container without PID 1.
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return ModeExit
	}
	if os.Getenv("INVOCATION_ID") != "" {
		return ModeExit
	}
	return ModeRespawn
}

// ExecutablePath returns the path to start again. On Windows the auto-updater renames the running
// executable to "<name>.old" and writes the new one at the original path, so that suffix is dropped.
func ExecutablePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(exe, ".old"), nil
}

// Args returns the arguments for the new process. For the desktop command it adds --no-open so the
// restart does not open a second window (the open UI reconnects by itself).
func Args(args []string) []string {
	out := append([]string(nil), args...)
	isDesktop := false
	hasNoOpen := false
	for _, a := range out {
		if a == "desktop" {
			isDesktop = true
		}
		if a == "--no-open" || strings.HasPrefix(a, "--no-open=") {
			hasNoOpen = true
		}
	}
	if isDesktop && !hasNoOpen {
		out = append(out, "--no-open")
	}
	return out
}

// Respawn starts a detached copy of the current executable. The copy waits for the given ports to be
// released by this process before it binds them.
func Respawn(ports ...int) error {
	exe, err := ExecutablePath()
	if err != nil {
		return fmt.Errorf("localizar executável: %w", err)
	}
	if _, err := os.Stat(exe); err != nil {
		return fmt.Errorf("executável %q indisponível: %w", exe, err)
	}
	return spawn(exe, Args(os.Args[1:]), append(os.Environ(), EnvPorts+"="+joinPorts(ports)))
}

func spawn(exe string, args, env []string) error {
	cmd := exec.Command(exe, args...)
	cmd.Env = env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("iniciar nova instância: %w", err)
	}
	// Do not wait for the child: it must outlive this process.
	return cmd.Process.Release()
}

// WaitIfRestarted blocks until the ports of the previous process are free. It is a no-op when this
// process was not started by Respawn. The variable is removed so child processes do not inherit it.
func WaitIfRestarted() {
	raw := os.Getenv(EnvPorts)
	if raw == "" {
		return
	}
	_ = os.Unsetenv(EnvPorts)
	deadline := time.Now().Add(waitTimeout)
	for _, p := range parsePorts(raw) {
		for !portFree(p) && time.Now().Before(deadline) {
			time.Sleep(150 * time.Millisecond)
		}
	}
}

func portFree(port int) bool {
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return false
	}
	_ = l.Close()
	return true
}

func joinPorts(ports []int) string {
	s := make([]string, 0, len(ports))
	for _, p := range ports {
		if p > 0 {
			s = append(s, strconv.Itoa(p))
		}
	}
	return strings.Join(s, ",")
}

func parsePorts(raw string) []int {
	var out []int
	for _, part := range strings.Split(raw, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(part)); err == nil && n > 0 && n < 65536 {
			out = append(out, n)
		}
	}
	return out
}
