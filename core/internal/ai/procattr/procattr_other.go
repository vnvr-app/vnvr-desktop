//go:build !windows

// Package procattr hides the console window of child processes on Windows.
package procattr

import "os/exec"

// Hide does nothing outside Windows.
func Hide(*exec.Cmd) {}
