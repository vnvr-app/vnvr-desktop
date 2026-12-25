//go:build windows

// Package procattr hides the console window of child processes on Windows.
package procattr

import (
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

// Hide starts cmd without a console window.
func Hide(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
