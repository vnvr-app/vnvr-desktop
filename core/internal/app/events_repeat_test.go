package app_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/alerts"
	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// What a device reports again and again is one event whose length covers all of it.
func TestEventsRepeatedAreOne(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	at := time.Now().UTC().Truncate(time.Second).Add(-20 * time.Minute)
	say := func(ch int, k model.EventKind, raw string, from, to int) {
		x := model.Event{Channel: ch, Kind: k, Raw: raw, Start: at.Add(time.Duration(from) * time.Second)}
		if to < 0 {
			e.app.DeviceEvent(d.ID, x)
			return
		}
		if to > from {
			e.app.DeviceEvent(d.ID, x)
		}
		x.End = at.Add(time.Duration(to) * time.Second)
		e.app.DeviceEvent(d.ID, x)
	}
	want := func(what string, ch int, lens ...int) {
		t.Helper()
		var got []int
		for _, x := range e.storedEvents() { // newest first
			if x.Channel != ch {
				continue
			}
			n := -1
			if !x.End.IsZero() {
				n = int(x.End.Sub(x.Start) / time.Second)
			}
			got = append([]int{n}, got...)
		}
		if len(got) != len(lens) {
			t.Fatalf("%s: lengths %v, want %v", what, got, lens)
		}
		for i := range got {
			if got[i] != lens[i] {
				t.Fatalf("%s: lengths %v, want %v", what, got, lens)
			}
		}
	}

	say(1, model.EventMotion, "VMD", 0, 5)
	say(1, model.EventMotion, "VMD", 20, 25)
	say(1, model.EventMotion, "VMD", 50, 50) // no length of its own
	want("motion", 1, 50)
	say(1, model.EventMotion, "VMD", 90, 95)
	want("motion after a pause", 1, 50, 5)

	// Busy all day: a new one now and then, not one that never ends.
	for s := 0; s < 1000; s += 20 {
		say(2, model.EventMotion, "VMD", s, s+10)
	}
	want("busy", 2, 610, 370)

	// Two codes for one lost camera: over when both are.
	say(3, model.EventVideoLoss, "VideoLoss", 0, -1)
	say(3, model.EventVideoLoss, "NetMonitorAbort", 1, -1)
	e.app.DeviceEvent(d.ID, model.Event{Channel: 3, Kind: model.EventVideoLoss, Raw: "VideoLoss", Start: at, End: at.Add(30 * time.Second)})
	want("half over", 3, -1)
	e.app.DeviceEvent(d.ID, model.Event{Channel: 3, Kind: model.EventVideoLoss, Raw: "NetMonitorAbort", Start: at.Add(time.Second), End: at.Add(40 * time.Second)})
	want("over", 3, 40)
	say(3, model.EventVideoLoss, "VideoLoss", 130, -1) // the connection to the recorder broke
	want("lost again", 3, -1)

	// Somebody else a little later; other codes are not the same thing.
	say(4, model.EventLine, "line", 0, 2)
	say(4, model.EventLine, "line", 20, 22)
	want("two people", 4, 2, 2)
	say(5, model.EventOther, "AlarmLocal", 0, 2)
	say(5, model.EventOther, "StorageFailure", 3, 4)
	want("other codes", 5, 2, 1)
	// The same on another camera is its own event.
	say(6, model.EventMotion, "VMD", 0, 5)
	want("another camera", 6, 5)
}

// After a restart an event the device still reports goes on, and is not told twice.
func TestEventsRepeatAfterRestart(t *testing.T) {
	var deps app.Deps
	e := newEnv(t, func(d *app.Deps) { deps = *d })
	c := e.connect()
	d := e.addHik(c)
	now := time.Now().UTC().Truncate(time.Millisecond)
	e.app.DeviceEvent(d.ID, model.Event{Channel: 1, Kind: model.EventVideoLoss, Raw: "videoloss", Start: now.Add(-time.Hour)})
	first := e.storedEvents()[0]
	e.app.Close()

	b := app.New(deps)
	t.Cleanup(b.Close)
	if err := b.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	b.DeviceEvent(d.ID, model.Event{Channel: 1, Kind: model.EventVideoLoss, Raw: "videoloss", Start: time.Now()})
	l := e.storedEvents()
	if len(l) != 1 || l[0].ID != first.ID || !l[0].Start.Equal(first.Start) || !l[0].End.IsZero() {
		t.Fatalf("after a restart: %+v", l)
	}
}

func jpegOf(c color.Color, mark bool) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	for y := range 360 {
		for x := range 640 {
			img.Set(x, y, c)
			if mark && y > 10 && y < 24 && x > 10 && x < 180 && x%3 == 0 {
				img.Set(x, y, color.White) // the time the recorder writes on it
			}
		}
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, nil)
	return b.Bytes()
}

// A black picture is not kept; motion is pictured only for an alert.
func TestEventPicturesWorthKeeping(t *testing.T) {
	api := fakes.NewTelegramAPI(botToken, "1001")
	defer api.Close()
	e := newEnv(t, func(d *app.Deps) {
		d.TelegramAPI = api.URL()
		d.AlertPictureWait = 2 * time.Second
	})
	if err := e.app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	c := e.connect()
	d := e.addHik(c)
	var asked atomic.Int32
	e.hik.OnSnapshot = func() { asked.Add(1) }
	pictured := func(ch int) bool {
		for _, x := range e.storedEvents() {
			if x.Channel == ch {
				return x.Snapshot
			}
		}
		t.Fatalf("no event on %d", ch)
		return false
	}
	start := func(ch int, k model.EventKind) {
		e.app.DeviceEvent(d.ID, model.Event{Channel: ch, Kind: k, Raw: string(k), Start: time.Now()})
	}

	start(1, model.EventMotion)
	start(2, model.EventOther)
	start(3, model.EventVideoLoss)
	time.Sleep(200 * time.Millisecond)
	if asked.Load() != 0 {
		t.Fatalf("%d pictures asked for", asked.Load())
	}

	e.hik.Picture = jpegOf(color.RGBA{6, 6, 8, 255}, true)
	start(4, model.EventTamper)
	waitFor(t, "picture asked", func() bool { return asked.Load() == 1 })
	time.Sleep(200 * time.Millisecond)
	if pictured(4) {
		t.Fatal("a black picture was kept")
	}
	e.hik.Picture = jpegOf(color.RGBA{48, 50, 52, 255}, false) // a dark night scene
	start(5, model.EventTamper)
	waitFor(t, "dark picture", func() bool { return pictured(5) })

	addBot(t, c, "telegram", botToken, true, "1001")
	rule := alerts.Part{Enabled: true, Kinds: []model.EventKind{model.EventMotion}}
	if err := call(c, rpc.MethodAlertsRulesSet, rpc.AlertRuleSetParams{DeviceID: d.ID, Scope: alerts.ScopeCamera, Part: &rule}, nil); err != nil {
		t.Fatal(err)
	}
	start(6, model.EventMotion)
	waitFor(t, "alert", func() bool { return len(api.Messages()) > 0 })
	if m := api.Messages(); m[0].Method != "sendPhoto" {
		t.Fatalf("the motion alert has no picture: %+v", m[0])
	}
}
