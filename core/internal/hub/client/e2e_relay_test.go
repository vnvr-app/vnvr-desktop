package client_test

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/identity"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// TestRealRelayTURNQuota runs against a real vnvr-relay with its dev TURN
// and a small monthly cap (docs/reference/relay-licence.md), e.g.
//
//	cd relay && TURN_SECRET=dev DEV_TURN=127.0.0.1:3478 DEV_TURN_IP=127.0.0.1 \
//	  LIMIT_TURN_BYTES_PER_GW_PER_MONTH=20KB USAGE_FILE=/tmp/usage.json go run ./cmd/vnvr-relay
//	VNVR_E2E_RELAY=ws://127.0.0.1:8090 go test ./internal/hub/client -run RealRelay -v
//
// The viewer is forced onto TURN: the first session connects through the
// relay's TURN and its bytes count against the Hub; once over the cap the
// relay still gives TURN with the limit, the viewer connects again, and the
// Hub sends the sub stream in place of the main one ("standard" quality).
func TestRealRelayTURNQuota(t *testing.T) {
	url := os.Getenv("VNVR_E2E_RELAY")
	if url == "" {
		t.Skip("set VNVR_E2E_RELAY to a vnvr-relay with DEV_TURN and a small LIMIT_TURN_BYTES_PER_GW_PER_MONTH")
	}
	v := fakes.NewMemVault()
	ck, _ := identity.Load(v, identity.ClientKey)
	h := newHub(t, ck.Public().(ed25519.PublicKey))
	h.mgr.Stop(proto.ReasonDisabled)
	h.relay.URL = url
	h.mgr.Start(h.key, url, "")
	waitFor := func(what string, within time.Duration, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(within)
		for time.Now().Before(deadline) {
			if ok() {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("timed out: %s", what)
	}
	waitFor("hub usage from the relay", 10*time.Second, func() bool { u, _, _ := h.mgr.Usage(); return u != nil })
	u, _, _ := h.mgr.Usage()
	t.Logf("before: %+v", *u)
	if u.Plan != proto.RelayPlanFree || u.TURNBytesCap == 0 || !u.Metered {
		t.Fatalf("relay is not set up with a metered cap: %+v", *u)
	}
	if u.TURNBytesUsed >= u.TURNBytesCap {
		t.Fatalf("already over the cap; delete the relay's USAGE_FILE and restart it")
	}

	cs := newClientWith(t, h, v, true)
	waitState(t, cs.c, "online", 20*time.Second)
	if st := cs.c.Status(); st.Path != "relay" {
		t.Fatalf("path %q, want relay (forced TURN)", st.Path)
	}
	// Traffic through TURN: list devices and events a few times.
	for i := 0; i < 20; i++ {
		var r map[string]any
		_ = cs.rpc.Call(t.Context(), "devices.list", struct{}{}, &r)
	}
	// Usage reaches the relay (dev TURN reports every second) and the Hub.
	waitFor("TURN bytes counted for the Hub", 15*time.Second, func() bool {
		h.mgr.AskUsage()
		time.Sleep(200 * time.Millisecond)
		u, _, _ := h.mgr.Usage()
		return u != nil && u.TURNBytesUsed >= u.TURNBytesCap
	})
	u, _, _ = h.mgr.Usage()
	t.Logf("after the relayed session: %+v", *u)

	// The owner ends the session; the viewer reconnects, still through TURN,
	// and live video comes at standard quality.
	old := h.mgr.List()
	for _, s := range old {
		h.mgr.Close(s.ID, proto.ReasonClosed)
	}
	waitFor("the viewer back online over the cap", 30*time.Second, func() bool {
		l := h.mgr.List()
		st := cs.c.Status()
		return len(l) == 1 && (len(old) == 0 || l[0].ID != old[0].ID) && st != nil && st.State == "online" && st.Path == "relay"
	})
	_, limit, _ := h.mgr.Usage()
	if limit != proto.RelayLimitQuota {
		t.Fatalf("hub limit %q", limit)
	}
	var lo rpc.LiveOpenResult
	if err := cs.rpc.Call(t.Context(), "live.open", rpc.LiveOpenParams{DeviceID: "r-d1", Channel: 1, Stream: model.StreamMain}, &lo); err != nil {
		t.Fatal(err)
	}
	if lo.Quality != proto.QualityStandard {
		t.Fatalf("over the cap: quality %q, want standard", lo.Quality)
	}
	t.Logf("over the cap: still viewable through TURN, quality %q", lo.Quality)

	// With VNVR_E2E_LICENCE_KEY (a key file from vnvr-licence keygen whose
	// public key the relay has in LICENCE_PUBLIC_KEY), a licence lifts the cap.
	keyFile := os.Getenv("VNVR_E2E_LICENCE_KEY")
	if keyFile == "" {
		return
	}
	b, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	seed, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(seed) != ed25519.SeedSize {
		t.Fatal("bad key file")
	}
	payload, _ := json.Marshal(proto.Licence{ID: "lic_e2e", Hub: proto.ID(h.key.Public().(ed25519.PublicKey)), Plan: "cloud",
		TURNBytes: 50e6, TURNSessions: 4, IssuedAt: time.Now().Unix(), Expires: time.Now().Add(time.Hour).Unix()})
	sig := ed25519.Sign(ed25519.NewKeyFromSeed(seed), append([]byte("vnvr-licence-v1\n"), payload...))
	lic := "vnvr1." + base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(sig)
	h.mgr.Start(h.key, url, lic)
	waitFor("cloud plan with the licence", 10*time.Second, func() bool {
		u, _, _ := h.mgr.Usage()
		return u != nil && u.Plan == proto.RelayPlanCloud && u.Licence == "ok"
	})
	u, _, _ = h.mgr.Usage()
	t.Logf("with licence: %+v", *u)
	waitState(t, cs.c, "online", 60*time.Second)
	if st := cs.c.Status(); st.Path != "relay" {
		t.Fatalf("path %q with licence", st.Path)
	}
}
