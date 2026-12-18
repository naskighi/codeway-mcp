//go:build !windows

package desktop

import (
	"context"
	"os/exec"
	"runtime"
)

// OpenAppWindow opens the web UI URL in the default desktop browser.
func OpenAppWindow(url string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", url).Start()
	}
	return exec.Command("xdg-open", url).Start()
}

// OpenBrowser opens the web UI URL in the default desktop browser.
func OpenBrowser(url string) error {
	return OpenAppWindow(url)
}

// RunTray blocks until ctx is cancelled on non-Windows platforms.
func RunTray(ctx context.Context, _, _, _, _ func()) error {
	<-ctx.Done()
	return nil
}
