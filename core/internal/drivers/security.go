package drivers

import (
	"context"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// SecurityReport is what a driver reads from a device for the security check. It holds facts only; package security turns them
// into findings. A nil field means the device does not have it or did not
// say.
type SecurityReport struct {
	// P2P is the vendor's P2P/cloud service (Easy4IP, Hik-Connect/EZVIZ).
	P2P *Toggle
	// UPnP is the device asking the router to open ports.
	UPnP *UPnPState
	// Firmware is the version string with its build date, as the vendor
	// prints it ("V5.5.0 build 170725", "4.001.0000000.4.R,build:2021-03-10").
	Firmware string
	// DeviceType is "ipc", "nvr", "dvr" or "" when unknown.
	DeviceType string
}

// Toggle is an on/off service of the device.
type Toggle struct {
	// Service is the vendor's name for it, shown to the user ("Easy4IP").
	Service string
	Enabled bool
}

// UPnPState is the device's UPnP port mapping.
type UPnPState struct {
	Enabled bool
	// Mappings are the ports the device asks the router to forward.
	Mappings []PortMapping
}

// PortMapping is one port the device maps on the router through UPnP.
type PortMapping struct {
	Service  string // "HTTP", "RTSP", "TCP" (the device's service port), …
	Protocol string // "TCP" or "UDP"
	Internal int
	External int
	// Active is true when the device says the router accepted the mapping;
	// false when it did not say or it failed.
	Active bool
}

// SecurityAuditor is the optional capability to read the security facts of a
// device. It only reads: no setting changes, no login with other passwords.
type SecurityAuditor interface {
	Security(ctx context.Context, t Target) (*SecurityReport, error)
}

// SecurityFixer is the optional capability to change a security setting. The
// core calls it only when the user clicked the fix and confirmed it. It
// returns ErrUnsupported for an action the device does not have.
type SecurityFixer interface {
	SecurityFix(ctx context.Context, t Target, action model.SecurityAction) error
}
