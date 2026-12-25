package discovery

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"sync"
	"syscall"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Probe timing: the first probe goes out at once and is repeated, since UDP
// on a busy Wi-Fi network drops packets. Devices answer within ~1 s.
var probeSchedule = []time.Duration{0, 700 * time.Millisecond, 1500 * time.Millisecond}

const maxDatagram = 64 << 10

// probeSpec describes one request/response discovery protocol.
type probeSpec struct {
	via string
	// dests are where probes go: link-local multicast groups and the
	// interface's own subnet broadcast address, nothing else.
	dests func(ipnet *net.IPNet) []*net.UDPAddr
	// payloads builds the probe datagrams; called once per send round so that
	// message IDs can change.
	payloads func() [][]byte
	// group, when set, is a multicast group:port where devices send their
	// answers (SADP, DHIP); we join it on the interface to hear them.
	group *net.UDPAddr
	// parse turns one datagram from src into a device, or ok=false.
	parse func(data []byte, src *net.UDPAddr) (model.Found, bool)
}

// ifaceIPv4 returns the first usable IPv4 address of iface, preferring one
// that is not link-local (169.254/16).
func ifaceIPv4(iface net.Interface) (*net.IPNet, error) {
	addrs, err := InterfaceAddrs(iface)
	if err != nil {
		return nil, err
	}
	return pickIPv4(addrs)
}

func pickIPv4(addrs []net.Addr) (*net.IPNet, error) {
	var fallback *net.IPNet
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip4 := ipn.IP.To4()
		if ip4 == nil || ip4.IsLoopback() {
			continue
		}
		n := &net.IPNet{IP: ip4, Mask: ipn.Mask}
		if len(n.Mask) == net.IPv6len {
			n.Mask = n.Mask[12:]
		}
		if !ip4.IsLinkLocalUnicast() {
			return n, nil
		}
		if fallback == nil {
			fallback = n
		}
	}
	if fallback != nil {
		return fallback, nil
	}
	return nil, errors.New("no IPv4 address")
}

// broadcastAddr is the directed broadcast address of ipnet (e.g. 192.168.1.255).
// The limited broadcast 255.255.255.255 is not used: macOS sends it out of the
// primary interface whatever socket it comes from.
func broadcastAddr(ipnet *net.IPNet) net.IP {
	ip := ipnet.IP.To4()
	mask := ipnet.Mask
	if ip == nil || len(mask) != net.IPv4len {
		return nil
	}
	out := make(net.IP, net.IPv4len)
	for i := range out {
		out[i] = ip[i] | ^mask[i]
	}
	return out
}

// listenSender opens a UDP socket bound to the interface's address with an
// ephemeral port, set up so multicast leaves through that interface only.
func listenSender(ctx context.Context, ip net.IP) (*net.UDPConn, error) {
	var a [4]byte
	copy(a[:], ip.To4())
	lc := net.ListenConfig{
		Control: func(_, _ string, c syscall.RawConn) error {
			var serr error
			if err := c.Control(func(fd uintptr) { serr = setMulticastOpts(fd, a) }); err != nil {
				return err
			}
			return serr
		},
	}
	pc, err := lc.ListenPacket(ctx, "udp4", net.JoinHostPort(ip.String(), "0"))
	if err != nil {
		return nil, err
	}
	return pc.(*net.UDPConn), nil
}

// runProbe runs spec on iface until ctx is done.
func runProbe(ctx context.Context, iface net.Interface, spec probeSpec, out chan<- model.Found) error {
	ipnet, err := ifaceIPv4(iface)
	if err != nil {
		return fmt.Errorf("%s on %s: %w", spec.via, iface.Name, err)
	}
	sender, err := listenSender(ctx, ipnet.IP)
	if err != nil {
		return fmt.Errorf("%s on %s: %w", spec.via, iface.Name, err)
	}
	conns := []*net.UDPConn{sender}
	if spec.group != nil {
		// net.ListenMulticastUDP sets SO_REUSEADDR (and SO_REUSEPORT on BSD),
		// binds the group port (the group address on Unix, the wildcard on
		// Windows) and joins the group on this interface only. If another
		// program holds the port without sharing, we still hear unicast
		// replies on the sender, so this is not fatal.
		if gc, gerr := net.ListenMulticastUDP("udp4", &iface, spec.group); gerr == nil {
			conns = append(conns, gc)
		}
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	for _, c := range conns {
		wg.Add(1)
		go func(c *net.UDPConn) {
			defer wg.Done()
			readLoop(ctx, c, ipnet.IP, iface.Name, spec, out)
		}(c)
	}
	go func() {
		<-ctx.Done()
		for _, c := range conns {
			c.Close()
		}
	}()

	dests := spec.dests(ipnet)
	var sendErr error
	sent := false
	start := time.Now()
	for _, at := range probeSchedule {
		if d := time.Until(start.Add(at)); d > 0 {
			t := time.NewTimer(d)
			select {
			case <-ctx.Done():
				t.Stop()
			case <-t.C:
			}
		}
		if ctx.Err() != nil {
			break
		}
		for _, p := range spec.payloads() {
			for _, d := range dests {
				if _, err := sender.WriteToUDP(p, d); err != nil {
					sendErr = err
				} else {
					sent = true
				}
			}
		}
	}
	<-ctx.Done()
	wg.Wait()
	if !sent && sendErr != nil {
		return fmt.Errorf("%s on %s: %w", spec.via, iface.Name, sendErr)
	}
	return nil
}

func readLoop(ctx context.Context, c *net.UDPConn, self net.IP, ifname string, spec probeSpec, out chan<- model.Found) {
	buf := make([]byte, maxDatagram)
	for {
		n, src, err := c.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			// Windows reports ICMP port unreachable from an earlier send as
			// a read error (WSAECONNRESET) on UDP sockets: keep reading.
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		if src == nil || src.IP.Equal(self) {
			continue
		}
		f, ok := spec.parse(buf[:n], src)
		if !ok {
			continue
		}
		f.Via = spec.via
		f.Interface = ifname
		select {
		case out <- f:
		case <-ctx.Done():
			return
		}
	}
}

// newUUID returns a random RFC 4122 version 4 UUID string.
func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// normMAC returns mac as lower-case colon-separated, or "" if it is not a
// 6-byte MAC address.
func normMAC(s string) string {
	hw, err := net.ParseMAC(s)
	if err != nil || len(hw) != 6 {
		return ""
	}
	for _, b := range hw {
		if b != 0 {
			return hw.String()
		}
	}
	return ""
}
