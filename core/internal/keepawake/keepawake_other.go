//go:build !darwin && !windows

package keepawake

import (
	"os/exec"
)

// Linux and others: systemd-inhibit blocks idle sleep and suspend while its
// child runs, when systemd is there; otherwise nothing is held.
type inhibit struct{ cmd *exec.Cmd }

func newSystem() holder { return &inhibit{} }

func (i *inhibit) acquire() error {
	p, err := exec.LookPath("systemd-inhibit")
	if err != nil {
		return nil // nothing to hold with; not an error
	}
	cmd := exec.Command(p, "--what=idle:sleep", "--who=VNVR", "--why=Recording cameras", "--mode=block", "sleep", "infinity")
	if err := cmd.Start(); err != nil {
		return err
	}
	i.cmd = cmd
	go func() { _ = cmd.Wait() }()
	return nil
}

func (i *inhibit) release() {
	if i.cmd != nil && i.cmd.Process != nil {
		_ = i.cmd.Process.Kill()
	}
	i.cmd = nil
}
