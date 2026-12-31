package peer_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/hubtest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/peer"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/relayclient"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/session"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

func dialTURN(t *testing.T, e *env) *session.Session {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s, err := session.Dial(ctx, session.Options{Key: e.cl, HubPub: e.hubKey.Public().(ed25519.PublicKey), Relay: e.relay.URL, Client: "test", ForceRelay: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func quality(t *testing.T, s *session.Session) string {
	t.Helper()
	var lo map[string]string
	if err := s.RPC.Call(t.Context(), "live.open", rpc.LiveOpenParams{DeviceID: "d1", Channel: 1, Stream: model.StreamMain}, &lo); err != nil {
		t.Fatal(err)
	}
	return lo["quality"]
}

// The relay gives no TURN and reports the Hub over its quota: the owner's own
// TURN connects both ends, at full quality.
func TestOwnTURN(t *testing.T) {
	own := hubtest.StartTURN(t)
	e := setupWith(t, store.HubClient{Role: "viewer"}, func(o *peer.Options) {
		o.OwnTURN = func(context.Context) []proto.ICEServer { return []proto.ICEServer{own} }
	})
	e.relay.Limit = proto.RelayLimitQuota
	s := dialTURN(t, e)
	if p, _ := s.Path(); p != "relay" {
		t.Fatalf("path %q", p)
	}
	if q := quality(t, s); q != "" {
		t.Fatalf("quality %q through the owner's own TURN", q)
	}
}

// Without servers from the owner's key the relay's are used, with its limit.
func TestOwnTURNFallsBackToRelay(t *testing.T) {
	e := setupWith(t, store.HubClient{Role: "viewer"}, func(o *peer.Options) {
		o.OwnTURN = func(context.Context) []proto.ICEServer { return nil }
	})
	e.relay.ICE = []proto.ICEServer{hubtest.StartTURN(t)}
	e.relay.Limit = proto.RelayLimitQuota
	if q := quality(t, dialTURN(t, e)); q != proto.QualityStandard {
		t.Fatalf("quality %q over the relay's quota", q)
	}
}

// A client that does not say it takes them gets no servers from the Hub.
func TestOwnTURNOldClient(t *testing.T) {
	var asked atomic.Int32
	e := setupWith(t, store.HubClient{Role: "viewer"}, func(o *peer.Options) {
		o.OwnTURN = func(context.Context) []proto.ICEServer {
			asked.Add(1)
			return []proto.ICEServer{{URLs: []string{"turn:192.0.2.1"}}}
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	c, err := relayclient.Dial(ctx, e.relay.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	hub := e.hubKey.Public().(ed25519.PublicKey)
	for _, takes := range []bool{false, true} {
		id := make([]byte, 16)
		_, _ = rand.Read(id)
		b, _ := json.Marshal(proto.Signal{Type: proto.SigConnect, Session: proto.B64(id), TS: time.Now().Unix(), OwnTURN: takes})
		p, err := proto.Seal(e.cl, hub, b, rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		pb, _ := json.Marshal(p)
		if err := c.Send(ctx, proto.RelayMsg{T: proto.RelaySignal, To: proto.ID(hub), Session: proto.B64(id), Packet: pb}); err != nil {
			t.Fatal(err)
		}
		m, err := c.Recv(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var ap proto.Packet
		var sig proto.Signal
		if err := json.Unmarshal(m.Packet, &ap); err != nil {
			t.Fatal(err)
		}
		pt, _, err := proto.Open(e.cl, &ap)
		if err != nil || json.Unmarshal(pt, &sig) != nil {
			t.Fatal("accept", err)
		}
		if sig.Type != proto.SigAccept || (len(sig.ICE) > 0) != takes || (asked.Load() > 0) != takes {
			t.Fatalf("takes %v: %+v, asked %d", takes, sig, asked.Load())
		}
	}
}
