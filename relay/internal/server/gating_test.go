package server

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/vnvr-app/vnvr-desktop/relay/internal/licence"
	"github.com/vnvr-app/vnvr-desktop/relay/internal/usage"
	"github.com/vnvr-app/vnvr-desktop/relay/internal/wire"
)

// serve runs s and returns its URL.
func serve(t *testing.T, s *Server) string {
	t.Helper()
	hs := httptest.NewServer(s)
	t.Cleanup(func() { s.Close(); hs.Close() })
	return hs.URL
}

// clientFrom is a client behind the proxy at address ip.
func clientFrom(t *testing.T, url, ip string) (*peer, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, strings.Replace(url, "http", "ws", 1)+wire.Path,
		&websocket.DialOptions{HTTPHeader: http.Header{"X-Forwarded-For": {ip}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.CloseNow() })
	p := &peer{t: t, ws: ws}
	p.recv()
	p.send(wire.Msg{T: wire.Client})
	return p, p.recv().Conn
}

// stunOnly says the answer has STUN and no credentials at all.
func stunOnly(ice []wire.ICEServer) bool {
	return len(ice) == 1 && ice[0].Username == "" && ice[0].Credential == "" && ice[0].URLs[0] == "stun:turn.test:3478"
}

func TestTURNRequireLicence(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	paidPub, paidKey, _ := ed25519.GenerateKey(rand.Reader)
	freePub, freeKey, _ := ed25519.GenerateKey(rand.Reader)
	st, _ := usage.Open("", clock)
	_, url := newServer(t, Options{TURNRequireLicence: true, TURNBytesPerHubPerMonth: 1000, TURNSessionsPerHub: 2,
		Usage: st, Metered: true, Now: clock, RevokedLicences: map[string]bool{"lic_bad": true},
		LicenceKeys: []ed25519.PublicKey{paidPub}, FreeLicenceKeys: []ed25519.PublicKey{freePub}})
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	hubID := wire.ID(key.Public().(ed25519.PublicKey))
	sign := func(k ed25519.PrivateKey, id, plan string, bytes int64, sessions int) string {
		tok, err := licence.Sign(k, licence.Claims{ID: id, Hub: hubID, Plan: plan, TURNBytes: bytes, TURNSessions: sessions, Expires: now.Add(time.Hour).Unix()})
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}

	// No licence, or one that does not count: STUN only, for both sides.
	for _, tok := range []string{"", "vnvr1.xx.yy", sign(freeKey, "lic_bad", "free", 0, 0)} {
		hub, _ := hubWith(t, url, key, tok)
		c, h := accept(t, url, hubID, hub)
		if !stunOnly(c.ICE) || !stunOnly(h.ICE) || c.Limit != "" || h.T != wire.ICE {
			t.Fatalf("licence %q: client %+v hub %+v", tok, c, h)
		}
		hub.ws.CloseNow()
	}

	// A free key is the free plan whatever it claims, capped by the relay.
	for _, claims := range []struct {
		bytes    int64
		sessions int
	}{{0, 0}, {1e12, 100}} {
		hub, u := hubWith(t, url, key, sign(freeKey, "free_1", "cloud", claims.bytes, claims.sessions))
		if u.Licence != "ok" || u.Plan != wire.PlanFree || u.TURNBytesCap != 1000 || u.TURNSessionsCap != 2 {
			t.Fatalf("free licence claiming %+v: %+v", claims, u)
		}
		hub.ws.CloseNow()
	}
	// Lower claims than the relay's maxima stand.
	hub, u := hubWith(t, url, key, sign(freeKey, "free_1", "free", 500, 1))
	if u.TURNBytesCap != 500 || u.TURNSessionsCap != 1 {
		t.Fatalf("lower claims: %+v", u)
	}

	// Concurrent sessions are a hard cap on the free plan.
	c1, _ := accept(t, url, hubID, hub)
	if len(c1.ICE) != 2 || c1.ICE[1].Username == "" || c1.Limit != "" {
		t.Fatalf("first session: %+v", c1)
	}
	c2, h2 := accept(t, url, hubID, hub)
	if !stunOnly(c2.ICE) || !stunOnly(h2.ICE) || c2.Limit != wire.LimitSessions || h2.Limit != wire.LimitSessions {
		t.Fatalf("over the session cap: client %+v hub %+v", c2, h2)
	}
	hub.ws.CloseNow()

	// So are the monthly bytes.
	st.Add(hubID, 1000)
	hub, _ = hubWith(t, url, key, sign(freeKey, "free_1", "free", 0, 0))
	c, h := accept(t, url, hubID, hub)
	if !stunOnly(c.ICE) || !stunOnly(h.ICE) || c.Limit != wire.LimitQuota || h.Limit != wire.LimitQuota {
		t.Fatalf("over the byte cap: client %+v hub %+v", c, h)
	}
	hub.ws.CloseNow()

	// The paid plan stays soft: TURN, with the limit word.
	hub, u = hubWith(t, url, key, sign(paidKey, "lic_1", "cloud", 500, 8))
	if u.Plan != wire.PlanCloud || u.TURNBytesCap != 500 || u.TURNSessionsCap != 8 {
		t.Fatalf("paid: %+v", u)
	}
	c, _ = accept(t, url, hubID, hub)
	if len(c.ICE) != 2 || c.ICE[1].Username == "" || c.Limit != wire.LimitQuota {
		t.Fatalf("paid over quota: %+v", c)
	}
	// It expires while connected: no TURN any more.
	now = now.Add(2 * time.Hour)
	if c, _ := accept(t, url, hubID, hub); !stunOnly(c.ICE) || c.Limit != "" {
		t.Fatalf("expired licence: %+v", c)
	}
}

// gateProvider is Cloudflare for gating: it counts what was asked of it.
type gateProvider struct{ asked int }

func (f *gateProvider) ICEServers(context.Context, string) ([]wire.ICEServer, error) {
	f.asked++
	return []wire.ICEServer{{URLs: []string{"turn:cf.test:3478"}, Username: "u", Credential: "c"}}, nil
}
func (f *gateProvider) STUNURLs() []string { return []string{"stun:cf.test:3478"} }

func TestProviderObeysLicence(t *testing.T) {
	pub, lkey, _ := ed25519.GenerateKey(rand.Reader)
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	hubID := wire.ID(key.Public().(ed25519.PublicKey))
	p := &gateProvider{}
	st, _ := usage.Open("", time.Now)
	s := New(Options{TURNProvider: p, TURNRequireLicence: true, FreeLicenceKeys: []ed25519.PublicKey{pub},
		TURNBytesPerHubPerMonth: 1000, Usage: st, Metered: true})
	url := serve(t, s)
	hub, _ := hubWith(t, url, key, "")
	// No TURN_URLS: the STUN is the provider's, and it is not asked for TURN.
	c, _ := accept(t, url, hubID, hub)
	if len(c.ICE) != 1 || c.ICE[0].URLs[0] != "stun:cf.test:3478" || c.ICE[0].Username != "" || p.asked != 0 {
		t.Fatalf("unlicensed: %+v asked %d", c.ICE, p.asked)
	}
	hub.ws.CloseNow()
	tok, _ := licence.Sign(lkey, licence.Claims{ID: "free_1", Hub: hubID, Plan: "free", Expires: time.Now().Add(time.Hour).Unix()})
	hub, _ = hubWith(t, url, key, tok)
	if c, _ := accept(t, url, hubID, hub); len(c.ICE) != 1 || c.ICE[0].Username != "u" || p.asked != 1 {
		t.Fatalf("free licence: %+v asked %d", c.ICE, p.asked)
	}
	st.Add(hubID, 1000)
	if c, _ := accept(t, url, hubID, hub); len(c.ICE) != 1 || c.ICE[0].Username != "" || c.Limit != wire.LimitQuota || p.asked != 1 {
		t.Fatalf("over quota: %+v asked %d", c, p.asked)
	}
}

func TestStrangersCannotLockOutAHub(t *testing.T) {
	_, url := newServer(t, Options{SignalPerIPPerMin: 30, SignalPerHubPerMin: 16, TrustProxy: true})
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	hubID := wire.ID(key.Public().(ed25519.PublicKey))
	hub := hubConn(t, url, key)
	send := func(cl *peer) {
		cl.send(wire.Msg{T: wire.Signal, To: hubID, Session: newSession(), Packet: pkt})
	}

	// The owner's phone connects and is accepted.
	phone, phoneID := clientFrom(t, url, "198.51.100.7")
	sess := newSession()
	phone.send(wire.Msg{T: wire.Signal, To: hubID, Session: sess, Packet: pkt})
	hub.recv()
	hub.send(wire.Msg{T: wire.Signal, To: phoneID, Session: sess, Accept: true, Packet: pkt})
	phone.recv()
	hub.recv()

	// One stranger gets only its own share (5) of the Hub's budget.
	a, _ := clientFrom(t, url, "203.0.113.1")
	for range 5 {
		send(a)
		hub.recv()
	}
	send(a)
	if e := a.recv(); e.Code != wire.ErrRate {
		t.Fatalf("one address: %+v", e)
	}
	// Several together fill the strangers' budget (16: the phone's first
	// message, 5 above, 10 here), not the phone's.
	for _, ip := range []string{"203.0.113.2", "203.0.113.3"} {
		c, _ := clientFrom(t, url, ip)
		for range 5 {
			send(c)
			hub.recv()
		}
	}
	e, _ := clientFrom(t, url, "203.0.113.5")
	send(e)
	if m := e.recv(); m.Code != wire.ErrRate {
		t.Fatalf("strangers' budget: %+v", m)
	}
	send(phone)
	if m := hub.recv(); m.T != wire.Signal {
		t.Fatalf("the accepted phone is locked out: %+v", m)
	}
	// The Hub can still answer.
	hub.send(wire.Msg{T: wire.UsageMsg})
	if m := hub.recv(); m.T != wire.UsageMsg {
		t.Fatalf("hub: %+v", m)
	}
}

func TestIPKey(t *testing.T) {
	for in, want := range map[string]string{
		"203.0.113.9":          "203.0.113.9",
		"::ffff:203.0.113.9":   "203.0.113.9",
		"2001:db8:1:2:aaaa::1": "2001:db8:1:2::/64",
		"2001:db8:1:2:bbbb::2": "2001:db8:1:2::/64",
		"pipe":                 "pipe",
	} {
		if got := ipKey(in); got != want {
			t.Errorf("ipKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSignalRequireLicence(t *testing.T) {
	pub, lkey, _ := ed25519.GenerateKey(rand.Reader)
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	hubID := wire.ID(key.Public().(ed25519.PublicKey))
	s := New(Options{SignalRequireLicence: true, FreeLicenceKeys: []ed25519.PublicKey{pub},
		RevokedLicences: map[string]bool{"lic_bad": true}})
	url := serve(t, s)
	sign := func(id string, exp time.Time) string {
		tok, err := licence.Sign(lkey, licence.Claims{ID: id, Hub: hubID, Plan: "free", Expires: exp.Unix()})
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	online := func() int {
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.hubs)
	}
	for _, tok := range []string{"", "vnvr1.xx.yy", sign("lic_bad", time.Now().Add(time.Hour)), sign("free_1", time.Now().Add(-time.Hour))} {
		if refusedHub(t, url, key, tok) != true || online() != 0 {
			t.Fatalf("licence %q was let in", tok)
		}
	}
	hub, _ := hubWith(t, url, key, sign("free_1", time.Now().Add(time.Hour)))
	if c, _ := accept(t, url, hubID, hub); c.T != wire.Signal {
		t.Fatalf("licensed hub: %+v", c)
	}
}

// refusedHub says the relay did not answer ready to this Hub.
func refusedHub(t *testing.T, url string, key ed25519.PrivateKey, lic string) bool {
	t.Helper()
	p := dial(t, url)
	nonce, _ := wire.UnB64(p.recv().Nonce, 32)
	p.send(wire.Msg{T: wire.Auth, PK: wire.B64(key.Public().(ed25519.PublicKey)),
		Sig: wire.B64(ed25519.Sign(key, wire.AuthSigned(nonce))), Licence: lic})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, b, err := p.ws.Read(ctx)
	var m wire.Msg
	return err != nil || json.Unmarshal(b, &m) != nil || m.T != wire.Ready
}
