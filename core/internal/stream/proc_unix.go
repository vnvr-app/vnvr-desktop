//go:build !windows

package stream

import (
	"os"
	"os/exec"
	"syscall"
)

func configureCmd(cmd *exec.Cmd) {
	// Own process group: a Ctrl-C in a dev terminal reaches vnvr-core, which
	// then stops go2rtc in order.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func interrupt(p *os.Process) error { return p.Signal(syscall.SIGTERM) }
