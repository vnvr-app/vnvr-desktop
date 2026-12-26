package client_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/client"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/hubtest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/identity"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/peer"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
)

// ---- Hub side: a few handlers, tracks and an endless fMP4 source ----

type hubApp struct {
	mu     sync.Mutex
	tracks map[string]app.TrackInfo
	n      int
	asked  []model.StreamKind // the stream of each live.open the Hub app got
}

func (f *hubApp) Track(id string) (app.TrackInfo, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.tracks[id]
	return t, ok
}
func (f *hubApp) TracksOf(s uint64) []app.TrackInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []app.TrackInfo
	for _, t := range f.tracks {
		if t.Session == s {
			out = append(out, t)
		}
	}
	return out
}
func (f *hubApp) CloseTrack(id string, _ uint64) { f.mu.Lock(); delete(f.tracks, id); f.mu.Unlock() }

type media struct{}
type mstream struct{ n int }

func (media) MSE(context.Context, string, string) (stream.MSEStream, error) { return &mstream{}, nil }
func (m *mstream) Mime() string                                             { return `video/mp4; codecs="hvc1.1.6.L153.B0"` }
func (m *mstream) Close()                                                   {}
func (m *mstream) Next(ctx context.Context) ([]byte, error) {
	m.n++
	if m.n > 1 {
		select {
		case <-time.After(5 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	b := make([]byte, 20<<10+m.n)
	b[0] = byte(m.n)
	return b, nil
}

type hubSide struct {
	relay *hubtest.Relay
	mgr   *peer.Manager
	st    *store.SQLite
	key   ed25519.PrivateKey
	app   *hubApp
}

func newHub(t *testing.T, clientPub ed25519.PublicKey) *hubSide {
	h := &hubSide{relay: hubtest.NewRelay(), app: &hubApp{tracks: map[string]app.TrackInfo{}}}
	t.Cleanup(h.relay.Close)
	var err error
	h.st, err = store.OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.st.Close() })
	_, h.key, _ = ed25519.GenerateKey(rand.Reader)
	_ = h.st.PutHubClient(context.Background(), store.HubClient{ID: proto.ID(clientPub), Pub: clientPub, Name: "Laptop",
		Platform: "desktop", Role: "operator", PairedAt: time.Now()})
	_ = h.st.PutDevice(context.Background(), model.Device{ID: "d1", Name: "NVR"})
	ev, _ := h.st.PutEvent(context.Background(), model.Event{DeviceID: "d1", Channel: 1, Kind: "motion", Start: time.Now().Add(-time.Minute)})
	srv := rpc.NewServer(rpc.ServerOptions{Token: "x"})
	t.Cleanup(func() { srv.Close() })
	srv.Handle("devices.list", func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		return rpc.DevicesListResult{Devices: []model.Device{{ID: "d1", Name: "NVR", Host: "192.0.2.10",
			Channels: []model.Channel{{Index: 1, Online: true}}, Capabilities: []string{"playback"}}}}, nil
	})
	srv.Handle("live.open", func(_ context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
		var p rpc.LiveOpenParams
		_ = json.Unmarshal(raw, &p)
		if p.DeviceID != "d1" {
			return nil, rpc.NewError(rpc.CodeNotFound, "Device not found")
		}
		h.app.mu.Lock()
		h.app.asked = append(h.app.asked, p.Stream)
		if p.Channel == 9 && p.Stream == model.StreamSub {
			h.app.mu.Unlock()
			return nil, rpc.NewError(rpc.CodeNotFound, "No sub stream")
		}
		h.app.n++
		id := fmt.Sprintf("h%d", h.app.n)
		h.app.tracks[id] = app.TrackInfo{ID: id, Stream: "s", DeviceID: "d1", Channel: p.Channel, Session: x.ID}
		h.app.mu.Unlock()
		return rpc.LiveOpenResult{Ticket: stream.Ticket{TrackID: id}, Codec: "h265"}, nil
	})
	srv.Handle("live.close", func(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
		var p rpc.LiveCloseParams
		_ = json.Unmarshal(raw, &p)
		h.app.CloseTrack(p.TrackID, 0)
		return struct{}{}, nil
	})
	srv.Handle("events.list", func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		return rpc.EventsListResult{Events: []model.Event{ev}}, nil
	})
	srv.Handle("events.snapshot", func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		return rpc.SnapshotResult{Mime: "image/jpeg", Data: []byte{0xff, 0xd8}}, nil
	})
	h.mgr = peer.New(peer.Options{RPC: srv, Tracks: h.app, Media: media{}, Store: h.st, HubName: func() string { return "Nhà" }})
	h.mgr.Start(h.key, h.relay.URL, "")
	t.Cleanup(func() { h.mgr.Stop(proto.ReasonDisabled) })
	return h
}

// ---- client side: the real gateway and routing in front of local handlers ----

type upstream struct{}

func (upstream) Endpoint() (stream.Endpoint, error) { return stream.Endpoint{}, stream.ErrNotRunning }

type clientSide struct {
	c   *client.Client
	rpc *rpc.Client
	gw  *stream.HTTPGateway
}

func newClient(t *testing.T, h *hubSide, v *fakes.MemVault) *clientSide {
	return newClientWith(t, h, v, false)
}

func newClientWith(t *testing.T, h *hubSide, v *fakes.MemVault, forceRelay bool) *clientSide {
	srv := rpc.NewServer(rpc.ServerOptions{Token: "tok"})
	srv.Handle("devices.list", func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		return rpc.DevicesListResult{Devices: []model.Device{{ID: "abc234", Name: "Local camera"}}}, nil
	})
	srv.Handle("events.list", func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		return rpc.EventsListResult{Events: []model.Event{}}, nil
	})
	srv.Handle("live.close", func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		return nil, rpc.NewError(rpc.CodeNotFound, "Track not found")
	})
	srv.Handle("events.snapshot", func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		return nil, rpc.NewError(rpc.CodeNotFound, "No picture for this event")
	})
	srv.Handle("live.open", func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		return nil, rpc.NewError(rpc.CodeNotFound, "Device not found")
	})
	srv.Handle("ai.settings.set", func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		return struct{}{}, nil
	})
	gw, err := stream.NewGateway(upstream{}, stream.GatewayOptions{Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gw.Shutdown(context.Background()) })
	cl := client.New(client.Options{RPC: srv, Gateway: gw, Vault: v, Version: "test", ForceRelay: forceRelay})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { srv.Close() })
	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	rc := rpc.NewClient(conn, nil)
	if err := rc.Call(context.Background(), "hello", rpc.HelloParams{Proto: 1, Token: "tok"}, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Stop)
	pub := h.key.Public().(ed25519.PublicKey)
	cl.Start(context.Background(), hub.RemoteLink{HubID: proto.ID(pub), HubPub: proto.B64(pub), HubName: "Nhà", Relay: h.relay.URL, Role: proto.RoleOperator})
	return &clientSide{c: cl, rpc: rc, gw: gw}
}

func waitState(t *testing.T, c *client.Client, want string, within time.Duration) {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if st := c.Status(); st != nil && st.State == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("state %+v, want %s", c.Status(), want)
}

func TestConnectToHub(t *testing.T) {
	v := fakes.NewMemVault()
	ck, err := identity.Load(v, identity.ClientKey)
	if err != nil {
		t.Fatal(err)
	}
	h := newHub(t, ck.Public().(ed25519.PublicKey))
	cs := newClient(t, h, v)
	waitState(t, cs.c, "online", 10*time.Second)
	st := cs.c.Status()
	if st.Name != "Nhà" || st.Role != "operator" || (st.Path != "lan" && st.Path != "p2p") {
		t.Fatalf("status %+v", st)
	}
	ctx := context.Background()

	// The Hub's devices join the local list.
	var dl rpc.DevicesListResult
	for i := 0; i < 100; i++ {
		_ = cs.rpc.Call(ctx, "devices.list", struct{}{}, &dl)
		if len(dl.Devices) == 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(dl.Devices) != 2 || dl.Devices[1].ID != "r-d1" || dl.Devices[1].Remote == nil || dl.Devices[1].Remote.HubName != "Nhà" || dl.Devices[1].Host != "" {
		t.Fatalf("devices %+v", dl.Devices)
	}

	// Local-only methods refuse remote devices.
	err = cs.rpc.Call(ctx, "ai.settings.set", map[string]any{"deviceId": "r-d1", "channel": 1, "enabled": true}, nil)
	var re *rpc.Error
	if !errors.As(err, &re) || re.Code != rpc.CodeUnsupported {
		t.Fatalf("ai on remote: %v", err)
	}

	// Live view of a remote channel through the local gateway.
	var lo rpc.LiveOpenResult
	if err := cs.rpc.Call(ctx, "live.open", rpc.LiveOpenParams{DeviceID: "r-d1", Channel: 1, Stream: model.StreamSub}, &lo); err != nil {
		t.Fatal(err)
	}
	if lo.Codec != "h265" || lo.WebRTCURL != "" || !strings.HasPrefix(lo.MSEURL, "ws://127.0.0.1:") {
		t.Fatalf("ticket %+v", lo)
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(wctx, lo.MSEURL+"?token="+lo.Token, nil)
	if err != nil {
		t.Fatal(err)
	}
	ws.SetReadLimit(1 << 20)
	_ = ws.Write(wctx, websocket.MessageText, []byte(`{"type":"mse","value":"hvc1.1.6.L153.B0"}`))
	typ, b, err := ws.Read(wctx)
	if err != nil || typ != websocket.MessageText || !strings.Contains(string(b), "hvc1") {
		t.Fatalf("mime: %v %s", err, b)
	}
	for i := 1; i <= 5; i++ {
		typ, b, err := ws.Read(wctx)
		if err != nil || typ != websocket.MessageBinary || b[0] != byte(i) || len(b) != 20<<10+i {
			t.Fatalf("fragment %d: %v %d", i, err, len(b))
		}
	}
	// The token works once.
	if _, _, err := websocket.Dial(wctx, lo.MSEURL+"?token="+lo.Token, nil); err == nil {
		t.Fatal("ticket reused")
	}
	if list := h.mgr.List(); len(list) != 1 || len(list[0].Tracks) != 1 {
		t.Fatalf("hub sessions %+v", list)
	}
	if err := cs.rpc.Call(ctx, "live.close", rpc.LiveCloseParams{TrackID: lo.TrackID}, nil); err != nil {
		t.Fatal(err)
	}
	ws.CloseNow()
	time.Sleep(100 * time.Millisecond)
	if list := h.mgr.List(); len(list) != 1 || len(list[0].Tracks) != 0 {
		t.Fatalf("track not closed on the Hub: %+v", list)
	}

	// Events: merged list with r- ids and a local negative id for pictures.
	var el rpc.EventsListResult
	if err := cs.rpc.Call(ctx, "events.list", rpc.EventsListParams{From: time.Now().Add(-time.Hour), To: time.Now()}, &el); err != nil {
		t.Fatal(err)
	}
	if len(el.Events) != 1 || el.Events[0].DeviceID != "r-d1" || el.Events[0].ID >= 0 {
		t.Fatalf("events %+v", el.Events)
	}
	var snap rpc.SnapshotResult
	if err := cs.rpc.Call(ctx, "events.snapshot", rpc.EventsSnapshotParams{ID: el.Events[0].ID}, &snap); err != nil || snap.Mime != "image/jpeg" {
		t.Fatalf("snapshot %v", err)
	}

	// Revoke on the Hub: the client knows within 2 s and stops.
	id := proto.ID(ck.Public().(ed25519.PublicKey))
	_ = h.st.DeleteHubClient(ctx, id)
	h.mgr.CloseClient(id, proto.ReasonRevoked)
	waitState(t, cs.c, "revoked", 2*time.Second)
	if err := cs.rpc.Call(ctx, "devices.list", struct{}{}, &dl); err != nil || len(dl.Devices) != 1 {
		t.Fatalf("after revoke: %v %+v", err, dl.Devices)
	}
}

func TestReconnect(t *testing.T) {
	v := fakes.NewMemVault()
	ck, _ := identity.Load(v, identity.ClientKey)
	h := newHub(t, ck.Public().(ed25519.PublicKey))
	cs := newClient(t, h, v)
	waitState(t, cs.c, "online", 10*time.Second)
	// The owner ends the session: the client reconnects by itself.
	list := h.mgr.List()
	h.mgr.Close(list[0].ID, proto.ReasonClosed)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if l := h.mgr.List(); len(l) == 1 && l[0].ID != list[0].ID {
			waitState(t, cs.c, "online", 5*time.Second)
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no new session: %+v", h.mgr.List())
}

// TestAlwaysViewable: the Hub is over its plan's TURN cap. The relay still
// gives TURN with the limit (docs/reference/relay-licence.md): a viewer that can only go
// through TURN connects, and the Hub sends the sub stream in place of the
// main one, saying "standard". Without the limit the main stream is sent.
func TestAlwaysViewable(t *testing.T) {
	for _, tc := range []struct {
		name    string
		limit   string
		ask     model.StreamKind
		want    model.StreamKind
		quality string
	}{
		{"over the byte cap", proto.RelayLimitQuota, model.StreamMain, model.StreamSub, proto.QualityStandard},
		{"over the session cap", proto.RelayLimitSessions, model.StreamMain, model.StreamSub, proto.QualityStandard},
		{"sub asked anyway", proto.RelayLimitQuota, model.StreamSub, model.StreamSub, ""},
		{"under the caps", "", model.StreamMain, model.StreamMain, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := fakes.NewMemVault()
			ck, _ := identity.Load(v, identity.ClientKey)
			h := newHub(t, ck.Public().(ed25519.PublicKey))
			h.relay.ICE = []proto.ICEServer{hubtest.StartTURN(t)}
			h.relay.Limit = tc.limit
			cs := newClientWith(t, h, v, true)
			waitState(t, cs.c, "online", 20*time.Second)
			if st := cs.c.Status(); st.Path != "relay" {
				t.Fatalf("path %q, want relay", st.Path)
			}
			var lo rpc.LiveOpenResult
			if err := cs.rpc.Call(t.Context(), "live.open", rpc.LiveOpenParams{DeviceID: "r-d1", Channel: 1, Stream: tc.ask}, &lo); err != nil {
				t.Fatal(err)
			}
			h.app.mu.Lock()
			asked := h.app.asked
			h.app.mu.Unlock()
			if len(asked) != 1 || asked[0] != tc.want || lo.Quality != tc.quality {
				t.Fatalf("hub opened %v, quality %q; want %s, %q", asked, lo.Quality, tc.want, tc.quality)
			}
			if _, limit, at := h.mgr.Usage(); limit != tc.limit || (tc.limit != "" && at.IsZero()) {
				t.Fatalf("hub limit %q %v", limit, at)
			}
		})
	}
}

// directSession connects a viewer to a Hub over the cap on a path the Hub
// too sees as direct. Both run on this machine, and with more than one network
// interface the system may rewrite the viewer's address between them (Docker's
// NAT rule, as on CI runners). The Hub then sees a peer-reflexive candidate,
// which it rightly counts as possibly relayed, so connect again.
func directSession(t *testing.T) (*hubSide, *clientSide) {
	t.Helper()
	for range 20 {
		v := fakes.NewMemVault()
		ck, _ := identity.Load(v, identity.ClientKey)
		h := newHub(t, ck.Public().(ed25519.PublicKey))
		h.relay.Limit = proto.RelayLimitQuota
		cs := newClientWith(t, h, v, false)
		waitState(t, cs.c, "online", 20*time.Second)
		// The Hub learns its path a moment after the viewer is online.
		path := ""
		for deadline := time.Now().Add(5 * time.Second); path == "" && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if l := h.mgr.List(); len(l) == 1 {
				path = l[0].Path
			}
		}
		if path == "lan" {
			return h, cs
		}
		t.Logf("Hub path %q, connecting again", path)
		cs.c.Stop()
	}
	t.Fatal("no session the Hub sees as direct")
	return nil, nil
}

// TestDirectKeepsHD: over the cap, a session on a direct (here LAN) path
// costs no TURN and keeps the main stream.
func TestDirectKeepsHD(t *testing.T) {
	h, cs := directSession(t)
	if st := cs.c.Status(); st.Path != "lan" {
		t.Fatalf("path %q, want lan", st.Path)
	}
	var lo rpc.LiveOpenResult
	if err := cs.rpc.Call(t.Context(), "live.open", rpc.LiveOpenParams{DeviceID: "r-d1", Channel: 1, Stream: model.StreamMain}, &lo); err != nil {
		t.Fatal(err)
	}
	h.app.mu.Lock()
	asked := h.app.asked
	h.app.mu.Unlock()
	if len(asked) != 1 || asked[0] != model.StreamMain || lo.Quality != "" {
		t.Fatalf("hub opened %v, quality %q", asked, lo.Quality)
	}
}

// TestStandardFallsBackToMain: a channel without a sub stream is still
// shown, from its main stream.
func TestStandardFallsBackToMain(t *testing.T) {
	v := fakes.NewMemVault()
	ck, _ := identity.Load(v, identity.ClientKey)
	h := newHub(t, ck.Public().(ed25519.PublicKey))
	h.relay.ICE = []proto.ICEServer{hubtest.StartTURN(t)}
	h.relay.Limit = proto.RelayLimitQuota
	cs := newClientWith(t, h, v, true)
	waitState(t, cs.c, "online", 20*time.Second)
	// Channel 9 has no sub stream on this test Hub.
	var lo rpc.LiveOpenResult
	if err := cs.rpc.Call(t.Context(), "live.open", rpc.LiveOpenParams{DeviceID: "r-d1", Channel: 9, Stream: model.StreamMain}, &lo); err != nil {
		t.Fatal(err)
	}
	h.app.mu.Lock()
	asked := h.app.asked
	h.app.mu.Unlock()
	if len(asked) != 2 || asked[0] != model.StreamSub || asked[1] != model.StreamMain || lo.Quality != "" {
		t.Fatalf("hub opened %v, quality %q", asked, lo.Quality)
	}
}
