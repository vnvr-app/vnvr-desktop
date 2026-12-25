package devtools

import (
	"errors"
	"net"
	"net/netip"
	"syscall"
	"time"
)

// LocalNets lists this machine's IPv4 networks.
func LocalNets() []netip.Prefix {
	var out []netip.Prefix
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, ad := range addrs {
			if n, ok := ad.(*net.IPNet); ok {
				if ip, ok := netip.AddrFromSlice(n.IP.To4()); ok && n.IP.To4() != nil {
					ones, _ := n.Mask.Size()
					out = append(out, netip.PrefixFrom(ip, ones).Masked())
				}
			}
		}
	}
	return out
}

// AddressInUse reports whether a host answers at addr: a TCP connect to a
// common camera port that succeeds or is refused means something is there.
// Silence (a timeout) means probably free. No ICMP: it needs privileges.
func AddressInUse(addr string) bool {
	ports := []string{"80", "554", "443", "8000", "37777"}
	ch := make(chan bool, len(ports))
	for _, p := range ports {
		go func(p string) {
			c, err := net.DialTimeout("tcp", net.JoinHostPort(addr, p), 700*time.Millisecond)
			if err == nil {
				c.Close()
				ch <- true
				return
			}
			ch <- errors.Is(err, syscall.ECONNREFUSED)
		}(p)
	}
	used := false
	for range ports {
		used = <-ch || used
	}
	return used
}
