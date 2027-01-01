package dahua

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
)

func moved(t *testing.T, d *ownPortDevice, want ...string) {
	t.Helper()
	for _, w := range want {
		select {
		case got := <-d.moves:
			if got != w {
				t.Fatalf("device got %q, want %q", got, w)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("no command, want %q", w)
		}
	}
	if len(d.moves) > 0 {
		t.Fatalf("one more: %q", <-d.moves)
	}
}

// An Imou camera on the LAN: no CGI, its own port tells it can move.
func TestPTZWithoutCGI(t *testing.T) {
	fakeRTSP(t, "admin", "s3cret")
	d := &ownPortDevice{ptz: true, moves: make(chan string, 9)}
	d.start(t)
	tg, hits := withoutCGI(t, d)
	ctx := context.Background()
	info, err := Driver{}.Probe(ctx, tg)
	if err != nil || info.Model != "NVR4104" {
		t.Fatalf("%+v, %v", info, err)
	}
	ch, err := Driver{}.Channels(ctx, tg)
	if err != nil || len(ch) == 0 || !ch[0].HasPTZ {
		t.Fatalf("%+v, %v", ch, err)
	}
	hits.Store(0)
	before := d.logins.Load()
	up := drivers.Move{Pan: -0.5, Tilt: 0.5}
	if err := (Driver{}).PTZMove(ctx, tg, 1, up); err != nil {
		t.Fatal(err)
	}
	if err := (Driver{}).PTZStop(ctx, tg, 1, up); err != nil {
		t.Fatal(err)
	}
	if err := (Driver{}).PTZGotoPreset(ctx, tg, 1, 3); err != nil {
		t.Fatal(err)
	}
	moved(t, d, "ptz.start 7 Left 4", "ptz.stop 7 Left 0", "ptz.start 7 GotoPreset 3")
	if h, l := hits.Load(), d.logins.Load()-before; h != 1 || l != 1 {
		t.Errorf("CGI asked %d times, %d logins; want once each", h, l)
	}
	// A connection lost in between does not lose the stop.
	d.drop.Store(true)
	if err := (Driver{}).PTZStop(ctx, tg, 1, drivers.Move{Tilt: 1}); err != nil {
		t.Fatal(err)
	}
	moved(t, d, "ptz.stop 7 Up 0")
}

// CGI that says nothing leaves time for the own port.
func TestPTZSilentCGI(t *testing.T) {
	d := &ownPortDevice{ptz: true, moves: make(chan string, 9)}
	d.start(t)
	tg, _ := withoutCGI(t, d)
	end := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-end }))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(end) })
	tg.Port = portOf(srv)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := (Driver{}).PTZMove(ctx, tg, 1, drivers.Move{Pan: 1}); err != nil {
		t.Fatal(err)
	}
	moved(t, d, "ptz.start 7 Right 8")
}

// A channel that cannot move: the answer of CGI stands.
func TestNoPTZWithoutCGI(t *testing.T) {
	d := &ownPortDevice{moves: make(chan string, 9)}
	d.start(t)
	tg, _ := withoutCGI(t, d)
	if err := (Driver{}).PTZMove(context.Background(), tg, 1, drivers.Move{Pan: 1}); !cgiOff(err) {
		t.Fatalf("got %v", err)
	}
	moved(t, d)
}
