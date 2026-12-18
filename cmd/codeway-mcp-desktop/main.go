// Command codeway-mcp-desktop is the GUI entry point (no console window on Windows).
// It always starts in desktop mode: system tray icon + admin UI window.
package main

import (
	"os"

	"github.com/naskighi/codeway-mcp/internal/cli"
	"github.com/spf13/cobra"
)

func main() {
	// Disable Cobra's Windows Explorer mousetrap in the GUI executable.
	cobra.MousetrapHelpText = ""

	// Double-click (no args) => run the desktop command.
	if len(os.Args) == 1 {
		os.Args = append(os.Args, "desktop")
	}

	if err := cli.NewRootCmd().Execute(); err != nil {
		// No console in the GUI build, so surface the error in a dialog.
		showError("CodewayMCP - Desktop", err.Error())
		os.Exit(1)
	}
}
