//go:build !windows

package main

import (
	"fmt"
	"os"
)

// showError prints to stderr on non-Windows platforms.
func showError(title, message string) {
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, message)
}
