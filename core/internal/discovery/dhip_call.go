package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

// ErrNoReply is returned by DHIPCall when no device answered in time.
var ErrNoReply = errors.New("discovery: no reply from the device")

// DHIPCall sends one DHIP request to the device with mac and returns the
// first reply body that match accepts. It is how Dahua devices are set up
// before they have an account (DevInit): the
// request goes to the DHIP group and the subnet broadcast on every LAN
// interface, and straight to host when host is on that subnet, because a
// factory-default device may sit outside our subnet (192.168.1.108). It is
// sent again every 700 ms until a reply or ctx ends; give ctx a deadline.
func DHIPCall(ctx context.Context, host, mac string, body []byte, match func(body []byte) bool) ([]byte, error) {
	mac = normMAC(mac)
	if mac == "" {
		return nil, errors.New("discovery: DHIP call needs the device MAC")
	}
	all, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("discovery: list interfaces: %w", err)
	}
	cands := make([]ifaceInfo, 0, len(all))
	for _, ifi := range all {
		addrs, _ := ifi.Addrs()
		cands = append(cands, ifaceInfo{Iface: ifi, Addrs: addrs})
	}
	ifaces := selectInterfaces(cands, nil)
	if len(ifaces) == 0 {
		return nil, errors.New("discovery: no usable network interface")
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	replies := make(chan []byte, 8)
	type sendTo struct {
		c     *net.UDPConn
		dests []*net.UDPAddr
	}
	var senders []sendTo
	var conns []*net.UDPConn
	target := net.ParseIP(host).To4()
	for _, ii := range ifaces {
		s, err := listenSender(ctx, ii.Net.IP)
		if err != nil {
			continue
		}
		conns = append(conns, s)
		dests := []*net.UDPAddr{dhipGroup}
		if b := broadcastAddr(ii.Net); b != nil && !b.Equal(ii.Net.IP) {
			dests = append(dests, &net.UDPAddr{IP: b, Port: dhipPort})
		}
		if target != nil && ii.Net.Contains(target) {
			dests = append(dests, &net.UDPAddr{IP: target, Port: dhipPort})
		}
		senders = append(senders, sendTo{s, dests})
		if gc, err := net.ListenMulticastUDP("udp4", &ii.Iface, dhipGroup); err == nil {
			conns = append(conns, gc)
		}
	}
	if len(senders) == 0 {
		return nil, errors.New("discovery: no usable network interface")
	}
	defer func() {
		for _, c := range conns {
			c.Close()
		}
	}()
	for _, c := range conns {
		go func(c *net.UDPConn) {
			buf := make([]byte, maxDatagram)
			for {
				n, _, err := c.ReadFromUDP(buf)
				if err != nil {
					if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
						return
					}
					continue
				}
				b, ok := dhipBody(buf[:n])
				if !ok {
					continue
				}
				b = bytes.TrimRight(b, "\x00")
				if !dhipFrom(b, mac) || !match(b) {
					continue
				}
				select {
				case replies <- append([]byte(nil), b...):
				case <-ctx.Done():
					return
				}
			}
		}(c)
	}

	pkt := dhipPacket(0, 1, body)
	tick := time.NewTicker(700 * time.Millisecond)
	defer tick.Stop()
	for {
		for _, s := range senders {
			for _, d := range s.dests {
				_, _ = s.c.WriteToUDP(pkt, d)
			}
		}
		select {
		case b := <-replies:
			return b, nil
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, ErrNoReply
			}
			return nil, ctx.Err()
		case <-tick.C:
		}
	}
}

// dhipFrom reports whether a reply body came from the device with mac. A
// reply names the device in "mac" (top level) or params.deviceInfo.Mac; one
// that names no device at all is accepted, since it can only be an answer
// to a request that carried our MAC.
func dhipFrom(body []byte, mac string) bool {
	var m struct {
		Method string `json:"method"`
		MAC    string `json:"mac"`
		Params struct {
			MAC        string `json:"mac"`
			DeviceInfo struct {
				MAC string `json:"Mac"`
			} `json:"deviceInfo"`
		} `json:"params"`
	}
	if json.Unmarshal(body, &m) != nil {
		return false
	}
	if strings.HasPrefix(m.Method, "DH") || m.Method == "Security.getEncryptInfo" || m.Method == "DevInit.account" {
		return false // a request (ours or another PC's) echoed on the group
	}
	for _, v := range []string{m.MAC, m.Params.MAC, m.Params.DeviceInfo.MAC} {
		if v != "" {
			return normMAC(v) == mac
		}
	}
	return true
}
