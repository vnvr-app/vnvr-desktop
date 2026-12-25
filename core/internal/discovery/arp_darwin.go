//go:build darwin || freebsd || netbsd || openbsd || dragonfly

package discovery

import (
	"net"
	"syscall"

	"golang.org/x/net/route"
)

// arpTable reads the kernel's neighbour cache (IPv4 → MAC) through the
// routing socket: the entries with RTF_LLINFO. Read only; nothing is sent.
// On macOS the entries are only visible to a program that has Local Network
// access (a go test binary sees none; the app and a binary run from a
// terminal do).
func arpTable() (map[string]string, error) {
	b, err := route.FetchRIB(syscall.AF_INET, route.RIBType(syscall.NET_RT_FLAGS), syscall.RTF_LLINFO)
	if err != nil {
		return nil, err
	}
	msgs, err := route.ParseRIB(route.RIBTypeRoute, b)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, m := range msgs {
		rm, ok := m.(*route.RouteMessage)
		if !ok || len(rm.Addrs) <= syscall.RTAX_GATEWAY {
			continue
		}
		dst, ok := rm.Addrs[syscall.RTAX_DST].(*route.Inet4Addr)
		if !ok {
			continue
		}
		la, ok := rm.Addrs[syscall.RTAX_GATEWAY].(*route.LinkAddr)
		if !ok || len(la.Addr) != 6 {
			continue // incomplete entry
		}
		if mac := normMAC(net.HardwareAddr(la.Addr).String()); mac != "" && mac != "ff:ff:ff:ff:ff:ff" {
			out[net.IP(dst.IP[:]).String()] = mac
		}
	}
	return out, nil
}
