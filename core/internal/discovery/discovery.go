// Package discovery finds cameras and recorders on the local network.
// Each protocol (onvif, sadp, dhip) implements Scanner in its own file or
// sub-package; Scan runs them on every suitable interface in parallel.
package discovery

import (
	"context"
	"net"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Scanner is one discovery protocol.
type Scanner interface {
	// Name is "onvif", "sadp", "dhip", "port" or "vnvr".
	Name() string
	// Scan probes one interface until ctx is done and sends what it finds.
	// It must not send credentials and must never probe outside the local
	// network: link-local multicast or broadcast on that interface, or (the
	// port check) a bare TCP connect to addresses of the interface's own
	// private subnet.
	Scan(ctx context.Context, iface net.Interface, out chan<- model.Found) error
}
