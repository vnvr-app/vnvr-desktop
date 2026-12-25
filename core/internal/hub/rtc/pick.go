package rtc

import (
	"context"
	"net"
	"strings"
	"time"

	"github.com/pion/stun/v4"
	"github.com/pion/webrtc/v4"
)

// probeMax bounds the wait for a TURN server to answer over UDP. A network
// that blocks UDP costs this much once per connection.
const probeMax = 700 * time.Millisecond

// PickTURN returns the ICE servers with a single TURN address, the first that
// answers over UDP, or in unchanged when none does (UDP blocked: TCP and TLS
// are still tried).
//
// Every TURN transport and address family becomes a relay candidate, and each
// one asks its server for permission for every address of the other end while
// ICE waits. Private addresses are refused, and asked again on every check.
// Six relay candidates per end (UDP, TCP, TLS over IPv4 and IPv6) made
// connecting take 5 s on a fast line and 17 s on 4G, LAN paths included.
func PickTURN(ctx context.Context, in []webrtc.ICEServer) []webrtc.ICEServer {
	ctx, cancel := context.WithTimeout(ctx, probeMax)
	defer cancel()
	type found struct {
		addr   string
		server int
	}
	won := make(chan found, 1)
	n := 0
	for i, s := range in {
		for _, u := range s.URLs {
			hp, ok := udpTURN(u)
			if !ok {
				continue
			}
			n++
			go probe(ctx, hp, func(addr string) {
				select {
				case won <- found{addr, i}:
				default:
				}
			})
		}
	}
	if n == 0 {
		return in
	}
	select {
	case <-ctx.Done():
		return in
	case w := <-won:
		out := make([]webrtc.ICEServer, 0, len(in)+1)
		for _, s := range in {
			var stuns []string
			for _, u := range s.URLs {
				if strings.HasPrefix(u, "stun") {
					stuns = append(stuns, u)
				}
			}
			if len(stuns) > 0 {
				out = append(out, webrtc.ICEServer{URLs: stuns})
			}
		}
		t := in[w.server]
		t.URLs = []string{"turn:" + w.addr + "?transport=udp"}
		return append(out, t)
	}
}

// udpTURN returns host:port of a TURN over UDP URL.
func udpTURN(u string) (string, bool) {
	rest, ok := strings.CutPrefix(u, "turn:")
	if !ok {
		return "", false
	}
	hp, query, _ := strings.Cut(rest, "?")
	if query != "" && query != "transport=udp" {
		return "", false
	}
	if _, _, err := net.SplitHostPort(hp); err != nil {
		hp = net.JoinHostPort(strings.Trim(hp, "[]"), "3478")
	}
	return hp, true
}

// probe sends STUN binding requests to every address of hp and reports those
// that answer. Phones may have only IPv4 or only IPv6.
func probe(ctx context.Context, hp string, answered func(addr string)) {
	host, port, err := net.SplitHostPort(hp)
	if err != nil {
		return
	}
	ips, err := net.DefaultResolver.LookupHost(ctx, host)
	if err != nil {
		return
	}
	for _, ip := range ips {
		go func() {
			addr := net.JoinHostPort(ip, port)
			var d net.Dialer
			c, err := d.DialContext(ctx, "udp", addr)
			if err != nil {
				return
			}
			defer c.Close()
			req, err := stun.Build(stun.TransactionID, stun.BindingRequest)
			if err != nil {
				return
			}
			b := make([]byte, 1500)
			for ctx.Err() == nil {
				if _, err := c.Write(req.Raw); err != nil {
					return
				}
				_ = c.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
				n, err := c.Read(b)
				if err != nil {
					continue
				}
				res := &stun.Message{Raw: b[:n]}
				if res.Decode() == nil && res.TransactionID == req.TransactionID {
					answered(addr)
					return
				}
			}
		}()
	}
}
