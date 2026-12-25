// Package devtools configures a camera or recorder by address and login,
// whether or not it is added to VNVR: the checks, password change, network
// write and follow-up that the desktop (devices.config.*, discovery.network.set,
// the Tools page) and the mobile core (DeviceTool) share.
//
// Nothing here keeps state, stores credentials or writes the audit log: the
// caller does that around these calls.
package devtools

import (
	"context"
	"errors"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Invalid is a problem with the request, worded as an English key for the
// UI's t().
type Invalid struct{ Message string }

func (e *Invalid) Error() string { return e.Message }

func invalid(msg string) error { return &Invalid{Message: msg} }

var (
	// ErrOtherDevice: the device at the address has another MAC than the
	// one scanned (several factory-new cameras on one default address).
	ErrOtherDevice error = &Invalid{Message: "Another device answers at this address. Connect the new cameras one at a time, or give them addresses from the vendor tool."}
	// ErrNotAccepted: the device took a password change but does not log
	// in with the new password yet. Keep the old one.
	ErrNotAccepted = errors.New("device does not accept the new password yet")
)

// Gone reports an error a device gives when it drops the connection while
// moving to a new address or restarting: the change may well have worked.
func Gone(err error) bool {
	return errors.Is(err, drivers.ErrUnreachable) || errors.Is(err, context.DeadlineExceeded)
}

// Caps says which sections and actions a driver offers.
type Caps struct {
	Network      bool `json:"network"`
	Ports        bool `json:"ports"`
	Name         bool `json:"name"`
	ChannelTitle bool `json:"channelTitle"`
	Time         bool `json:"time"`
	Encoding     bool `json:"encoding"`
	Password     bool `json:"password"`
	Reboot       bool `json:"reboot"`
}

// CapsOf lists what drv can configure.
func CapsOf(drv drivers.Driver) Caps {
	_, net := drv.(drivers.NetworkConfigurer)
	_, ports := drv.(drivers.PortConfigurer)
	_, name := drv.(drivers.NameConfigurer)
	_, title := drv.(drivers.ChannelTitler)
	_, tm := drv.(drivers.TimeConfigurer)
	_, enc := drv.(drivers.Encoder)
	_, pw := drv.(drivers.PasswordChanger)
	_, rb := drv.(drivers.Rebooter)
	return Caps{Network: net, Ports: ports, Name: name, ChannelTitle: title, Time: tm, Encoding: enc, Password: pw, Reboot: rb}
}

// Timing sets how long one request to the device may take and how often a
// device is tried again while it changes.
type Timing struct {
	Probe time.Duration // one request; default 8 s
	Every time.Duration // between tries; default 3 s
}

func (t Timing) probe() time.Duration {
	if t.Probe > 0 {
		return t.Probe
	}
	return 8 * time.Second
}

func (t Timing) every() time.Duration {
	if t.Every > 0 {
		return t.Every
	}
	return 3 * time.Second
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// Detect logs in with each candidate driver in turn and returns the first
// that answers. A wrong login or a locked account stops the search: the
// other drivers would fail the same way and count more failed logins.
func Detect(ctx context.Context, t drivers.Target, candidates []drivers.Driver, tm Timing) (drivers.Driver, *model.DeviceInfo, error) {
	var best error
	for _, drv := range candidates {
		pctx, cancel := context.WithTimeout(ctx, tm.probe())
		info, err := drv.Probe(pctx, t)
		cancel()
		if err == nil {
			return drv, info, nil
		}
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if best == nil || rank(err) > rank(best) {
			best = err
		}
		if errors.Is(err, drivers.ErrAuth) || errors.Is(err, drivers.ErrLocked) {
			break
		}
	}
	if best == nil {
		return nil, nil, drivers.ErrUnsupported
	}
	return nil, nil, best
}

// rank orders probe errors by how much they tell the user.
func rank(err error) int {
	switch {
	case errors.Is(err, drivers.ErrAuth), errors.Is(err, drivers.ErrLocked):
		return 3
	case errors.Is(err, drivers.ErrUnsupported):
		return 0
	case Gone(err):
		return 1
	}
	return 2
}

// ChangePassword changes the password of the account in t, then logs in
// with the new one (three tries) to make sure the device took it. It
// returns ErrNotAccepted when the device answered the change but still
// refuses the new password; the caller keeps the old one.
func ChangePassword(ctx context.Context, drv drivers.Driver, t drivers.Target, pw string, tm Timing) error {
	pc, ok := drv.(drivers.PasswordChanger)
	if !ok {
		return drivers.ErrUnsupported
	}
	if msg := PasswordProblem(pw, t.Creds.Username); msg != "" {
		return invalid(msg)
	}
	if pw == t.Creds.Password {
		return invalid("The new password is the same as the current one.")
	}
	cctx, cancel := context.WithTimeout(ctx, 2*tm.probe())
	err := pc.ChangePassword(cctx, t, pw)
	cancel()
	if err != nil {
		return err
	}
	t2 := t
	t2.Creds.Password = pw
	for i := 0; i < 3; i++ {
		if i > 0 {
			if err := sleep(ctx, tm.every()); err != nil {
				return err
			}
		}
		pctx, cancel := context.WithTimeout(ctx, tm.probe())
		_, err := drv.Probe(pctx, t2)
		cancel()
		if err == nil {
			return nil
		}
	}
	return ErrNotAccepted
}

// ReadNetwork reads the device's network configuration. With wantMAC (the
// MAC a scan reported) it refuses a device with another MAC.
func ReadNetwork(ctx context.Context, nc drivers.NetworkConfigurer, t drivers.Target, wantMAC string, tm Timing) (drivers.NetConfig, error) {
	rctx, cancel := context.WithTimeout(ctx, tm.probe())
	old, err := nc.Network(rctx, t)
	cancel()
	if err != nil {
		return old, err
	}
	if OtherMAC(old.MAC, wantMAC) {
		return old, ErrOtherDevice
	}
	return old, nil
}

// ApplyNetwork writes n. A device that drops the connection while it moves
// has most likely taken the change, so that is not an error: Follow tells.
func ApplyNetwork(ctx context.Context, nc drivers.NetworkConfigurer, t drivers.Target, n drivers.NetConfig, tm Timing) error {
	actx, cancel := context.WithTimeout(ctx, 2*tm.probe())
	err := nc.SetNetwork(actx, t, n)
	cancel()
	if err != nil && !Gone(err) {
		return err
	}
	return nil
}
