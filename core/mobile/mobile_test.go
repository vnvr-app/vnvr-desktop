package vnvrmobile

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/hubtest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/pairing"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/peer"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
)

// ---- an in-process Hub: relay, pairing server, peer manager, fake fMP4 ----

type tracks struct {
	mu sync.Mutex
	m  map[string]app.TrackInfo
	n  int
}

func (f *tracks) Track(id string) (app.TrackInfo, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.m[id]
	return t, ok
}
func (f *tracks) TracksOf(s uint64) []app.TrackInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []app.TrackInfo
	for _, t := range f.m {
		if t.Session == s {
			out = append(out, t)
		}
	}
	return out
}
func (f *tracks) CloseTrack(id string, _ uint64) { f.mu.Lock(); delete(f.m, id); f.mu.Unlock() }

const fakeMime = `video/mp4; codecs="avc1.640029"`

type media struct{}
type mstream struct{ n int }

func (media) MSE(context.Context, string, string) (stream.MSEStream, error) { return &mstream{}, nil }
func (m *mstream) Mime() string                                             { return fakeMime }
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
	b := make([]byte, 40<<10+m.n) // > 16 KiB: the Hub splits it into 'c'+'e'
	b[0] = byte(m.n)
	if m.n == 1 {
		copy(b[4:], "ftyp")
	}
	return b, nil
}

type hub struct {
	relay *hubtest.Relay
	pair  *pairing.Server
	mgr   *peer.Manager
}

func newHub(t *testing.T) *hub {
	t.Helper()
	h := &hub{relay: hubtest.NewRelay()}
	t.Cleanup(h.relay.Close)
	st, err := store.OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	tr := &tracks{m: map[string]app.TrackInfo{}}
	srv := rpc.NewServer(rpc.ServerOptions{Token: "x"})
	t.Cleanup(func() { srv.Close() })
	srv.Handle("devices.list", func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		return rpc.DevicesListResult{Devices: []model.Device{{ID: "d1", Name: "NVR", Host: "192.0.2.10",
			Channels: []model.Channel{{Index: 1, Online: true}}}}}, nil
	})
	srv.Handle("live.open", func(_ context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
		var p rpc.LiveOpenParams
		_ = json.Unmarshal(raw, &p)
		if p.DeviceID != "d1" {
			return nil, rpc.NewError(rpc.CodeNotFound, "Device not found")
		}
		tr.mu.Lock()
		tr.n++
		id := fmt.Sprintf("h%d", tr.n)
		tr.m[id] = app.TrackInfo{ID: id, Stream: "s", DeviceID: "d1", Channel: p.Channel, Session: x.ID}
		tr.mu.Unlock()
		return rpc.LiveOpenResult{Ticket: stream.Ticket{TrackID: id}, Codec: "h264"}, nil
	})
	srv.Handle("live.close", func(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
		var p rpc.LiveCloseParams
		_ = json.Unmarshal(raw, &p)
		tr.CloseTrack(p.TrackID, 0)
		return struct{}{}, nil
	})
	h.pair = pairing.New(pairing.Options{Key: key, Clients: st, Wait: 10 * time.Second,
		HubName: func() string { return "Nhà" }, Relay: func() string { return h.relay.URL },
		Addrs: func() ([]net.IP, error) { return []net.IP{net.IPv4(127, 0, 0, 1)}, nil }})
	t.Cleanup(h.pair.Cancel)
	h.mgr = peer.New(peer.Options{RPC: srv, Tracks: tr, Media: media{}, Store: st, HubName: func() string { return "Nhà" }})
	h.mgr.Start(key, h.relay.URL, "")
	t.Cleanup(func() { h.mgr.Stop(proto.ReasonDisabled) })
	return h
}

// ---- the phone side, through the gomobile API only ----

type frame struct {
	kind int32
	n    int
	head string
}

type sink struct {
	mu     sync.Mutex
	frames []frame
	got    chan struct{}
}

func (s *sink) OnMedia(id string, kind int32, b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := ""
	if kind == KindMime || kind == KindError {
		h = string(b)
	} else if len(b) >= 8 {
		h = string(b[4:8])
	}
	s.frames = append(s.frames, frame{kind, len(b), h})
	if len(s.frames) == 6 {
		close(s.got)
	}
}

type listener struct {
	mu     sync.Mutex
	states []string
	closed chan string
}

func (l *listener) OnState(st, d string)    { l.mu.Lock(); l.states = append(l.states, st); l.mu.Unlock() }
func (l *listener) OnNotify(string, string) {}
func (l *listener) OnTrackClosed(id, reason string) {
	select {
	case l.closed <- id:
	default:
	}
}

func TestPairConnectLive(t *testing.T) {
	h := newHub(t)
	ps, err := h.pair.Start(proto.RoleViewer, nil)
	if err != nil {
		t.Fatal(err)
	}

	identity, err := GenerateIdentity()
	if err != nil || len(identity) != 32 {
		t.Fatal(err)
	}
	pv, err := PairPreview(ps.Link, identity)
	if err != nil {
		t.Fatal(err)
	}
	if pv.HubName != "Nhà" || len(pv.SAS) != 7 {
		t.Fatalf("preview %+v", pv)
	}
	// The owner compares the SAS and accepts on the Hub.
	hubSAS := make(chan string, 1)
	go func() {
		for i := 0; i < 1000; i++ {
			if st := h.pair.State(); st != nil && st.Request != nil {
				hubSAS <- st.Request.SAS + "|" + st.Request.Platform
				_ = h.pair.Confirm(true)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		hubSAS <- ""
	}()
	if _, err := Pair(ps.Link, identity, "iPhone", "desktop"); err == nil {
		t.Fatal("platform desktop accepted")
	}
	grant, err := Pair(ps.Link, identity, "iPhone của Lan", PlatformIOS)
	if err != nil {
		t.Fatal(err)
	}
	if got := <-hubSAS; got != pv.SAS+"|ios" {
		t.Fatalf("hub saw %q, phone showed %q", got, pv.SAS)
	}
	var g proto.PairGrant
	_ = json.Unmarshal([]byte(grant), &g)
	if id, _ := ClientID(identity); g.ClientID != id || g.Role != proto.RoleViewer || g.Relay != h.relay.URL {
		t.Fatalf("grant %s", grant)
	}

	// A later app start: only the identity seed and the grant are kept.
	c, err := NewClient(identity, "vnvr-mobile/test ios")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	sk := &sink{got: make(chan struct{})}
	ls := &listener{closed: make(chan string, 1)}
	c.SetMediaSink(sk)
	c.SetListener(ls)
	if err := c.Connect(grant); err != nil {
		t.Fatal(err)
	}
	t.Logf("path %s, hello %s", c.Path(), c.Hello())

	devs, err := c.DevicesList()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(devs, `"d1"`) || strings.Contains(devs, "192.0.2.10") {
		t.Fatalf("devices %s", devs)
	}

	id, err := c.LiveOpen("d1", 1, "main")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-sk.got:
	case <-time.After(15 * time.Second):
		t.Fatalf("frames: %+v", sk.frames)
	}
	sk.mu.Lock()
	fr := append([]frame(nil), sk.frames...)
	sk.mu.Unlock()
	if fr[0].kind != KindMime || fr[0].head != fakeMime {
		t.Fatalf("first frame %+v", fr[0])
	}
	if fr[1].kind != KindEnd || fr[1].head != "ftyp" || fr[1].n != 40<<10+1 {
		t.Fatalf("init segment %+v", fr[1])
	}
	for _, f := range fr[2:] {
		if f.kind != KindEnd || f.n < 40<<10 {
			t.Fatalf("fragment %+v", f)
		}
	}
	if err := c.LiveClose(id); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-ls.closed:
		if got != id {
			t.Fatal(got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("track not closed")
	}
	if _, err := c.LiveOpen("nope", 1, "main"); err == nil {
		t.Fatal("unknown device opened")
	}
	ls.mu.Lock()
	t.Logf("states %v", ls.states)
	ls.mu.Unlock()
}

func TestBadInput(t *testing.T) {
	if _, err := NewClient([]byte{1, 2}, ""); err == nil {
		t.Fatal("short identity")
	}
	id, _ := GenerateIdentity()
	if _, err := PairPreview("vnvr://pair?v=1", id); err == nil {
		t.Fatal("bad link")
	}
	c, _ := NewClient(id, "")
	if err := c.Connect(`{"hubId":"x"}`); err == nil {
		t.Fatal("bad grant")
	}
	if !usableInterface("en0") || !usableInterface("wlan0") || !usableInterface("pdp_ip0") || usableInterface("awdl0") || usableInterface("utun3") {
		t.Fatal("interface filter")
	}
	if ErrorCode("pairing: the link is wrong, used or expired") != "token" {
		t.Fatal("error code")
	}
}
