//go:build windows

package desktop

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"fyne.io/systray"
	"github.com/naskighi/codeway-mcp/internal/i18n"
)

var (
	user32           = syscall.NewLazyDLL("user32.dll")
	procEnumWindows  = user32.NewProc("EnumWindows")
	procGetWindowTextW = user32.NewProc("GetWindowTextW")
	procIsWindowVisible = user32.NewProc("IsWindowVisible")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procShowWindow   = user32.NewProc("ShowWindow")
)

const swRestore = 9

// findWindowByTitle returns the HWND of the first visible window whose title
// contains the given substring (case-insensitive), or 0 if not found.
func findWindowByTitle(substr string) uintptr {
	substr = strings.ToLower(substr)
	var found uintptr
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1 // continue
		}
		buf := make([]uint16, 256)
		procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		title := strings.ToLower(syscall.UTF16ToString(buf))
		if strings.Contains(title, substr) {
			found = hwnd
			return 0 // stop
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
	return found
}

// focusWindow brings an existing window to the foreground.
func focusWindow(hwnd uintptr) {
	procShowWindow.Call(hwnd, swRestore)
	procSetForegroundWindow.Call(hwnd)
}

// OpenAppWindow opens the CodewayMCP Desktop UI in a chromeless native app
// window (Edge/Chrome --app) or falls back to the default browser.
// If a window with the app title is already open it brings it to focus instead.
func OpenAppWindow(url string) error {
	const windowTitle = "codewaymcp"
	if hwnd := findWindowByTitle(windowTitle); hwnd != 0 {
		focusWindow(hwnd)
		return nil
	}
	return openNewAppWindow(url)
}

func openNewAppWindow(url string) error {
	candidates := []string{}
	if p, err := exec.LookPath("msedge.exe"); err == nil {
		candidates = append(candidates, p)
	}
	for _, envName := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
		if base := os.Getenv(envName); base != "" {
			p := filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe")
			if _, err := os.Stat(p); err == nil {
				candidates = append(candidates, p)
			}
		}
	}
	for _, bin := range candidates {
		cmd := exec.Command(bin, "--app="+url, "--window-size=1340,860")
		if err := cmd.Start(); err == nil {
			return nil
		}
	}
	return OpenBrowser(url)
}

// OpenBrowser opens the URL in the user's default web browser.
func OpenBrowser(url string) error {
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

// tray callbacks
var (
	trayCtx           context.Context
	trayOnOpen        func()
	trayOnOpenBrowser func()
	trayOnRestart     func()
	trayOnQuit        func()
)

// RunTray creates a native Windows System Tray icon and blocks until ctx is
// cancelled or the user selects Quit.
func RunTray(ctx context.Context, onOpen, onOpenBrowser, onRestart, onQuit func()) error {
	trayCtx = ctx
	trayOnOpen = onOpen
	trayOnOpenBrowser = onOpenBrowser
	trayOnRestart = onRestart
	trayOnQuit = onQuit

	go func() {
		<-ctx.Done()
		systray.Quit()
	}()

	systray.Run(onReady, onExit)
	return nil
}

func onReady() {
	systray.SetIcon(iconBytes)
	systray.SetTitle("CodewayMCP")
	systray.SetTooltip(i18n.T("tray.tooltip"))
	var tapMu sync.Mutex
	var lastTap time.Time
	systray.SetOnTapped(func() {
		tapMu.Lock()
		now := time.Now()
		isDouble := !lastTap.IsZero() && now.Sub(lastTap) <= 500*time.Millisecond
		if isDouble {
			lastTap = time.Time{}
		} else {
			lastTap = now
		}
		tapMu.Unlock()
		if isDouble && trayOnOpen != nil {
			trayOnOpen()
		}
	})

	mOpen := systray.AddMenuItem(i18n.T("tray.open"), i18n.T("tray.open_tip"))
	mBrowser := systray.AddMenuItem(i18n.T("tray.open_browser"), i18n.T("tray.open_browser_tip"))
	mRestart := systray.AddMenuItem(i18n.T("common.refresh"), i18n.T("common.refresh"))
	systray.AddSeparator()
	mQuit := systray.AddMenuItem(i18n.T("tray.quit"), i18n.T("tray.quit_tip"))

	go func() {
		for {
			select {
			case <-mOpen.ClickedCh:
				if trayOnOpen != nil {
					trayOnOpen()
				}
			case <-mBrowser.ClickedCh:
				if trayOnOpenBrowser != nil {
					trayOnOpenBrowser()
				}
			case <-mRestart.ClickedCh:
				if trayOnRestart != nil {
					trayOnRestart()
				}
			case <-mQuit.ClickedCh:
				if trayOnQuit != nil {
					trayOnQuit()
				}
				systray.Quit()
				return
			case <-trayCtx.Done():
				return
			}
		}
	}()
}

func onExit() {}
