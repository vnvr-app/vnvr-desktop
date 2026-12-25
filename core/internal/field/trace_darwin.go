//go:build darwin

package field

// iOS and macOS let an app send ICMP echo requests on a datagram socket and
// read the routers' "time exceeded" answers on it.

import (
	"context"
	"encoding/binary"
	"math/rand/v2"
	"net"
	"net/netip"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

func NewProber(dst netip.Addr) (Prober, func(), error) {
	c, err := icmp.ListenPacket("udp4", "0.0.0.0")
	if err != nil {
		return nil, nil, err
	}
	id := rand.IntN(1 << 16)
	buf := make([]byte, 1500)
	probe := func(_ context.Context, ttl int) (netip.Addr, bool, error) {
		if err := c.IPv4PacketConn().SetTTL(ttl); err != nil {
			return netip.Addr{}, false, err
		}
		msg, err := (&icmp.Message{Type: ipv4.ICMPTypeEcho, Body: &icmp.Echo{ID: id, Seq: ttl, Data: []byte("vnvr")}}).Marshal(nil)
		if err != nil {
			return netip.Addr{}, false, err
		}
		if _, err := c.WriteTo(msg, &net.UDPAddr{IP: dst.AsSlice()}); err != nil {
			return netip.Addr{}, false, err
		}
		if err := c.SetReadDeadline(time.Now().Add(traceWait)); err != nil {
			return netip.Addr{}, false, err
		}
		for {
			n, peer, err := c.ReadFrom(buf)
			if err != nil {
				return netip.Addr{}, false, nil // silence
			}
			u, ok := peer.(*net.UDPAddr)
			if !ok {
				continue
			}
			from, ok := netip.AddrFromSlice(u.IP)
			if !ok {
				continue
			}
			if mine, reached := answers(buf[:n], id, ttl); mine {
				return from.Unmap(), reached, nil
			}
		}
	}
	return probe, func() { c.Close() }, nil
}

// answers says whether an ICMP message answers the echo request (id, seq),
// and whether it is the destination's own reply.
func answers(b []byte, id, seq int) (mine, reached bool) {
	m, err := icmp.ParseMessage(1, b)
	if err != nil {
		return false, false
	}
	switch body := m.Body.(type) {
	case *icmp.Echo:
		return m.Type == ipv4.ICMPTypeEchoReply && body.ID == id && body.Seq == seq, true
	case *icmp.TimeExceeded:
		return quotes(body.Data, id, seq), false
	case *icmp.DstUnreach:
		return quotes(body.Data, id, seq), false
	}
	return false, false
}

// quotes: an ICMP error carries the IP header of our packet and at least the
// first 8 bytes of the echo request.
func quotes(b []byte, id, seq int) bool {
	if len(b) < 1 {
		return false
	}
	h := int(b[0]&0x0f) * 4
	if h < 20 || len(b) < h+8 || b[h] != 8 {
		return false
	}
	return int(binary.BigEndian.Uint16(b[h+4:])) == id && int(binary.BigEndian.Uint16(b[h+6:])) == seq
}
