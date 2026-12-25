package hikvision

import (
	"context"
	"encoding/xml"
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

func short(e model.Event) string {
	state := "start"
	if !e.End.IsZero() {
		state = "end"
	}
	return fmt.Sprintf("%d/%s/%s %s", e.Channel, e.Kind, e.Raw, state)
}

func TestAlertFixture(t *testing.T) {
	f, err := os.Open(filepath.Join("..", "..", "..", "testdata", "hikvision", "alertstream.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var got []string
	tr := drivers.NewEventTracker(func(e model.Event) { got = append(got, short(e)) }, 0)
	if err := readAlerts(f, tr); err != nil {
		t.Fatal(err)
	}
	tr.Close()
	want := []string{
		"2/motion/VMD start",
		"3/line/linedetection start",
		"3/line/linedetection end",
		"2/motion/VMD end",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("events:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAlertKinds(t *testing.T) {
	for in, want := range map[string]model.EventKind{
		"VMD": model.EventMotion, "linedetection": model.EventLine, "fielddetection": model.EventIntrusion,
		"regionEntrance": model.EventIntrusion, "videoloss": model.EventVideoLoss, "shelteralarm": model.EventTamper,
		"IO": model.EventOther,
	} {
		if got := alertKind(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestAlertTargets(t *testing.T) {
	for _, c := range []struct {
		doc  string
		want model.EventKind
	}{
		{`<EventNotificationAlert><eventType>VMD</eventType><DetectionRegionList><DetectionRegionEntry><detectionTarget>human</detectionTarget></DetectionRegionEntry></DetectionRegionList></EventNotificationAlert>`, model.EventPerson},
		{`<EventNotificationAlert><eventType>VMD</eventType><targetType>vehicle</targetType></EventNotificationAlert>`, model.EventVehicle},
		{`<EventNotificationAlert><eventType>VMD</eventType></EventNotificationAlert>`, model.EventMotion},
		{`<EventNotificationAlert><eventType>linedetection</eventType><targetType>human</targetType></EventNotificationAlert>`, model.EventLine},
	} {
		var a alert
		if err := xml.Unmarshal([]byte(c.doc), &a); err != nil {
			t.Fatal(err)
		}
		if got := targetKind(alertKind(a.EventType), a); got != c.want {
			t.Errorf("%s: %s, want %s", c.doc, got, c.want)
		}
	}
}

const alertTpl = `<EventNotificationAlert version="2.0" xmlns="http://www.hikvision.com/ver20/XMLSchema">
<channelID>%d</channelID>
<eventType>VMD</eventType>
<eventState>%s</eventState>
</EventNotificationAlert>`

func streamTarget(t *testing.T, password string, parts <-chan string) drivers.Target {
	t.Helper()
	h := &authtest.Handler{User: "admin", Pass: "Test#Pass:1", Next: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != alertStreamPath {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "multipart/mixed; boundary=boundary")
		fl := w.(http.Flusher)
		fl.Flush()
		for {
			select {
			case <-r.Context().Done():
				return
			case p := <-parts:
				fmt.Fprintf(w, "--boundary\r\nContent-Type: application/xml; charset=\"UTF-8\"\r\nContent-Length: %d\r\n\r\n%s\r\n", len(p), p)
				fl.Flush()
			}
		}
	})}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	host, port, _ := net.SplitHostPort(u.Host)
	p, _ := strconv.Atoi(port)
	return drivers.Target{Host: host, Port: p, Creds: model.Credentials{Username: "admin", Password: password}}
}

func TestAlertStream(t *testing.T) {
	parts := make(chan string)
	tg := streamTarget(t, "Test#Pass:1", parts)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	evs := make(chan model.Event, 10)
	done := make(chan error, 1)
	go func() { done <- Driver{}.Events(ctx, tg, func(e model.Event) { evs <- e }) }()
	next := func() string {
		select {
		case e := <-evs:
			return short(e)
		case <-time.After(3 * time.Second):
			t.Fatal("no event")
		}
		return ""
	}
	parts <- fmt.Sprintf(alertTpl, 2, "active")
	if got := next(); got != "2/motion/VMD start" {
		t.Fatal(got)
	}
	parts <- fmt.Sprintf(alertTpl, 2, "active") // repeat: no new event
	parts <- fmt.Sprintf(alertTpl, 2, "inactive")
	if got := next(); got != "2/motion/VMD end" {
		t.Fatal(got)
	}
	// Active and never repeated nor ended: the tracker ends it after activeIdle.
	parts <- fmt.Sprintf(alertTpl, 5, "active")
	if got := next(); got != "5/motion/VMD start" {
		t.Fatal(got)
	}
	select {
	case e := <-evs:
		if short(e) != "5/motion/VMD end" {
			t.Fatal(short(e))
		}
	case <-time.After(activeIdle + 3*time.Second):
		t.Fatal("idle event not ended")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Events returned %v", err)
	}
}

func TestAlertStreamWrongPassword(t *testing.T) {
	tg := streamTarget(t, "nope", nil)
	err := Driver{}.Events(context.Background(), tg, func(model.Event) {})
	if !errors.Is(err, drivers.ErrAuth) {
		t.Fatalf("got %v, want ErrAuth", err)
	}
}
