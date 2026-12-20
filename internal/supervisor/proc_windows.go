//go:build windows

package supervisor

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

var (
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW         = kernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject  = kernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject = kernel32.NewProc("AssignProcessToJobObject")
	procTerminateJobObject       = kernel32.NewProc("TerminateJobObject")
)

const (
	jobObjectExtendedLimitInformation = 9
	jobObjectLimitKillOnJobClose      = 0x00002000
)

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type jobObjectBasicLimitInformation struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type jobObjectExtendedLimitInformationStruct struct {
	BasicLimitInformation jobObjectBasicLimitInformation
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

type processHandle struct {
	job syscall.Handle
}

var windowsShellCmds = map[string]bool{
	"npx": true, "npm": true, "yarn": true, "pnpm": true,
	"pip": true, "pip3": true, "uvx": true, "uv": true,
}

func prepareCommand(command string, args []string, pathEnv string) (*exec.Cmd, error) {
	base := strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(filepath.Base(command), ".cmd"), ".exe"))
	var cmd *exec.Cmd
	useShell := windowsShellCmds[base]
	resolvedCmd := command
	if resolved, err := lookPathWithEnv(command, pathEnv); err == nil {
		resolvedCmd = resolved
		if useShell && strings.EqualFold(filepath.Ext(resolved), ".exe") {
			// Prefer native .exe directly when available (e.g. uv.exe, uvx.exe, pip.exe) to avoid cmd.exe.
			useShell = false
		}
	}
	if useShell {
		if err := validateWindowsShellToken(command); err != nil {
			return nil, fmt.Errorf("unsafe command for cmd.exe wrapper: %w", err)
		}
		for i, a := range args {
			if err := validateWindowsShellToken(a); err != nil {
				return nil, fmt.Errorf("unsafe argument[%d] for cmd.exe wrapper: %w", i, err)
			}
		}
		fullArgs := append([]string{"/c", command}, args...)
		cmd = exec.Command("cmd.exe", fullArgs...)
	} else {
		cmd = exec.Command(resolvedCmd, args...)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
	}
	return cmd, nil
}

// augmentedPath merges the current process PATH with fresh HKLM/HKCU Windows registry PATH entries
// and common runtime directories (nvm4w, uv, cargo) so Desktop apps launched at login still find node/npx/uvx.
func augmentedPath(basePath string) string {
	seen := make(map[string]bool)
	var parts []string
	addParts := func(raw string) {
		for _, p := range strings.Split(raw, string(os.PathListSeparator)) {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			p = expandWindowsPercEnv(p)
			norm := strings.ToLower(filepath.Clean(p))
			if !seen[norm] {
				seen[norm] = true
				parts = append(parts, p)
			}
		}
	}

	addParts(basePath)
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`, registry.QUERY_VALUE); err == nil {
		if v, _, err := k.GetStringValue("Path"); err == nil {
			addParts(v)
		}
		_ = k.Close()
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE); err == nil {
		if v, _, err := k.GetStringValue("Path"); err == nil {
			addParts(v)
		}
		_ = k.Close()
	}

	var extra []string
	if nvm := strings.TrimSpace(os.Getenv("NVM_SYMLINK")); nvm != "" {
		extra = append(extra, nvm)
	}
	extra = append(extra, `C:\nvm4w\nodejs`)
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		extra = append(extra, filepath.Join(home, ".local", "bin"), filepath.Join(home, ".cargo", "bin"))
	}
	for _, dir := range extra {
		norm := strings.ToLower(filepath.Clean(dir))
		if seen[norm] {
			continue
		}
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			seen[norm] = true
			parts = append(parts, dir)
		}
	}
	return strings.Join(parts, string(os.PathListSeparator))
}

func expandWindowsPercEnv(s string) string {
	for {
		start := strings.IndexByte(s, '%')
		if start < 0 {
			return s
		}
		end := strings.IndexByte(s[start+1:], '%')
		if end < 0 {
			return s
		}
		key := s[start+1 : start+1+end]
		if key == "" {
			return s
		}
		val := os.Getenv(key)
		s = s[:start] + val + s[start+1+end+1:]
	}
}

func lookPathWithEnv(command, pathEnv string) (string, error) {
	if p, err := exec.LookPath(command); err == nil {
		return p, nil
	}
	if pathEnv == "" || strings.ContainsAny(command, `/\`) {
		return "", exec.ErrNotFound
	}
	exts := []string{""}
	if filepath.Ext(command) == "" {
		if pe := os.Getenv("PATHEXT"); pe != "" {
			exts = strings.Split(pe, ";")
		} else {
			exts = []string{".COM", ".EXE", ".BAT", ".CMD"}
		}
	}
	for _, dir := range strings.Split(pathEnv, string(os.PathListSeparator)) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		for _, ext := range exts {
			cand := filepath.Join(dir, command+ext)
			if info, err := os.Stat(cand); err == nil && !info.IsDir() {
				return cand, nil
			}
		}
	}
	return "", exec.ErrNotFound
}

func validateWindowsShellToken(s string) error {
	if strings.ContainsAny(s, "&|><^%\r\n\x00") {
		return fmt.Errorf("contains disallowed shell metacharacter")
	}
	return nil
}

func attachProcessGroup(cmd *exec.Cmd) (*processHandle, error) {
	if cmd.Process == nil {
		return nil, nil
	}
	h, _, err := procCreateJobObjectW.Call(0, 0)
	if h == 0 {
		return nil, err
	}
	job := syscall.Handle(h)

	info := jobObjectExtendedLimitInformationStruct{}
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose
	_, _, _ = procSetInformationJobObject.Call(
		uintptr(job),
		uintptr(jobObjectExtendedLimitInformation),
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
	)

	const processAllAccess = 0x001F0FFF
	procH, openErr := syscall.OpenProcess(processAllAccess, false, uint32(cmd.Process.Pid))
	if openErr == nil {
		_, _, _ = procAssignProcessToJobObject.Call(uintptr(job), uintptr(procH))
		_ = syscall.CloseHandle(procH)
	}
	return &processHandle{job: job}, nil
}

func terminateProcessGroup(cmd *exec.Cmd, handle *processHandle) {
	if handle != nil && handle.job != 0 {
		_, _, _ = procTerminateJobObject.Call(uintptr(handle.job), 1)
		_ = syscall.CloseHandle(handle.job)
		handle.job = 0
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
	h, err := syscall.OpenProcess(0x1000, false, uint32(pid)) // PROCESS_QUERY_LIMITED_INFORMATION
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == 259 // STILL_ACTIVE
}
