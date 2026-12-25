package pairing

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

type env struct {
	srv     *Server
	hubKey  ed25519.PrivateKey
	clients *store.SQLite
	changes atomic.Int32
	now     atomic.Pointer[time.Time]
}

func newEnv(t *testing.T, wait time.Duration) *env {
	t.Helper()
	st, err := store.OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	_, k, _ := ed25519.GenerateKey(rand.Reader)
	e := &env{hubKey: k, clients: st}
	n := time.Now()
	e.now.Store(&n)
	e.srv = New(Options{
		Key: k, Clients: st, Wait: wait,
		HubName:  func() string { return "Home" },
		Relay:    func() string { return "wss://relay.test" },
		OnChange: func() { e.changes.Add(1) },
		Addrs:    func() ([]net.IP, error) { return []net.IP{net.IPv4(127, 0, 0, 1)}, nil },
		Now:      func() time.Time { return *e.now.Load() },
	})
	t.Cleanup(e.srv.Cancel)
	return e
}

func clientKey() ed25519.PrivateKey {
	_, k, _ := ed25519.GenerateKey(rand.Reader)
	return k
}

// confirmWhenAsked answers the first request the Hub shows.
func (e *env) confirmWhenAsked(t *testing.T, accept bool) <-chan string {
	sas := make(chan string, 1)
	go func() {
		for i := 0; i < 400; i++ {
			if st := e.srv.State(); st != nil && st.Request != nil {
				sas <- st.Request.SAS
				_ = e.srv.Confirm(accept)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		sas <- ""
	}()
	return sas
}

func TestPairSuccess(t *testing.T) {
	e := newEnv(t, 5*time.Second)
	st, err := e.srv.Start(proto.RoleOperator, []proto.Chan{{DeviceID: "d1", Channel: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if st.QR == "" || st.QRSize < 21 {
		t.Fatalf("no QR: %+v", st)
	}
	link, err := proto.ParseLink(st.Link)
	if err != nil {
		t.Fatal(err)
	}
	ck := clientKey()
	sas := e.confirmWhenAsked(t, true)
	g, err := Pair(context.Background(), link, ck, "Laptop", proto.PlatformDesktop)
	if err != nil {
		t.Fatal(err)
	}
	if got := <-sas; got != proto.SAS(link.HubPub, ck.Public().(ed25519.PublicKey), link.Token) {
		t.Fatalf("SAS differs: %q", got)
	}
	if g.Role != proto.RoleOperator || g.HubName != "Home" || g.Relay != "wss://relay.test" || len(g.Channels) != 1 {
		t.Fatalf("grant %+v", g)
	}
	c, err := e.clients.GetHubClient(context.Background(), g.ClientID)
	if err != nil || c.Role != "operator" || c.Name != "Laptop" || len(c.Channels) != 1 {
		t.Fatalf("stored %+v %v", c, err)
	}
	if s := e.srv.State(); s == nil || s.Done == nil || s.Done.ID != g.ClientID {
		t.Fatalf("state after pairing: %+v", s)
	}
	// The port is closed after pairing.
	time.Sleep(50 * time.Millisecond)
	if _, err := Pair(context.Background(), link, clientKey(), "Other", proto.PlatformDesktop); !errors.Is(err, ErrNoHub) {
		t.Fatalf("second pairing: %v", err)
	}
}

func TestPairBadToken(t *testing.T) {
	e := newEnv(t, 5*time.Second)
	st, _ := e.srv.Start(proto.RoleViewer, nil)
	link, _ := proto.ParseLink(st.Link)
	bad := link
	bad.Token = make([]byte, proto.TokenSize)
	if _, err := Pair(context.Background(), bad, clientKey(), "x", proto.PlatformDesktop); !errors.Is(err, ErrToken) {
		t.Fatalf("wrong token: %v", err)
	}
	// Expired.
	later := time.Now().Add(6 * time.Minute)
	e.now.Store(&later)
	if _, err := Pair(context.Background(), link, clientKey(), "x", proto.PlatformDesktop); !errors.Is(err, ErrToken) {
		t.Fatalf("expired token: %v", err)
	}
}

func TestPairReusedAndRejected(t *testing.T) {
	e := newEnv(t, 5*time.Second)
	st, _ := e.srv.Start(proto.RoleViewer, nil)
	link, _ := proto.ParseLink(st.Link)
	e.confirmWhenAsked(t, false)
	if _, err := Pair(context.Background(), link, clientKey(), "x", proto.PlatformDesktop); !errors.Is(err, ErrRejected) {
		t.Fatalf("rejected: %v", err)
	}
	if list, _ := e.clients.ListHubClients(context.Background()); len(list) != 0 {
		t.Fatal("rejected client stored")
	}
	// The token was spent: a new pairing with the same token is refused.
	st2, _ := e.srv.Start(proto.RoleViewer, nil)
	link2, _ := proto.ParseLink(st2.Link)
	link2.Token = link.Token
	if _, err := Pair(context.Background(), link2, clientKey(), "x", proto.PlatformDesktop); !errors.Is(err, ErrToken) && !errors.Is(err, ErrPin) {
		t.Fatalf("reused: %v", err)
	}
}

func TestPairTimeout(t *testing.T) {
	e := newEnv(t, 100*time.Millisecond)
	st, _ := e.srv.Start(proto.RoleViewer, nil)
	link, _ := proto.ParseLink(st.Link)
	if _, err := Pair(context.Background(), link, clientKey(), "x", proto.PlatformDesktop); !errors.Is(err, ErrTimeout) {
		t.Fatalf("timeout: %v", err)
	}
}

func TestPairPin(t *testing.T) {
	e := newEnv(t, time.Second)
	st, _ := e.srv.Start(proto.RoleViewer, nil)
	link, _ := proto.ParseLink(st.Link)
	// A link naming another key (an attacker's Hub at the same address).
	other := clientKey()
	link.HubPub = other.Public().(ed25519.PublicKey)
	link.HubID = proto.ID(link.HubPub)
	if _, err := Pair(context.Background(), link, clientKey(), "x", proto.PlatformDesktop); !errors.Is(err, ErrPin) {
		t.Fatalf("pin: %v", err)
	}
}
