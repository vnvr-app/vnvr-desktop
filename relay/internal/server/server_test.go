package server

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/vnvr-app/vnvr-desktop/relay/internal/wire"
)

type peer struct {
	t  *testing.T
	ws *websocket.Conn
}

func dial(t *testing.T, url string) *peer {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, strings.Replace(url, "http", "ws", 1)+wire.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.CloseNow() })
	return &peer{t: t, ws: ws}
}

func (p *peer) send(m wire.Msg) {
	b, _ := json.Marshal(m)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := p.ws.Write(ctx, websocket.MessageText, b); err != nil {
		p.t.Fatal(err)
	}
}

func (p *peer) recv() wire.Msg {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, b, err := p.ws.Read(ctx)
	if err != nil {
		p.t.Fatalf("read: %v", err)
	}
	var m wire.Msg
	_ = json.Unmarshal(b, &m)
	return m
}

func hubConn(t *testing.T, url string, key ed25519.PrivateKey) *peer {
	p := dial(t, url)
	ch := p.recv()
	if ch.T != wire.Challenge || ch.Proto != 1 {
		t.Fatalf("challenge %+v", ch)
	}
	nonce, _ := wire.UnB64(ch.Nonce, 32)
	p.send(wire.Msg{T: wire.Auth, PK: wire.B64(key.Public().(ed25519.PublicKey)), Sig: wire.B64(ed25519.Sign(key, wire.AuthSigned(nonce)))})
	if r := p.recv(); r.T != wire.Ready || r.Hub != wire.ID(key.Public().(ed25519.PublicKey)) {
		t.Fatalf("ready %+v", r)
	}
	return p
}

func clientConn(t *testing.T, url string) (*peer, string) {
	p := dial(t, url)
	p.recv()
	p.send(wire.Msg{T: wire.Client})
	r := p.recv()
	if r.T != wire.Ready || r.Conn == "" {
		t.Fatalf("ready %+v", r)
	}
	return p, r.Conn
}

func newSession() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return wire.B64(b)
}

var pkt = json.RawMessage(`{"v":1,"ct":"opaque"}`)

func newServer(t *testing.T, o Options) (*Server, string) {
	o.TURN = TURNConfig{Secret: "s3cret", URLs: []string{"stun:turn.test:3478", "turn:turn.test:3478?transport=udp"}}
	s := New(o)
	hs := httptest.NewServer(s)
	t.Cleanup(func() { s.Close(); hs.Close() })
	return s, hs.URL
}

func TestForwardAndTURN(t *testing.T) {
	_, url := newServer(t, Options{})
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	hubID := wire.ID(key.Public().(ed25519.PublicKey))
	hub := hubConn(t, url, key)
	cl, connID := clientConn(t, url)

	sess := newSession()
	cl.send(wire.Msg{T: wire.Signal, To: hubID, Session: sess, Packet: pkt})
	m := hub.recv()
	if m.T != wire.Signal || m.From != connID || m.Session != sess || string(m.Packet) != string(pkt) {
		t.Fatalf("hub got %+v", m)
	}
	// A reply without accept carries no ICE servers.
	hub.send(wire.Msg{T: wire.Signal, To: connID, Session: sess, Packet: pkt})
	if r := cl.recv(); r.From != hubID || len(r.ICE) != 0 {
		t.Fatalf("client got %+v", r)
	}
	// Accept: both sides get the same TURN credentials.
	hub.send(wire.Msg{T: wire.Signal, To: connID, Session: sess, Accept: true, Packet: pkt})
	r := cl.recv()
	h := hub.recv()
	if len(r.ICE) != 2 || h.T != wire.ICE || h.Session != sess || len(h.ICE) != 2 {
		t.Fatalf("ice: client %+v hub %+v", r.ICE, h)
	}
	tu := r.ICE[1]
	if !strings.HasSuffix(tu.Username, "."+sess) || HubOf(tu.Username) != hubID || tu.Credential != Credential("s3cret", tu.Username) || h.ICE[1].Username != tu.Username {
		t.Fatalf("turn creds %+v", tu)
	}
	// The hub cannot send to a connection that did not open the session.
	other, otherID := clientConn(t, url)
	hub.send(wire.Msg{T: wire.Signal, To: otherID, Session: sess, Packet: pkt})
	if e := hub.recv(); e.T != wire.Error || e.Code != wire.ErrUnavailable {
		t.Fatalf("hijack: %+v", e)
	}
	// Another client cannot reuse the session.
	other.send(wire.Msg{T: wire.Signal, To: hubID, Session: sess, Packet: pkt})
	if e := other.recv(); e.Code != wire.ErrBad {
		t.Fatalf("session reuse: %+v", e)
	}
}

func TestUnavailableIsUniform(t *testing.T) {
	_, url := newServer(t, Options{})
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	hubID := wire.ID(key.Public().(ed25519.PublicKey))
	hub := hubConn(t, url, key)
	hub.ws.Close(websocket.StatusNormalClosure, "")
	time.Sleep(50 * time.Millisecond)

	cl, _ := clientConn(t, url)
	cl.send(wire.Msg{T: wire.Signal, To: hubID, Session: newSession(), Packet: pkt})
	offline := cl.recv()
	cl.send(wire.Msg{T: wire.Signal, To: "aaaaaaaaaaaaaaaa", Session: newSession(), Packet: pkt})
	unknown := cl.recv()
	if offline.Code != wire.ErrUnavailable || unknown.Code != wire.ErrUnavailable {
		t.Fatalf("offline %+v unknown %+v", offline, unknown)
	}
}

func TestAuthAndReplace(t *testing.T) {
	_, url := newServer(t, Options{})
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	// Wrong signature.
	p := dial(t, url)
	ch := p.recv()
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	nonce, _ := wire.UnB64(ch.Nonce, 32)
	p.send(wire.Msg{T: wire.Auth, PK: wire.B64(key.Public().(ed25519.PublicKey)), Sig: wire.B64(ed25519.Sign(other, wire.AuthSigned(nonce)))})
	if e := p.recv(); e.Code != wire.ErrAuth {
		t.Fatalf("bad auth: %+v", e)
	}
	// A second login of the same hub replaces the first.
	h1 := hubConn(t, url, key)
	hubConn(t, url, key)
	if e := h1.recv(); e.Code != wire.ErrReplaced {
		t.Fatalf("replace: %+v", e)
	}
}

func TestAuthTimeout(t *testing.T) {
	_, url := newServer(t, Options{AuthTimeout: 100 * time.Millisecond})
	p := dial(t, url)
	p.recv()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, _, err := p.ws.Read(ctx); err == nil {
		t.Fatal("connection kept without auth")
	}
}

func TestRateLimitAndTURNQuota(t *testing.T) {
	_, url := newServer(t, Options{SignalPerIPPerMin: 3, TURNSessionsPerHub: 1})
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	hubID := wire.ID(key.Public().(ed25519.PublicKey))
	hub := hubConn(t, url, key)
	cl, connID := clientConn(t, url)
	s1, s2 := newSession(), newSession()
	cl.send(wire.Msg{T: wire.Signal, To: hubID, Session: s1, Packet: pkt})
	hub.recv()
	cl.send(wire.Msg{T: wire.Signal, To: hubID, Session: s2, Packet: pkt})
	hub.recv()
	hub.send(wire.Msg{T: wire.Signal, To: connID, Session: s1, Accept: true, Packet: pkt})
	if r := cl.recv(); len(r.ICE) != 2 {
		t.Fatalf("first: %+v", r.ICE)
	}
	hub.recv()
	hub.send(wire.Msg{T: wire.Signal, To: connID, Session: s2, Accept: true, Packet: pkt})
	if r := cl.recv(); len(r.ICE) != 2 || r.ICE[1].Username == "" || r.Limit != wire.LimitSessions {
		t.Fatalf("over the session cap should keep TURN and carry the limit: %+v", r)
	}
	if h := hub.recv(); h.Limit != wire.LimitSessions {
		t.Fatalf("hub not told: %+v", h)
	}
	cl.send(wire.Msg{T: wire.Signal, To: hubID, Session: s1, Packet: pkt})
	hub.recv()
	cl.send(wire.Msg{T: wire.Signal, To: hubID, Session: s1, Packet: pkt})
	if e := cl.recv(); e.Code != wire.ErrRate {
		t.Fatalf("rate: %+v", e)
	}
}

func TestBadMessages(t *testing.T) {
	_, url := newServer(t, Options{})
	cl, _ := clientConn(t, url)
	cl.send(wire.Msg{T: wire.Signal, To: "not-an-id", Session: newSession(), Packet: pkt})
	if e := cl.recv(); e.Code != wire.ErrBad {
		t.Fatalf("bad id: %+v", e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	big := make([]byte, wire.MaxMessage+10)
	_ = cl.ws.Write(ctx, websocket.MessageText, big)
	if _, _, err := cl.ws.Read(ctx); err == nil {
		t.Fatal("oversized message accepted")
	}
}

func TestLimiter(t *testing.T) {
	now := time.Unix(0, 0)
	l := newLimiter(2, func() time.Time { return now })
	if !l.allow("a") || !l.allow("a") || l.allow("a") || !l.allow("b") {
		t.Fatal("window")
	}
	now = now.Add(61 * time.Second)
	if !l.allow("a") {
		t.Fatal("not reset")
	}
}
