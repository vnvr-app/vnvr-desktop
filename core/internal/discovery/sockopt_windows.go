//go:build windows

package discovery

import "syscall"

// setMulticastOpts makes multicast sent from fd leave through the interface
// that owns ip, with TTL 1 (never routed) and no loopback to our own sockets.
// Winsock takes these options as a DWORD (TTL, LOOP) and an in_addr (IF).
func setMulticastOpts(fd uintptr, ip [4]byte) error {
	h := syscall.Handle(fd)
	if err := syscall.SetsockoptInet4Addr(h, syscall.IPPROTO_IP, syscall.IP_MULTICAST_IF, ip); err != nil {
		return err
	}
	if err := syscall.SetsockoptInt(h, syscall.IPPROTO_IP, syscall.IP_MULTICAST_TTL, 1); err != nil {
		return err
	}
	return syscall.SetsockoptInt(h, syscall.IPPROTO_IP, syscall.IP_MULTICAST_LOOP, 0)
}
