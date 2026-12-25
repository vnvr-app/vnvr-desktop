// Package devturn is a small TURN server for development and tests, checking
// the same TURN REST credentials as coturn's use-auth-secret. Production
// deployments use coturn (docker-compose.yml); this exists so the forced
// TURN path, and TURN quotas, can be tested on one machine without Docker.
package devturn

import (
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/turn/v4"
)

// Server is a running TURN server.
type Server struct {
	s    *turn.Server
	gen  *countingGen
	stop chan struct{}
	done chan struct{}
}

// Options configures Start.
type Options struct {
	// OnUsage gets relayed bytes per TURN username (both directions), in
	// batches every Interval, like coturn's periodic usage reports.
	OnUsage  func(username string, bytes int64)
	Interval time.Duration // 1 s
}

// Start listens on UDP and TCP addr (e.g. "0.0.0.0:3478") and relays from
// relayIP, which both peers must be able to reach.
func Start(addr string, relayIP net.IP, secret string, o ...Options) (*Server, error) {
	if secret == "" {
		return nil, fmt.Errorf("devturn: secret required")
	}
	var opt Options
	if len(o) > 0 {
		opt = o[0]
	}
	if opt.Interval <= 0 {
		opt.Interval = time.Second
	}
	udp, err := net.ListenPacket("udp4", addr)
	if err != nil {
		return nil, err
	}
	tcp, err := net.Listen("tcp4", addr)
	if err != nil {
		udp.Close()
		return nil, err
	}
	g := &countingGen{RelayAddressGeneratorStatic: turn.RelayAddressGeneratorStatic{RelayAddress: relayIP, Address: "0.0.0.0"},
		conns: map[string]*countingConn{}}
	s, err := turn.NewServer(turn.ServerConfig{
		Realm:             "vnvr-dev",
		AuthHandler:       turn.LongTermTURNRESTAuthHandler(secret, nil),
		PacketConnConfigs: []turn.PacketConnConfig{{PacketConn: udp, RelayAddressGenerator: g}},
		ListenerConfigs:   []turn.ListenerConfig{{Listener: tcp, RelayAddressGenerator: g}},
		EventHandler: turn.EventHandler{
			OnAllocationCreated: func(_, _ net.Addr, _, username, _ string, relayAddr net.Addr, _ int) {
				g.name(relayAddr.String(), username)
			},
		},
	})
	if err != nil {
		udp.Close()
		tcp.Close()
		return nil, err
	}
	srv := &Server{s: s, gen: g, stop: make(chan struct{}), done: make(chan struct{})}
	go srv.report(opt)
	return srv, nil
}

func (s *Server) report(o Options) {
	defer close(s.done)
	t := time.NewTicker(o.Interval)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			s.gen.flush(o.OnUsage)
		case <-s.stop:
			s.gen.flush(o.OnUsage)
			return
		}
	}
}

// AllocationCount is the number of live allocations (tests use it to prove
// traffic went through TURN).
func (s *Server) AllocationCount() int { return s.s.AllocationCount() }

// Close stops the server (after a last usage report).
func (s *Server) Close() error {
	err := s.s.Close()
	close(s.stop)
	<-s.done
	return err
}

// countingGen hands out relay sockets that count their bytes.
type countingGen struct {
	turn.RelayAddressGeneratorStatic
	mu    sync.Mutex
	conns map[string]*countingConn // relay address -> socket
}

func (g *countingGen) AllocatePacketConn(network string, port int) (net.PacketConn, net.Addr, error) {
	pc, addr, err := g.RelayAddressGeneratorStatic.AllocatePacketConn(network, port)
	if err != nil {
		return nil, nil, err
	}
	c := &countingConn{PacketConn: pc, g: g, key: addr.String()}
	g.mu.Lock()
	g.conns[c.key] = c
	g.mu.Unlock()
	return c, addr, nil
}

func (g *countingGen) name(relayAddr, user string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if c := g.conns[relayAddr]; c != nil {
		c.user.Store(&user)
	}
}

func (g *countingGen) flush(f func(string, int64)) {
	g.mu.Lock()
	var list []*countingConn
	for _, c := range g.conns {
		list = append(list, c)
	}
	g.mu.Unlock()
	for _, c := range list {
		n := c.n.Swap(0)
		u := c.user.Load()
		if n > 0 && u != nil && f != nil {
			f(*u, n)
		}
		if c.closed.Load() {
			g.mu.Lock()
			if c.n.Load() == 0 {
				delete(g.conns, c.key)
			}
			g.mu.Unlock()
		}
	}
}

type countingConn struct {
	net.PacketConn
	g      *countingGen
	key    string
	user   atomic.Pointer[string]
	n      atomic.Int64
	closed atomic.Bool
}

func (c *countingConn) ReadFrom(p []byte) (int, net.Addr, error) {
	n, a, err := c.PacketConn.ReadFrom(p)
	c.n.Add(int64(n))
	return n, a, err
}

func (c *countingConn) WriteTo(p []byte, a net.Addr) (int, error) {
	n, err := c.PacketConn.WriteTo(p, a)
	c.n.Add(int64(n))
	return n, err
}

func (c *countingConn) Close() error {
	c.closed.Store(true)
	return c.PacketConn.Close()
}
