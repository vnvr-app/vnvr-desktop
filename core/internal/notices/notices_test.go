package notices

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

type pushes struct {
	mu   sync.Mutex
	list []string
}

func (p *pushes) fn(method string, _ any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.list = append(p.list, method)
}

func (p *pushes) count(method string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, m := range p.list {
		if m == method {
			n++
		}
	}
	return n
}

func newService(t *testing.T) (*Service, *pushes) {
	t.Helper()
	st, err := store.OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	p := &pushes{}
	return New(st, p.fn, nil), p
}

func TestRPC(t *testing.T) {
	s, p := newService(t)
	ctx := context.Background()
	raw := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

	if _, err := s.add(ctx, nil, raw(rpc.NotificationsAddParams{Kind: "update.available", Level: "info", Link: "settings/about", Params: map[string]string{"version": "0.2.0"}})); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []rpc.NotificationsAddParams{
		{Kind: "", Level: "info"},
		{Kind: "x", Level: "loud"},
		{Kind: "x", Level: "info", Link: "https://example.com"},
	} {
		if _, err := s.add(ctx, nil, raw(bad)); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	res, err := s.list(ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	l := res.(rpc.NotificationsListResult)
	if len(l.Items) != 1 || l.Unread != 1 || l.Items[0].Params["version"] != "0.2.0" {
		t.Fatalf("%+v", l)
	}
	u, _ := s.markRead(ctx, nil, raw(rpc.NotificationsMarkReadParams{}))
	if u.(rpc.NotificationsUnread).Unread != 0 {
		t.Fatal(u)
	}
	if _, err := s.clear(ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	if p.count(rpc.NotifyNotification) != 1 || p.count(rpc.NotifyNotificationsChanged) != 2 {
		t.Fatalf("pushes %v", p.list)
	}
}

func TestWatcherRaisesOncePerEpisode(t *testing.T) {
	s, p := newService(t)
	ctx := context.Background()
	on := false
	c := &Condition{Key: KindRecordingPaused, Kind: KindRecordingPaused, Level: rpc.LevelWarn, For: time.Minute,
		Check: func(context.Context) (bool, map[string]string) { return on, nil }}
	w := s.Watcher(c)
	now := time.Unix(1000, 0)
	w.now = func() time.Time { return now }

	w.Poll(ctx) // off
	on = true
	w.Poll(ctx) // starts holding
	now = now.Add(30 * time.Second)
	w.Poll(ctx) // not long enough
	if p.count(rpc.NotifyNotification) != 0 {
		t.Fatal("raised too early")
	}
	now = now.Add(31 * time.Second)
	w.Poll(ctx)
	now = now.Add(time.Minute)
	w.Poll(ctx)
	if p.count(rpc.NotifyNotification) != 1 {
		t.Fatalf("want one notice, got %v", p.list)
	}
	on = false
	w.Poll(ctx)
	on = true
	w.Poll(ctx)
	now = now.Add(2 * time.Minute)
	w.Poll(ctx)
	if p.count(rpc.NotifyNotification) != 2 {
		t.Fatalf("a new episode should raise again: %v", p.list)
	}
}

func TestHubTracker(t *testing.T) {
	s, p := newService(t)
	h := s.HubTracker()
	notify := h.Wrap(func(string, any) {})
	hubOn := rpc.HubStatus{Role: rpc.RoleHub, Relay: rpc.RelayConfig{Mode: rpc.RelayCloud, URL: "wss://relay"}, RelayState: "online"}
	notify(rpc.NotifyHubChanged, hubOn)
	if lost, _ := h.RelayLost(context.Background()); lost {
		t.Fatal("online is not lost")
	}
	down := hubOn
	down.RelayState, down.RelayError = "connecting", "dial failed"
	notify(rpc.NotifyHubChanged, down)
	if lost, params := h.RelayLost(context.Background()); !lost || params["error"] != "dial failed" {
		t.Fatal("connecting while a Hub is lost")
	}

	ask := hubOn
	ask.Pairing = &rpc.PairingState{Request: &rpc.PairAsk{Name: "Phone", Platform: "ios", SAS: "1234"}}
	notify(rpc.NotifyHubChanged, ask)
	notify(rpc.NotifyHubChanged, ask) // same request: once
	deadline := time.Now().Add(2 * time.Second)
	for p.count(rpc.NotifyNotification) < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if p.count(rpc.NotifyNotification) != 1 {
		t.Fatalf("pair request notices: %v", p.list)
	}
}
