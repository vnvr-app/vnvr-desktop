package peer_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/direct"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/peer"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/session"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// withDirect is a Hub with its own signaling port next to the test relay.
func withDirect(t *testing.T) (*env, *direct.Server) {
	t.Helper()
	var mgr *peer.Manager
	dir := direct.New(direct.Options{
		OnMsg: func(m proto.RelayMsg) { mgr.HandleDirect(m) },
		Addrs: func() ([]net.IP, error) { return []net.IP{net.IPv4(127, 0, 0, 1)}, nil },
	})
	e := setupWith(t, store.HubClient{Role: "viewer"}, func(o *peer.Options) { o.Direct, o.DirectAddrs = dir.Send, dir.Addrs })
	mgr = e.mgr
	dir.Start(e.hubKey, 0)
	t.Cleanup(dir.Stop)
	return e, dir
}

func (e *env) opts() session.Options {
	return session.Options{Key: e.cl, HubPub: e.hubKey.Public().(ed25519.PublicKey), Client: "test", Timeout: 20 * time.Second}
}

func checkSession(t *testing.T, s *session.Session, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var dl rpc.DevicesListResult
	if err := s.RPC.Call(t.Context(), "devices.list", struct{}{}, &dl); err != nil || len(dl.Devices) != 2 {
		t.Fatalf("devices: %v %+v", err, dl)
	}
}

func TestDirectWithoutRelay(t *testing.T) {
	e, dir := withDirect(t)
	// LAN only: the Hub has no relay connection and the client no relay URL.
	e.mgr.Start(e.hubKey, "", "")
	if st, _ := e.mgr.RelayState(); st != "off" {
		t.Fatalf("relay state %s", st)
	}
	o := e.opts()
	o.Direct = dir.Addrs()
	s, err := session.Dial(t.Context(), o)
	if err == nil && len(s.Hello.Direct) != 1 {
		t.Fatalf("hello direct %v", s.Hello.Direct)
	}
	checkSession(t, s, err)

	// Known only from a scan.
	o.Direct = nil
	o.Find = func(context.Context) <-chan string {
		c := make(chan string, 1)
		c <- dir.Addrs()[0]
		close(c)
		return c
	}
	s, err = session.Dial(t.Context(), o)
	checkSession(t, s, err)

	// Not on this network.
	o.Find = nil
	if _, err := session.Dial(t.Context(), o); !errors.Is(err, session.ErrNotLocal) {
		t.Fatalf("no address: %v", err)
	}

	// A device that is not paired is refused by the Hub itself.
	_, o.Key, _ = ed25519.GenerateKey(rand.Reader)
	o.Direct = dir.Addrs()
	if _, err := session.Dial(t.Context(), o); !errors.Is(err, session.ErrNotPaired) {
		t.Fatalf("not paired: %v", err)
	}
}

func TestDirectFallsBackToRelay(t *testing.T) {
	e, dir := withDirect(t)
	// Another computer now has the saved address: its key does not match.
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	imp := direct.New(direct.Options{Addrs: func() ([]net.IP, error) { return []net.IP{net.IPv4(127, 0, 0, 1)}, nil }})
	imp.Start(other, 0)
	defer imp.Stop()
	dir.Stop()
	o := e.opts()
	o.Direct, o.Relay = imp.Addrs(), e.relay.URL
	s, err := session.Dial(t.Context(), o)
	checkSession(t, s, err)

	// Nobody answers there: the relay is used after a short wait.
	hole := func(context.Context) <-chan string { return make(chan string) }
	o.Direct, o.Find = nil, hole
	start := time.Now()
	s, err = session.Dial(t.Context(), o)
	if d := time.Since(start); d > 8*time.Second {
		t.Fatalf("took %v", d)
	}
	checkSession(t, s, err)
}
