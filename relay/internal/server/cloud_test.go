package server

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/relay/internal/licence"
	"github.com/vnvr-app/vnvr-desktop/relay/internal/usage"
	"github.com/vnvr-app/vnvr-desktop/relay/internal/wire"
)

// hubWith authenticates a hub, optionally with a licence, and returns the
// usage in its ready message.
func hubWith(t *testing.T, url string, key ed25519.PrivateKey, lic string) (*peer, wire.Usage) {
	t.Helper()
	p := dial(t, url)
	ch := p.recv()
	nonce, _ := wire.UnB64(ch.Nonce, 32)
	p.send(wire.Msg{T: wire.Auth, PK: wire.B64(key.Public().(ed25519.PublicKey)),
		Sig: wire.B64(ed25519.Sign(key, wire.AuthSigned(nonce))), Licence: lic})
	r := p.recv()
	if r.T != wire.Ready || r.Usage == nil {
		t.Fatalf("ready %+v", r)
	}
	return p, *r.Usage
}

// accept runs one connect/accept exchange and returns what the client got.
func accept(t *testing.T, url, hubID string, hub *peer) (wire.Msg, wire.Msg) {
	t.Helper()
	cl, connID := clientConn(t, url)
	sess := newSession()
	cl.send(wire.Msg{T: wire.Signal, To: hubID, Session: sess, Packet: pkt})
	hub.recv()
	hub.send(wire.Msg{T: wire.Signal, To: connID, Session: sess, Accept: true, Packet: pkt})
	return cl.recv(), hub.recv()
}

func TestMonthlyTURNQuota(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st, _ := usage.Open("", clock)
	_, url := newServer(t, Options{TURNBytesPerHubPerMonth: 1000, Usage: st, Metered: true, Now: clock})
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	hubID := wire.ID(key.Public().(ed25519.PublicKey))
	hub, u := hubWith(t, url, key, "")
	if u.Plan != wire.PlanFree || u.TURNBytesCap != 1000 || !u.Metered || u.Licence != "" ||
		u.ResetAt != time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).Unix() || u.PeriodStart != time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Unix() {
		t.Fatalf("usage %+v", u)
	}
	// Under the cap: TURN, and the usage of the TURN username lands on the hub.
	c, _ := accept(t, url, hubID, hub)
	if len(c.ICE) != 2 || c.Limit != "" {
		t.Fatalf("under cap %+v", c)
	}
	st.Add(HubOf(c.ICE[1].Username), 999)
	if c, _ := accept(t, url, hubID, hub); len(c.ICE) != 2 {
		t.Fatalf("999/1000 %+v", c)
	}
	st.Add(hubID, 1)
	c, h := accept(t, url, hubID, hub)
	// Over the cap: still TURN (always viewable), with the limit so the hub
	// sends relayed video at standard quality.
	if len(c.ICE) != 2 || c.ICE[1].Username == "" || c.Limit != wire.LimitQuota || h.Limit != wire.LimitQuota || len(h.ICE) != 2 {
		t.Fatalf("over cap should keep TURN and carry the limit: client %+v hub %+v", c, h)
	}
	// The hub asks for its usage.
	hub.send(wire.Msg{T: wire.UsageMsg})
	if r := hub.recv(); r.T != wire.UsageMsg || r.Usage == nil || r.Usage.TURNBytesUsed != 1000 {
		t.Fatalf("usage reply %+v", r)
	}
	// A new month resets it.
	now = now.AddDate(0, 0, 15)
	if c, _ := accept(t, url, hubID, hub); len(c.ICE) != 2 || c.Limit != "" {
		t.Fatalf("new month %+v", c)
	}
}

func TestByteCapNeedsMetering(t *testing.T) {
	_, url := newServer(t, Options{TURNBytesPerHubPerMonth: 1000})
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	_, u := hubWith(t, url, key, "")
	if u.Plan != wire.PlanUnlimited || u.TURNBytesCap != 0 || u.Metered {
		t.Fatalf("unmetered relay cannot promise a cap: %+v", u)
	}
}

func TestClientCannotAskUsage(t *testing.T) {
	_, url := newServer(t, Options{})
	cl, _ := clientConn(t, url)
	cl.send(wire.Msg{T: wire.UsageMsg})
	if e := cl.recv(); e.T != wire.Error || e.Code != wire.ErrBad {
		t.Fatalf("client got %+v", e)
	}
}

func TestLicence(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	vpub, vkey, _ := ed25519.GenerateKey(rand.Reader)
	_, otherKey, _ := ed25519.GenerateKey(rand.Reader)
	st, _ := usage.Open("", clock)
	_, url := newServer(t, Options{TURNBytesPerHubPerMonth: 1000, TURNSessionsPerHub: 1, Usage: st, Metered: true,
		LicenceKeys: []ed25519.PublicKey{vpub}, RevokedLicences: map[string]bool{"lic_bad": true}, Now: clock})
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	hubID := wire.ID(key.Public().(ed25519.PublicKey))
	sign := func(k ed25519.PrivateKey, hub string, exp time.Time) string {
		tok, err := licence.Sign(k, licence.Claims{ID: "lic_1", Hub: hub, Plan: "cloud", TURNBytes: 5000, TURNSessions: 3, Expires: exp.Unix()})
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	for _, tc := range []struct {
		name, tok, status, plan string
	}{
		{"good", sign(vkey, hubID, now.Add(time.Hour)), "ok", wire.PlanCloud},
		{"forged", sign(otherKey, hubID, now.Add(time.Hour)), "invalid", wire.PlanFree},
		{"other hub", sign(vkey, "aaaaaaaaaaaaaaaa", now.Add(time.Hour)), "wrong_hub", wire.PlanFree},
		{"expired", sign(vkey, hubID, now.Add(-time.Hour)), "expired", wire.PlanFree},
		{"garbage", "vnvr1.xx.yy", "invalid", wire.PlanFree},
		{"revoked", func() string {
			tok, _ := licence.Sign(vkey, licence.Claims{ID: "lic_bad", Hub: hubID, Plan: "cloud", Expires: now.Add(time.Hour).Unix()})
			return tok
		}(), "revoked", wire.PlanFree},
	} {
		hub, u := hubWith(t, url, key, tc.tok)
		if u.Licence != tc.status || u.Plan != tc.plan {
			t.Fatalf("%s: %+v", tc.name, u)
		}
		if tc.plan == wire.PlanCloud && (u.TURNBytesCap != 5000 || u.TURNSessionsCap != 3 || u.LicenceID != "lic_1") {
			t.Fatalf("%s caps: %+v", tc.name, u)
		}
		hub.ws.CloseNow()
	}
	// The licence raises the cap: 2000 bytes is over the free 1000, not the licence's 5000.
	st.Add(hubID, 2000)
	hub, _ := hubWith(t, url, key, sign(vkey, hubID, now.Add(time.Hour)))
	if c, _ := accept(t, url, hubID, hub); len(c.ICE) != 2 || c.Limit != "" {
		t.Fatalf("licensed hub limited: %+v", c)
	}
	// It runs out while the hub stays connected: back to free limits.
	now = now.Add(2 * time.Hour)
	c, _ := accept(t, url, hubID, hub)
	if c.Limit != wire.LimitQuota {
		t.Fatalf("expired licence still honoured: %+v", c)
	}
	hub.send(wire.Msg{T: wire.UsageMsg})
	if r := hub.recv(); r.Usage.Licence != "expired" || r.Usage.Plan != wire.PlanFree {
		t.Fatalf("usage after expiry %+v", r.Usage)
	}
}

func TestLicenceOnRelayWithoutKeys(t *testing.T) {
	_, url := newServer(t, Options{})
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	_, u := hubWith(t, url, key, "vnvr1.anything.at-all")
	if u.Licence != "unsupported" || u.Plan != wire.PlanUnlimited {
		t.Fatalf("self-hosted relay: %+v", u)
	}
}

func TestHubOf(t *testing.T) {
	u := Username(time.Unix(1700000000, 0), "abcdefghijklmnop", "c2Vzc2lvbi1pZC0xMjM0NQ")
	if u != "1700000000:abcdefghijklmnop.c2Vzc2lvbi1pZC0xMjM0NQ" || HubOf(u) != "abcdefghijklmnop" {
		t.Fatal(u)
	}
	for _, bad := range []string{"", "1700000000", "1700000000:session-only", "1700000000:ABCDEFGHIJKLMNOP.x", "x:short.y"} {
		if HubOf(bad) != "" {
			t.Fatalf("HubOf(%q)", bad)
		}
	}
}
