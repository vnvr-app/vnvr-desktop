//go:build windows

package stream

import (
	"os"
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

func configureCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

// Windows has no SIGTERM for console-less children; go2rtc keeps nothing
// on disk, so killing it is safe.
func interrupt(p *os.Process) error { return p.Kill() }
