package dahua

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth/authtest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// short describes an emitted event without its times: "ch/kind/raw start|end|pulse".
// An end in the same millisecond as its start reads as a pulse.
func short(e model.Event) string {
	state := "start"
	switch {
	case !e.End.IsZero() && e.End.Equal(e.Start):
		state = "pulse"
	case !e.End.IsZero():
		state = "end"
	}
	return fmt.Sprintf("%d/%s/%s %s", e.Channel, e.Kind, e.Raw, state)
}

func TestCameraOffline(t *testing.T) {
	if k := eventKind("NetMonitorAbort"); k != model.EventVideoLoss {
		t.Errorf("NetMonitorAbort = %q", k)
	}
}

func TestEventFixture(t *testing.T) {
	f, err := os.Open(filepath.Join("..", "..", "..", "testdata", "dahua", "events_attach.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var got []string
	tr := drivers.NewEventTracker(func(e model.Event) { got = append(got, short(e)) }, 0)
	clock := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	tr.Now = func() time.Time { clock = clock.Add(time.Second); return clock }
	if err := readEvents(f, tr); err != nil {
		t.Fatal(err)
	}
	tr.Close()
	want := []string{
		"1/motion/VideoMotion start",
		"3/line/CrossLineDetection start",
		"3/line/CrossLineDetection end",
		"1/motion/VideoMotion end",
		"6/videoloss/VideoLoss start",
		"2/other/AlarmLocal pulse",
		"6/videoloss/VideoLoss end", // still open when the stream ended
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("events:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestParseEventLine(t *testing.T) {
	for _, c := range []struct {
		in   string
		ok   bool
		ch   int
		kind model.EventKind
		act  string
	}{
		{"Code=VideoMotion;action=Start;index=0", true, 1, model.EventMotion, "start"},
		{"Code=VideoBlind;action=Stop;index=15", true, 16, model.EventTamper, "stop"},
		{"Code=CrossRegionDetection;action=Start;index=1;data={", true, 2, model.EventIntrusion, "start"},
		{"Code=StorageFailure;action=Pulse", true, 0, model.EventOther, "pulse"},
		{"Code=SmartMotionHuman;action=Start;index=2", true, 3, model.EventPerson, "start"},
		{"Code=SmartMotionVehicle;action=Stop;index=2", true, 3, model.EventVehicle, "stop"},
		{"Code=NewFile;action=Pulse;index=0", false, 0, "", ""},
		{"Code=VideoMotion;action=State;index=0", false, 0, "", ""},
		{"Code=;action=Start;index=0", false, 0, "", ""},
		{"Code=VideoMotion;action=Start;index=-3", true, 0, model.EventMotion, "start"},
	} {
		ev, ok := parseEventLine(c.in)
		if ok != c.ok || (ok && (ev.channel != c.ch || ev.kind != c.kind || ev.action != c.act)) {
			t.Errorf("%q: got %+v %v", c.in, ev, ok)
		}
	}
}

// streamServer serves the attach stream behind digest auth; each string sent
// on parts becomes one multipart part, flushed at once.
func streamServer(t *testing.T, parts <-chan string, gotURI chan<- string) drivers.Target {
	t.Helper()
	h := &authtest.Handler{User: user, Pass: pass, Next: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case gotURI <- r.URL.RequestURI():
		default:
		}
		if r.URL.Path != "/cgi-bin/eventManager.cgi" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=myboundary")
		w.WriteHeader(http.StatusOK)
		fl := w.(http.Flusher)
		fl.Flush()
		for {
			select {
			case <-r.Context().Done():
				return
			case p, ok := <-parts:
				if !ok {
					return
				}
				fmt.Fprintf(w, "--myboundary\r\nContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n%s\r\n", len(p), p)
				fl.Flush()
			}
		}
	})}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	host, port, _ := net.SplitHostPort(u.Host)
	p, _ := strconv.Atoi(port)
	return drivers.Target{Host: host, Port: p, Creds: model.Credentials{Username: "admin", Password: pass}}
}

const user = "admin"
const pass = "Test#Pass:1"

func next(t *testing.T, ch <-chan model.Event) model.Event {
	t.Helper()
	select {
	case e := <-ch:
		return e
	case <-time.After(3 * time.Second):
		t.Fatal("no event")
	}
	return model.Event{}
}

func TestEventsStream(t *testing.T) {
	parts := make(chan string)
	uri := make(chan string, 1)
	tg := streamServer(t, parts, uri)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	evs := make(chan model.Event, 10)
	done := make(chan error, 1)
	go func() { done <- Driver{}.Events(ctx, tg, func(e model.Event) { evs <- e }) }()

	parts <- "Heartbeat"
	parts <- "Code=VideoMotion;action=Start;index=3"
	if e := next(t, evs); short(e) != "4/motion/VideoMotion start" || e.Start.IsZero() {
		t.Fatalf("got %s %+v", short(e), e)
	}
	if got := <-uri; got != eventsPath {
		t.Fatalf("request URI %q, want %q", got, eventsPath)
	}
	parts <- "Code=VideoMotion;action=Stop;index=3"
	if e := next(t, evs); e.End.IsZero() || e.End.Before(e.Start) || e.Raw != "VideoMotion" || e.Channel != 4 {
		t.Fatalf("got %s", short(e))
	}
	parts <- "Code=VideoLoss;action=Start;index=0"
	next(t, evs)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Events returned %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Events did not return after cancel")
	}
	if e := next(t, evs); e.End.IsZero() || e.Kind != model.EventVideoLoss {
		t.Fatalf("open event not ended on close: %s", short(e))
	}
}

func TestEventsWrongPassword(t *testing.T) {
	tg := streamServer(t, nil, make(chan string, 1))
	tg.Creds.Password = "wrong"
	err := Driver{}.Events(context.Background(), tg, func(model.Event) { t.Error("emit") })
	if !errors.Is(err, drivers.ErrAuth) {
		t.Fatalf("got %v, want ErrAuth", err)
	}
}
