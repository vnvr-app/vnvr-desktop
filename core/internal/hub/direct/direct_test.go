package direct

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/relayclient"
)

func loopback() ([]net.IP, error) { return []net.IP{net.IPv4(127, 0, 0, 1)}, nil }

func newKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, key
}

func TestSignalBothWays(t *testing.T) {
	pub, key := newKey(t)
	got := make(chan proto.RelayMsg, 1)
	port := 0
	s := New(Options{Addrs: loopback, OnMsg: func(m proto.RelayMsg) { got <- m }, OnPort: func(p int) { port = p }})
	s.Start(key, 0)
	defer s.Stop()
	if port == 0 || s.Port() != port || len(s.Addrs()) != 1 {
		t.Fatalf("port %d/%d addrs %v", port, s.Port(), s.Addrs())
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c, err := relayclient.DialDirect(ctx, s.Addrs()[0], pub)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Send(ctx, proto.RelayMsg{T: proto.RelaySignal, To: proto.ID(pub), From: "forged", Session: "s1", Packet: json.RawMessage(`{"a":1}`)}); err != nil {
		t.Fatal(err)
	}
	m := <-got
	if m.From != c.ID || !proto.IsDirectConn(m.From) || m.Session != "s1" {
		t.Fatalf("got %+v", m)
	}
	if err := s.Send(ctx, proto.RelayMsg{T: proto.RelaySignal, To: m.From, Session: "s1", Packet: json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	if r, err := c.Recv(ctx); err != nil || r.T != proto.RelaySignal || r.Session != "s1" {
		t.Fatalf("answer %+v %v", r, err)
	}
	// For another Hub, or not a signal.
	_ = c.Send(ctx, proto.RelayMsg{T: proto.RelaySignal, To: "other", Session: "s2", Packet: json.RawMessage(`{}`)})
	if r, err := c.Recv(ctx); err != nil || r.Code != proto.RelayErrUnavailable {
		t.Fatalf("other hub: %+v %v", r, err)
	}
	_ = c.Send(ctx, proto.RelayMsg{T: proto.RelayUsageMsg})
	if r, err := c.Recv(ctx); err != nil || r.Code != proto.RelayErrBad {
		t.Fatalf("not a signal: %+v %v", r, err)
	}
	// Three messages counted; the 31st within a minute is refused.
	for i := 3; i < perIPPerMinute; i++ {
		_ = c.Send(ctx, proto.RelayMsg{T: proto.RelayUsageMsg})
		if r, err := c.Recv(ctx); err != nil || r.Code != proto.RelayErrBad {
			t.Fatalf("message %d: %+v %v", i, r, err)
		}
	}
	_ = c.Send(ctx, proto.RelayMsg{T: proto.RelayUsageMsg})
	if r, err := c.Recv(ctx); err != nil || r.Code != proto.RelayErrRate {
		t.Fatalf("rate: %+v %v", r, err)
	}
}

func TestPinsTheHubKey(t *testing.T) {
	_, key := newKey(t)
	other, _ := newKey(t)
	s := New(Options{Addrs: loopback})
	s.Start(key, 0)
	defer s.Stop()
	if c, err := relayclient.DialDirect(t.Context(), s.Addrs()[0], other); err == nil {
		c.Close()
		t.Fatal("connected to a server with another key")
	}
}

func TestPortKeptOrReplaced(t *testing.T) {
	pub, key := newKey(t)
	s := New(Options{Addrs: loopback})
	s.Start(key, 0)
	port, addr := s.Port(), s.Addrs()[0]
	c, err := relayclient.DialDirect(t.Context(), addr, pub)
	if err != nil {
		t.Fatal(err)
	}
	s.Stop()
	rctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if _, err := c.Recv(rctx); err == nil || rctx.Err() != nil {
		t.Fatalf("connection open after Stop: %v", err)
	}
	if s.Port() != 0 || s.Addrs() != nil {
		t.Fatal("still listening after Stop")
	}
	s.Start(key, port)
	if s.Port() != port {
		t.Fatalf("saved port not used: %d, want %d", s.Port(), port)
	}
	s.Stop()
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Skip("port taken meanwhile")
	}
	defer l.Close()
	s.Start(key, port)
	defer s.Stop()
	if p := s.Port(); p == port || p == 0 || len(s.Addrs()) != 1 {
		t.Fatalf("taken port not replaced: %d", p)
	}
}

func TestFollowsAddresses(t *testing.T) {
	_, key := newKey(t)
	var mu sync.Mutex
	ips := []net.IP{net.IPv4(8, 8, 8, 8)} // public: never listened on
	s := New(Options{Refresh: 10 * time.Millisecond, Addrs: func() ([]net.IP, error) { mu.Lock(); defer mu.Unlock(); return ips, nil }})
	s.Start(key, 0)
	defer s.Stop()
	set := func(v []net.IP, want int) {
		t.Helper()
		mu.Lock()
		ips = v
		mu.Unlock()
		for range 300 {
			if len(s.Addrs()) == want {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("addresses %v, want %d", s.Addrs(), want)
	}
	if len(s.Addrs()) != 0 {
		t.Fatal("listening on a public address")
	}
	lo, _ := loopback()
	set(lo, 1)
	port := s.Port()
	set(nil, 0)
	set(lo, 1)
	if s.Port() != port {
		t.Fatalf("port changed from %d to %d", port, s.Port())
	}
}
