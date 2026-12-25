package keepawake

import (
	"os"
	"os/exec"
	"strconv"
)

// macOS: caffeinate holds a power assertion against idle sleep (-i) and
// system sleep on mains power (-s) until it is stopped, or until this
// process exits (-w), so a crash never leaves the Mac awake for good.
type caffeinate struct{ cmd *exec.Cmd }

func newSystem() holder { return &caffeinate{} }

func (c *caffeinate) acquire() error {
	cmd := exec.Command("/usr/bin/caffeinate", "-i", "-s", "-w", strconv.Itoa(os.Getpid()))
	if err := cmd.Start(); err != nil {
		return err
	}
	c.cmd = cmd
	go func() { _ = cmd.Wait() }()
	return nil
}

func (c *caffeinate) release() {
	if c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	c.cmd = nil
}
