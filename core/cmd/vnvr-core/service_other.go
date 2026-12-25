//go:build !windows

package main

import (
	"fmt"
	"os"
)

// serviceCommand exists only on Windows; on macOS the desktop app starts
// vnvr-core itself.
func serviceCommand([]string) int {
	fmt.Fprintln(os.Stderr, "vnvr-core service: only available on Windows")
	return 2
}
