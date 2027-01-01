package peer_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/hubtest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/peer"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/session"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
)

// fakeApp serves a few local methods and keeps tracks like app.App.
type fakeApp struct {
	mu     sync.Mutex
	tracks map[string]app.TrackInfo
	n      int
}

func (f *fakeApp) Track(id string) (app.TrackInfo, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.tracks[id]
	return t, ok
}

func (f *fakeApp) TracksOf(s uint64) []app.TrackInfo {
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

func (f *fakeApp) CloseTrack(id string, s uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t, ok := f.tracks[id]; ok && t.Session == s {
		delete(f.tracks, id)
	}
}

func (f *fakeApp) register(srv *rpc.Server) {
	srv.Handle("devices.list", func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		return rpc.DevicesListResult{Devices: []model.Device{
			{ID: "d1", Host: "192.0.2.10", Port: 80, Channels: []model.Channel{{Index: 1}, {Index: 2}}, Capabilities: []string{"playback", "ptz"}},
			{ID: "d2", Host: "192.0.2.11", GroupID: "g1", Channels: []model.Channel{{Index: 1}}},
		}, Groups: []model.Group{{ID: "g1", Name: "Kho"}, {ID: "g2", Name: "Empty"}},
			Order: map[string][]string{"d1": {"d1:2", "d1:1"}, "g:g1": {"d2:1"}}}, nil
	})
	srv.Handle("settings.set", func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		panic("settings.set reached from a remote session")
	})
	srv.Handle("live.open", func(_ context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
		var p rpc.LiveOpenParams
		_ = json.Unmarshal(raw, &p)
		f.mu.Lock()
		f.n++
		id := fmt.Sprintf("t%d", f.n)
		f.tracks[id] = app.TrackInfo{ID: id, Stream: "s", DeviceID: p.DeviceID, Channel: p.Channel, Session: x.ID}
		f.mu.Unlock()
		return rpc.LiveOpenResult{Ticket: stream.Ticket{TrackID: id, MSEURL: "ws://127.0.0.1:1/mse/" + id, Token: "secret"}, Codec: "h264"}, nil
	})
	srv.Handle("live.close", func(_ context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
		var p rpc.LiveCloseParams
		_ = json.Unmarshal(raw, &p)
		f.CloseTrack(p.TrackID, x.ID)
		return struct{}{}, nil
	})
}

// fakeMedia produces an init segment then numbered fragments.
type fakeMedia struct{}

type fakeStream struct{ n int }

func (fakeMedia) MSE(context.Context, string, string) (stream.MSEStream, error) {
	return &fakeStream{}, nil
}
func (s *fakeStream) Mime() string { return `video/mp4; codecs="avc1.640029"` }
func (s *fakeStream) Next(ctx context.Context) ([]byte, error) {
	s.n++
	if s.n > 1 {
		select {
		case <-time.After(10 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	// 40 KB fragments cross the 16 KB message size.
	b := make([]byte, 40<<10)
	b[0] = byte(s.n)
	return b, nil
}
func (s *fakeStream) Close() {}

type env struct {
	relay  *hubtest.Relay
	mgr    *peer.Manager
	st     *store.SQLite
	hubKey ed25519.PrivateKey
	cl     ed25519.PrivateKey
	srv    *rpc.Server
}

func setup(t *testing.T, role string, chans []store.HubChan) *env {
	t.Helper()
	return setupWith(t, store.HubClient{Role: role, Channels: chans}, nil)
}

func setupWith(t *testing.T, client store.HubClient, mod func(*peer.Options)) *env {
	t.Helper()
	e := &env{relay: hubtest.NewRelay()}
	t.Cleanup(e.relay.Close)
	var err error
	e.st, err = store.OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.st.Close() })
	_, e.hubKey, _ = ed25519.GenerateKey(rand.Reader)
	_, e.cl, _ = ed25519.GenerateKey(rand.Reader)
	pub := e.cl.Public().(ed25519.PublicKey)
	client.ID, client.Pub, client.Name, client.Platform, client.PairedAt = proto.ID(pub), pub, "Laptop", "desktop", time.Now()
	if err := e.st.PutHubClient(context.Background(), client); err != nil {
		t.Fatal(err)
	}
	e.srv = rpc.NewServer(rpc.ServerOptions{Token: "x"})
	t.Cleanup(func() { e.srv.Close() })
	fa := &fakeApp{tracks: map[string]app.TrackInfo{}}
	fa.register(e.srv)
	po := peer.Options{RPC: e.srv, Tracks: fa, Media: fakeMedia{}, Store: e.st,
		HubName: func() string { return "Home" }, Version: "test"}
	if mod != nil {
		mod(&po)
	}
	e.mgr = peer.New(po)
	e.mgr.Start(e.hubKey, e.relay.URL, "")
	t.Cleanup(func() { e.mgr.Stop(proto.ReasonDisabled) })
	// Wait on the Hub's own state: the relay counts the Hub before it sends
	// RelayReady, and the Hub turns online only once that arrives.
	for i := 0; i < 500; i++ {
		if st, _ := e.mgr.RelayState(); st == "online" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st, _ := e.mgr.RelayState(); st != "online" {
		t.Fatalf("relay state %s", st)
	}
	return e
}

func (e *env) dial(t *testing.T) (*session.Session, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return session.Dial(ctx, session.Options{Key: e.cl, HubPub: e.hubKey.Public().(ed25519.PublicKey), Relay: e.relay.URL, Client: "test"})
}

func TestRemoteSession(t *testing.T) {
	e := setup(t, "viewer", []store.HubChan{{DeviceID: "d1", Channel: 2}})
	s, err := e.dial(t)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Hello.Role != proto.RoleViewer || s.Hello.HubName != "Home" || len(s.Hello.Channels) != 1 {
		t.Fatalf("hello %+v", s.Hello)
	}
	ctx := context.Background()
	var dl rpc.DevicesListResult
	if err := s.RPC.Call(ctx, "devices.list", struct{}{}, &dl); err != nil {
		t.Fatal(err)
	}
	if len(dl.Devices) != 1 || dl.Devices[0].Host != "" || len(dl.Devices[0].Channels) != 1 || len(dl.Devices[0].Capabilities) != 0 {
		t.Fatalf("devices %+v", dl.Devices)
	}
	// Outside the remote method table, outside the role, outside the ACL.
	for _, c := range []struct {
		method string
		params any
		code   int
	}{
		{"settings.set", rpc.SettingsSetParams{Key: "ui.theme", Value: "dark"}, rpc.CodeForbidden},
		{"hub.clients.list", struct{}{}, rpc.CodeForbidden},
		{"playback.open", rpc.PlaybackOpenParams{DeviceID: "d1", Channel: 2}, rpc.CodeForbidden},
		{"live.open", rpc.LiveOpenParams{DeviceID: "d1", Channel: 1, Stream: model.StreamSub}, rpc.CodeNotFound},
	} {
		err := s.RPC.Call(ctx, c.method, c.params, nil)
		var re *rpc.Error
		if !errors.As(err, &re) || re.Code != c.code {
			t.Errorf("%s: %v", c.method, err)
		}
	}
	var lo map[string]string
	if err := s.RPC.Call(ctx, "live.open", rpc.LiveOpenParams{DeviceID: "d1", Channel: 2, Stream: model.StreamSub}, &lo); err != nil {
		t.Fatal(err)
	}
	if lo["trackId"] == "" || lo["codec"] != "h264" || lo["mseUrl"] != "" || lo["token"] != "" {
		t.Fatalf("live.open %+v", lo)
	}
	if list := e.mgr.List(); len(list) != 1 || len(list[0].Tracks) != 1 || list[0].Tracks[0].Channel != 2 {
		t.Fatalf("sessions %+v", list)
	}
	m, err := s.OpenMedia(ctx, lo["trackId"], "avc1.640029")
	if err != nil {
		t.Fatal(err)
	}
	if m.Mime() == "" {
		t.Fatal("no mime")
	}
	for i := 1; i <= 3; i++ {
		f, err := m.Next()
		if err != nil {
			t.Fatal(err)
		}
		if len(f) != 40<<10 || f[0] != byte(i) {
			t.Fatalf("fragment %d: %d bytes, first %d", i, len(f), f[0])
		}
	}
	// A media channel for a track of another session or no track is refused.
	if _, err := s.OpenMedia(ctx, "nope", "avc1"); err == nil {
		t.Fatal("media for unknown track")
	}
	if !e.mgr.Online(proto.ID(e.cl.Public().(ed25519.PublicKey))) {
		t.Fatal("client not online")
	}
	// Revoke: the session ends within 2 s and the client learns why.
	start := time.Now()
	id := proto.ID(e.cl.Public().(ed25519.PublicKey))
	_ = e.st.DeleteHubClient(ctx, id)
	e.mgr.CloseClient(id, proto.ReasonRevoked)
	select {
	case <-s.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("session still open 2 s after revoke")
	}
	if s.Reason() != proto.ReasonRevoked {
		t.Fatalf("reason %q after %v", s.Reason(), time.Since(start))
	}
	if _, err := e.dial(t); !errors.Is(err, session.ErrNotPaired) {
		t.Fatalf("dial after revoke: %v", err)
	}
}

func TestForgedAnswerRefused(t *testing.T) {
	e := setup(t, "owner", nil)
	// A compromised relay re-seals the Hub's answers with its own key.
	_, evil, _ := ed25519.GenerateKey(rand.Reader)
	e.relay.Tamper = func(p *proto.Packet) {
		q, _ := proto.Seal(evil, e.cl.Public().(ed25519.PublicKey), []byte(`{"type":"accept"}`), rand.Reader)
		*p = *q
	}
	if _, err := e.dial(t); !errors.Is(err, session.ErrForged) {
		t.Fatalf("forged: %v", err)
	}
	// A relay flipping one bit of the ciphertext.
	e.relay.Tamper = func(p *proto.Packet) { p.CT = p.CT[:len(p.CT)-2] + "AA" }
	if _, err := e.dial(t); !errors.Is(err, session.ErrForged) {
		t.Fatalf("tampered: %v", err)
	}
}

func TestOfflineHub(t *testing.T) {
	e := setup(t, "owner", nil)
	e.mgr.Stop(proto.ReasonDisabled)
	time.Sleep(50 * time.Millisecond)
	if _, err := e.dial(t); !errors.Is(err, session.ErrUnavailable) {
		t.Fatalf("offline: %v", err)
	}
}

func TestSessionClose(t *testing.T) {
	e := setup(t, "operator", nil)
	s, err := e.dial(t)
	if err != nil {
		t.Fatal(err)
	}
	list := e.mgr.List()
	// The Hub learns the path a moment after the viewer.
	for end := time.Now().Add(5 * time.Second); len(list) == 1 && list[0].Path == "" && time.Now().Before(end); list = e.mgr.List() {
		time.Sleep(10 * time.Millisecond)
	}
	if len(list) != 1 || list[0].Path != "lan" && list[0].Path != "p2p" {
		t.Fatalf("list %+v", list)
	}
	if !e.mgr.Close(list[0].ID, proto.ReasonClosed) {
		t.Fatal("close")
	}
	select {
	case <-s.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("not closed")
	}
	// Closed, not revoked: it can connect again.
	s2, err := e.dial(t)
	if err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	s2.Close()
}

// TestRelayUsage: the licence goes with auth, the plan and usage come back
// in ready and on request, and a new licence reconnects.
func TestRelayUsage(t *testing.T) {
	relay := hubtest.NewRelay()
	t.Cleanup(relay.Close)
	relay.Usage = &proto.RelayUsage{Plan: "free", Metered: true, TURNBytesUsed: 42, TURNBytesCap: 5e9}
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	var mu sync.Mutex
	changes := 0
	mgr := peer.New(peer.Options{OnCloud: func() { mu.Lock(); changes++; mu.Unlock() }})
	t.Cleanup(func() { mgr.Stop(proto.ReasonDisabled) })
	hubID := proto.ID(key.Public().(ed25519.PublicKey))
	wait := func(ok func() bool, what string) {
		t.Helper()
		for i := 0; i < 300; i++ {
			if ok() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal(what)
	}
	mgr.Start(key, relay.URL, "")
	wait(func() bool { u, _, _ := mgr.Usage(); return u != nil && u.TURNBytesUsed == 42 && u.Licence == "" }, "no usage from ready")
	mgr.Start(key, relay.URL, "vnvr1.x.y")
	wait(func() bool { return relay.Licence(hubID) == "vnvr1.x.y" }, "licence not sent")
	wait(func() bool { u, _, _ := mgr.Usage(); return u != nil && u.Licence == "ok" }, "licence status not reported")
	mgr.AskUsage()
	wait(func() bool { return relay.Asked() == 1 }, "usage not asked")
	// The answer to the question comes after the question.
	wait(func() bool { mu.Lock(); defer mu.Unlock(); return changes >= 3 }, "OnCloud not called for each change")
}

// TestNewLicenceKeepsSessions: renewing the licence reconnects to the relay
// without dropping who is watching.
func TestNewLicenceKeepsSessions(t *testing.T) {
	e := setup(t, "operator", nil)
	s, err := e.dial(t)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	e.mgr.Start(e.hubKey, e.relay.URL, "vnvr1.new.licence")
	hubID := proto.ID(e.hubKey.Public().(ed25519.PublicKey))
	for i := 0; i < 500; i++ {
		if st, _ := e.mgr.RelayState(); st == "online" && e.relay.Licence(hubID) == "vnvr1.new.licence" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := e.relay.Licence(hubID); got != "vnvr1.new.licence" {
		t.Fatalf("relay got %q", got)
	}
	select {
	case <-s.Done():
		t.Fatalf("session closed: %s", s.Reason())
	default:
	}
	if err := s.RPC.Call(context.Background(), "devices.list", struct{}{}, nil); err != nil {
		t.Fatalf("open session: %v", err)
	}
	s2, err := e.dial(t)
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	s2.Close()
}

// A track of the Hub's own recordings brings its media along; the ACL is the
// same as for any other playback.
func TestRemoteComputerRecordings(t *testing.T) {
	e := setupWith(t, store.HubClient{Role: "operator", Channels: []store.HubChan{{DeviceID: "d1", Channel: 2}}}, func(o *peer.Options) {
		o.Media = nil // not from go2rtc
		tracks := o.Tracks.(*fakeApp)
		o.RPC.Handle("playback.open", func(_ context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
			var p rpc.PlaybackOpenParams
			if json.Unmarshal(raw, &p) != nil || p.Source != rpc.SourceComputer {
				return nil, rpc.NewError(rpc.CodeInvalid, "source lost")
			}
			tracks.mu.Lock()
			defer tracks.mu.Unlock()
			tracks.tracks["rec"] = app.TrackInfo{ID: "rec", DeviceID: p.DeviceID, Channel: p.Channel, Session: x.ID, Playback: true,
				Open: func(ctx context.Context, codecs string) (stream.MSEStream, error) {
					return fakeMedia{}.MSE(ctx, "", codecs)
				}}
			return rpc.LiveOpenResult{Ticket: stream.Ticket{TrackID: "rec"}, Codec: "h264"}, nil
		})
	})
	s, err := e.dial(t)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !slices.Contains(s.Hello.Caps, proto.CapComputerRecordings) {
		t.Fatalf("caps %v", s.Hello.Caps)
	}
	ctx := context.Background()
	p := rpc.PlaybackOpenParams{DeviceID: "d1", Channel: 1, Start: time.Now(), Source: rpc.SourceComputer}
	var re *rpc.Error
	if err := s.RPC.Call(ctx, "playback.open", p, nil); !errors.As(err, &re) || re.Code != rpc.CodeNotFound {
		t.Fatalf("a camera outside the grant: %v", err)
	}
	p.Channel = 2
	if err := s.RPC.Call(ctx, "playback.open", p, nil); err != nil {
		t.Fatal(err)
	}
	m, err := s.OpenMedia(ctx, "rec", "avc1.640029")
	if err != nil {
		t.Fatal(err)
	}
	if f, err := m.Next(); err != nil || len(f) != 40<<10 {
		t.Fatalf("%d bytes, %v", len(f), err)
	}
	// Files on this computer are never named or opened directly.
	for _, method := range []string{rpc.MethodRecordingList, rpc.MethodRecordingOpen, rpc.MethodRecordingConfigGet} {
		if err := s.RPC.Call(ctx, method, struct{}{}, nil); !errors.As(err, &re) || re.Code != rpc.CodeForbidden {
			t.Fatalf("%s: %v", method, err)
		}
	}
}
