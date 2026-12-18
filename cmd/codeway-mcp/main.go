// Command codeway-mcp is the CLI entry point (console application).
// For the GUI/tray version see cmd/codeway-mcp-desktop.
package main

import (
	"fmt"
	"os"

	"github.com/naskighi/codeway-mcp/internal/cli"
)

func main() {
	if err := cli.NewRootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
