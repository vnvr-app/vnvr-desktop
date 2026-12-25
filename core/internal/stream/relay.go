package stream

import (
	"bytes"
	"encoding/binary"
	"errors"
	"log/slog"
	"net"
	"sync"
	"time"
)

// relay forwards WebRTC ICE/DTLS/SRTP datagrams between the webview and
// go2rtc. go2rtc answers never carry its own candidate (the gateway rewrites
// them), so every WebRTC session goes through here and Close(trackID) can
// cut it at once instead of waiting for ICE consent to expire.
//
// A new client address is only accepted when its first datagram is a STUN
// binding request whose USERNAME starts with the ICE ufrag of an answer the
// gateway handed out for a live track.
type relay struct {
	conn     *net.UDPConn
	upstream func() (string, error) // go2rtc WebRTC UDP address
	log      *slog.Logger
	idle     time.Duration

	mu     sync.Mutex
	ufrags map[string]string // go2rtc ufrag -> trackID
	flows  map[string]*flow  // client addr -> flow
	closed bool
}

type flow struct {
	client  *net.UDPAddr
	up      *net.UDPConn
	trackID string
	last    time.Time
}

func newRelay(upstream func() (string, error), log *slog.Logger) (*relay, error) {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return nil, err
	}
	r := &relay{
		conn:     c,
		upstream: upstream,
		log:      log,
		idle:     30 * time.Second,
		ufrags:   map[string]string{},
		flows:    map[string]*flow{},
	}
	go r.serve()
	go r.reap()
	return r, nil
}

func (r *relay) port() int { return r.conn.LocalAddr().(*net.UDPAddr).Port }

func (r *relay) allow(trackID string, ufrags []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, u := range ufrags {
		r.ufrags[u] = trackID
	}
}

// drop forgets a track's ufrags and closes its flows.
func (r *relay) drop(trackID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for u, t := range r.ufrags {
		if t == trackID {
			delete(r.ufrags, u)
		}
	}
	for k, f := range r.flows {
		if f.trackID == trackID {
			f.up.Close()
			delete(r.flows, k)
		}
	}
}

func (r *relay) flowCount(trackID string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, f := range r.flows {
		if f.trackID == trackID {
			n++
		}
	}
	return n
}

func (r *relay) close() {
	r.mu.Lock()
	r.closed = true
	for k, f := range r.flows {
		f.up.Close()
		delete(r.flows, k)
	}
	r.mu.Unlock()
	r.conn.Close()
}

func (r *relay) serve() {
	buf := make([]byte, 64<<10)
	for {
		n, addr, err := r.conn.ReadFromUDP(buf)
		if err != nil {
			r.mu.Lock()
			closed := r.closed
			r.mu.Unlock()
			if closed {
				return
			}
			continue
		}
		pkt := buf[:n]
		key := addr.String()
		r.mu.Lock()
		f := r.flows[key]
		if f != nil {
			f.last = time.Now()
		}
		r.mu.Unlock()
		if f == nil {
			if f = r.open(addr, pkt); f == nil {
				continue
			}
		}
		_, _ = f.up.Write(pkt)
	}
}

// open starts a flow for a client whose first datagram names a live track.
func (r *relay) open(addr *net.UDPAddr, pkt []byte) *flow {
	user, ok := stunUsername(pkt)
	if !ok {
		return nil
	}
	local, _, _ := bytes.Cut(user, []byte(":"))
	r.mu.Lock()
	trackID, ok := r.ufrags[string(local)]
	r.mu.Unlock()
	if !ok {
		return nil
	}
	upAddr, err := r.upstream()
	if err != nil {
		return nil
	}
	ua, err := net.ResolveUDPAddr("udp4", upAddr)
	if err != nil || !ua.IP.IsLoopback() {
		return nil
	}
	up, err := net.DialUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}, ua)
	if err != nil {
		return nil
	}
	f := &flow{client: addr, up: up, trackID: trackID, last: time.Now()}
	r.mu.Lock()
	if r.closed || r.ufrags[string(local)] != trackID {
		r.mu.Unlock()
		up.Close()
		return nil
	}
	r.flows[addr.String()] = f
	r.mu.Unlock()
	go r.back(f)
	return f
}

// back copies go2rtc -> webview for one flow until it is closed.
func (r *relay) back(f *flow) {
	buf := make([]byte, 64<<10)
	for {
		n, err := f.up.Read(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			// ICMP port unreachable (go2rtc restarting) surfaces as a read
			// error on a connected socket: keep the flow until it is closed
			// or reaped.
			time.Sleep(10 * time.Millisecond)
			continue
		}
		r.mu.Lock()
		f.last = time.Now()
		r.mu.Unlock()
		_, _ = r.conn.WriteToUDP(buf[:n], f.client)
	}
}

func (r *relay) reap() {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for range t.C {
		r.mu.Lock()
		if r.closed {
			r.mu.Unlock()
			return
		}
		now := time.Now()
		for k, f := range r.flows {
			if now.Sub(f.last) > r.idle {
				f.up.Close()
				delete(r.flows, k)
			}
		}
		r.mu.Unlock()
	}
}

const stunMagic = 0x2112A442

// stunUsername returns the USERNAME attribute of a STUN binding request.
func stunUsername(b []byte) ([]byte, bool) {
	if len(b) < 20 || b[0]&0xC0 != 0 {
		return nil, false
	}
	if binary.BigEndian.Uint16(b[0:2]) != 0x0001 || binary.BigEndian.Uint32(b[4:8]) != stunMagic {
		return nil, false
	}
	n := int(binary.BigEndian.Uint16(b[2:4]))
	if n%4 != 0 || 20+n > len(b) {
		return nil, false
	}
	attrs := b[20 : 20+n]
	for len(attrs) >= 4 {
		typ := binary.BigEndian.Uint16(attrs[0:2])
		l := int(binary.BigEndian.Uint16(attrs[2:4]))
		if 4+l > len(attrs) {
			return nil, false
		}
		if typ == 0x0006 {
			return attrs[4 : 4+l], true
		}
		adv := 4 + (l+3)&^3
		if adv > len(attrs) {
			return nil, false
		}
		attrs = attrs[adv:]
	}
	return nil, false
}
