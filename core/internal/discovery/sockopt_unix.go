//go:build unix

package discovery

import "syscall"

// setMulticastOpts makes multicast sent from fd leave through the interface
// that owns ip, with TTL 1 (never routed) and no loopback to our own sockets.
func setMulticastOpts(fd uintptr, ip [4]byte) error {
	s := int(fd)
	if err := syscall.SetsockoptInet4Addr(s, syscall.IPPROTO_IP, syscall.IP_MULTICAST_IF, ip); err != nil {
		return err
	}
	// Darwin takes IP_MULTICAST_TTL/LOOP as a single byte; Linux accepts an int
	// or a byte. Use a byte so both work.
	if err := syscall.SetsockoptByte(s, syscall.IPPROTO_IP, syscall.IP_MULTICAST_TTL, 1); err != nil {
		return err
	}
	return syscall.SetsockoptByte(s, syscall.IPPROTO_IP, syscall.IP_MULTICAST_LOOP, 0)
}
