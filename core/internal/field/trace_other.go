//go:build !darwin

package field

import "net/netip"

// Android (Linux) gives the routers' answers to a datagram socket only through
// its error queue, which is not read here.
func NewProber(netip.Addr) (Prober, func(), error) { return nil, nil, ErrTraceUnsupported }
