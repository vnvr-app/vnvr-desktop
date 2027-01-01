package outage

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// world is a small installation with a clock the test moves.
type world struct {
	t       *testing.T
	st      *store.SQLite
	m       *Monitor
	mu      sync.Mutex
	now     time.Time
	down    map[string]bool  // devices that do not answer
	lost    map[string][]int // cameras without a picture
	refused map[string]bool
	asks    map[string]int // questions about cameras
	rec     Recording
	sent    []Batch
	notices []Batch
	sendErr error
}

func newWorld(t *testing.T) *world {
	t.Helper()
	st, err := store.OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	w := &world{t: t, st: st, now: time.Date(2027, 1, 1, 12, 0, 0, 0, time.Local), down: map[string]bool{}, lost: map[string][]int{}, refused: map[string]bool{}, asks: map[string]int{}}
	w.recorder("nvr", "Shop", 4)
	w.recorder("cam", "Gate", 1)
	w.start()
	c := Default()
	c.Send, c.To = true, []Target{{Account: "a", Chat: "1"}}
	if err := w.m.SetConfig(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *world) recorder(id, name string, channels int) {
	d := model.Device{ID: id, Name: name, Host: id, Info: model.DeviceInfo{Vendor: "fake"}}
	for i := 1; i <= channels; i++ {
		d.Channels = append(d.Channels, model.Channel{Index: i, Name: fmt.Sprintf("%s %d", name, i)})
	}
	if err := w.st.PutDevice(context.Background(), d); err != nil {
		w.t.Fatal(err)
	}
}

// start makes a new Monitor on the same store, as after a restart of VNVR.
func (w *world) start() {
	o := Options{Store: w.st, Machine: "PC", Now: func() time.Time { w.mu.Lock(); defer w.mu.Unlock(); return w.now },
		Probe: func(_ context.Context, d model.Device, states bool) Result {
			w.mu.Lock()
			defer w.mu.Unlock()
			if w.down[d.ID] {
				return Result{}
			}
			if !states {
				return Result{Up: true}
			}
			w.asks[d.ID]++
			if w.refused[d.ID] {
				return Result{Up: true, Refused: true}
			}
			s := drivers.ChannelStates{Known: map[int]drivers.ChannelState{}, Others: drivers.StateUp}
			for _, c := range w.lost[d.ID] {
				s.Known[c] = drivers.StateDown
			}
			return Result{Up: true, States: &s}
		},
		Recording: func(context.Context) Recording { w.mu.Lock(); defer w.mu.Unlock(); return w.rec },
		Send: func(_ context.Context, _ []Target, b Batch) error {
			w.mu.Lock()
			defer w.mu.Unlock()
			if w.sendErr != nil {
				return w.sendErr
			}
			w.sent = append(w.sent, b)
			return nil
		},
		Notice: func(b Batch) { w.notices = append(w.notices, b) },
	}
	w.m = New(o)
	w.m.Start(context.Background())
}

func (w *world) set(f func()) { w.mu.Lock(); defer w.mu.Unlock(); f() }

// pass lets d go by, looking every 30 s as Run does.
func (w *world) pass(d time.Duration) {
	for end := w.now.Add(d); w.now.Before(end); {
		w.set(func() { w.now = w.now.Add(every) })
		w.m.Round(context.Background())
		w.m.wg.Wait()
	}
}

// want checks the messages sent since the last call: "lost nvr", "back cam:0+nvr:2".
func (w *world) want(list ...string) {
	w.t.Helper()
	got := []string{}
	w.set(func() {
		for _, b := range w.sent {
			var items []string
			for _, o := range b.Items {
				s := o.Kind
				if o.DeviceID != "" {
					s = o.DeviceID
				}
				if o.Kind == KindRecording {
					s = "rec " + s
				}
				if o.Channel > 0 {
					s += fmt.Sprintf(":%d", o.Channel)
				}
				items = append(items, s)
			}
			slices.Sort(items)
			got = append(got, b.Tell+" "+strings.Join(items, "+"))
		}
		w.sent = nil
	})
	if !slices.Equal(got, list) {
		w.t.Fatalf("messages %q, want %q", got, list)
	}
}

func TestOneCamera(t *testing.T) {
	w := newWorld(t)
	w.pass(2 * time.Minute)
	w.set(func() { w.lost["nvr"] = []int{2} })
	w.pass(2 * time.Minute)
	w.want() // still waiting
	w.pass(2 * time.Minute)
	w.want("lost nvr:2")
	w.pass(time.Hour)
	w.want() // once
	w.set(func() { w.lost["nvr"] = nil })
	w.pass(3 * time.Minute)
	w.set(func() {
		if d := w.sent[0].Items[0].End.Sub(w.sent[0].Items[0].Start); d < time.Hour || d > time.Hour+5*time.Minute {
			t.Errorf("away for %v", d)
		}
	})
	w.want("back nvr:2")
	h, err := w.m.History(context.Background(), 0, 10)
	if err != nil || len(h) != 1 || h[0].Camera != "Shop 2" || h[0].End == nil {
		t.Fatalf("history %+v %v", h, err)
	}
}

func TestWholeRecorderIsOneMessage(t *testing.T) {
	w := newWorld(t)
	w.pass(2 * time.Minute)
	w.set(func() {
		w.down["nvr"] = true
		w.rec.Stopped = []Ref{{"nvr", 1}, {"nvr", 2}} // recording fails with it
	})
	w.pass(10 * time.Minute)
	w.want("lost nvr")
	// After a restart a recorder finds its cameras one by one.
	w.set(func() { w.down["nvr"] = false; w.lost["nvr"] = []int{1, 2, 3, 4}; w.rec.Stopped = nil })
	w.pass(time.Minute)
	w.set(func() { w.lost["nvr"] = nil })
	w.pass(5 * time.Minute)
	w.want("back nvr")
}

func TestSwitchIsOneMessage(t *testing.T) {
	w := newWorld(t)
	w.recorder("c2", "Yard", 1)
	w.pass(2 * time.Minute)
	w.set(func() { w.lost["nvr"] = []int{1, 3}; w.down["cam"] = true })
	w.pass(30 * time.Second)
	w.set(func() { w.down["c2"] = true })
	w.pass(5 * time.Minute)
	w.want("lost c2+cam+nvr:1+nvr:3")
	w.set(func() { w.lost["nvr"] = nil; w.down["cam"] = false })
	w.pass(30 * time.Second)
	w.set(func() { w.down["c2"] = false })
	w.pass(5 * time.Minute)
	w.want("back c2+cam+nvr:1+nvr:3")
}

func TestEverythingLostSaysSo(t *testing.T) {
	w := newWorld(t)
	w.pass(time.Minute)
	w.set(func() { w.down["nvr"], w.down["cam"] = true, true })
	w.pass(5 * time.Minute)
	w.set(func() {
		if len(w.sent) != 1 || !w.sent[0].All {
			t.Errorf("sent %+v", w.sent)
		}
	})
}

func TestShortDropSaysNothing(t *testing.T) {
	w := newWorld(t)
	for range 20 {
		w.set(func() { w.down["cam"] = true })
		w.pass(time.Minute)
		w.set(func() { w.down["cam"] = false })
		w.pass(time.Minute)
	}
	w.want()
	if h, _ := w.m.History(context.Background(), 0, 10); len(h) != 0 {
		t.Fatalf("history %+v", h)
	}
}

func TestFlapping(t *testing.T) {
	w := newWorld(t)
	w.pass(time.Minute)
	drop := func() {
		w.set(func() { w.down["cam"] = true })
		w.pass(4 * time.Minute)
		w.set(func() { w.down["cam"] = false })
		w.pass(3 * time.Minute)
	}
	drop()
	drop()
	w.want("lost cam", "back cam", "lost cam", "back cam")
	for range 6 {
		drop()
	}
	w.want("unstable cam")
	w.pass(40 * time.Minute)
	w.want("steady cam")
	drop()
	w.want("lost cam", "back cam")

	// One that stays away after flapping is told after all.
	drop()
	drop()
	w.want("lost cam", "back cam", "unstable cam")
	w.set(func() { w.down["cam"] = true })
	w.pass(40 * time.Minute)
	w.want("lost cam")
	w.set(func() { w.down["cam"] = false })
	w.pass(3 * time.Minute)
	w.want("back cam")
}

func TestRestartWhileLost(t *testing.T) {
	w := newWorld(t)
	w.pass(2 * time.Minute)
	w.set(func() { w.down["nvr"] = true })
	w.pass(5 * time.Minute)
	w.want("lost nvr")
	w.m.Stop()
	w.set(func() { w.now = w.now.Add(time.Minute) })
	w.start()
	w.pass(10 * time.Minute)
	w.want() // not told again
	w.set(func() { w.down["nvr"] = false })
	w.pass(3 * time.Minute)
	w.set(func() {
		if len(w.sent) == 1 {
			if d := w.sent[0].Items[0].End.Sub(w.sent[0].Items[0].Start); d < 15*time.Minute {
				t.Errorf("the time before the restart is missing: %v", d)
			}
		}
	})
	w.want("back nvr")

	// A camera lost while VNVR restarts is known to have had a picture.
	w.m.Stop()
	w.set(func() { w.lost["nvr"] = []int{4} })
	w.start()
	w.pass(5 * time.Minute)
	w.want("lost nvr:4")
}

func TestVNVRCutOff(t *testing.T) {
	w := newWorld(t)
	w.pass(5 * time.Minute)
	// No Stop: the power went.
	w.set(func() { w.now = w.now.Add(2 * time.Hour) })
	w.start()
	w.pass(time.Minute)
	w.want("back vnvr")
	// Closed by the user: in the history only.
	w.m.Stop()
	w.set(func() { w.now = w.now.Add(2 * time.Hour) })
	w.start()
	w.pass(time.Minute)
	w.want()
	if h, _ := w.m.History(context.Background(), 0, 10); len(h) != 2 || h[0].Reason != ReasonStopped || h[1].Reason != "" {
		t.Fatalf("history %+v", h)
	}
}

func TestSleepIsNotAnOutage(t *testing.T) {
	w := newWorld(t)
	w.pass(2 * time.Minute)
	w.set(func() { w.down["cam"] = true })
	w.pass(time.Minute)
	w.set(func() { w.now = w.now.Add(8 * time.Hour) })
	w.pass(30 * time.Second) // the network is not up yet
	w.set(func() { w.down["cam"] = false })
	w.pass(10 * time.Minute)
	w.want()
}

func TestNeverSeenCameraAndRemoval(t *testing.T) {
	w := newWorld(t)
	w.set(func() { w.lost["nvr"] = []int{4} }) // no camera on it
	w.pass(10 * time.Minute)
	w.want()
	w.set(func() { w.down["cam"] = true })
	w.pass(5 * time.Minute)
	w.want("lost cam")
	if err := w.st.DeleteDevice(context.Background(), "cam"); err != nil {
		t.Fatal(err)
	}
	w.pass(5 * time.Minute)
	w.want()
	if h, _ := w.m.History(context.Background(), 0, 1); h[0].Reason != ReasonRemoved || h[0].Device != "Gate" {
		t.Fatalf("history %+v", h)
	}
}

func TestNotWatched(t *testing.T) {
	w := newWorld(t)
	w.pass(time.Minute)
	c := w.m.Config(context.Background())
	c.OffDevices, c.OffCameras = []string{"cam"}, []Ref{{"nvr", 1}}
	if err := w.m.SetConfig(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	w.set(func() { w.down["cam"] = true; w.lost["nvr"] = []int{1} })
	w.pass(5 * time.Minute)
	w.want()
	s, _ := w.m.Status(context.Background())
	for _, d := range s.Devices {
		if d.ID == "cam" && d.State != StateOff || d.ID == "nvr" && (d.Cameras[0].State != StateOff || d.Cameras[1].State != StateOK) {
			t.Fatalf("status %+v", d)
		}
	}
}

func TestQuietHours(t *testing.T) {
	w := newWorld(t)
	c := w.m.Config(context.Background())
	c.QuietStart, c.QuietEnd = "12:00", "13:00"
	if err := w.m.SetConfig(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	w.pass(time.Minute)
	w.set(func() { w.down["nvr"] = true; w.down["cam"] = true })
	w.pass(10 * time.Minute)
	w.set(func() { w.down["cam"] = false })
	w.pass(40 * time.Minute)
	w.want()
	if len(w.notices) != 2 {
		t.Fatalf("the notification centre does not wait: %+v", w.notices)
	}
	w.pass(10 * time.Minute)
	w.want("lost nvr", "back cam")
}

func TestSendFails(t *testing.T) {
	w := newWorld(t)
	w.pass(time.Minute)
	w.set(func() { w.down["cam"] = true; w.sendErr = errors.New("no internet") })
	w.pass(10 * time.Minute)
	w.set(func() { w.sendErr = nil })
	w.pass(10 * time.Minute)
	w.want("lost cam")
}

func TestMessagesOffThenOn(t *testing.T) {
	w := newWorld(t)
	c := w.m.Config(context.Background())
	c.Send = false
	_ = w.m.SetConfig(context.Background(), c)
	w.pass(time.Minute)
	w.set(func() { w.down["cam"] = true })
	w.pass(5 * time.Minute)
	c.Send, c.To = true, []Target{{Account: "a", Chat: "1"}}
	_ = w.m.SetConfig(context.Background(), c)
	w.pass(5 * time.Minute)
	w.want() // old news
	w.set(func() { w.down["cam"] = false })
	w.pass(3 * time.Minute)
	w.want("back cam")
}

func TestRecordingAndDisk(t *testing.T) {
	w := newWorld(t)
	w.pass(time.Minute)
	w.set(func() { w.rec = Recording{Full: true, Folder: "/rec", Stopped: []Ref{{"cam", 1}}} })
	w.pass(5 * time.Minute)
	w.want("lost diskFull") // the cameras follow from it
	w.set(func() { w.rec.Full = false })
	w.pass(5 * time.Minute)
	w.want("back diskFull", "lost rec cam:1")
}

// The end of its hours, or turning recording off, is not "recorded again".
func TestRecordingStopsOnPurpose(t *testing.T) {
	w := newWorld(t)
	cam := []Ref{{"cam", 1}}
	w.pass(time.Minute)
	w.set(func() { w.rec = Recording{Stopped: cam} })
	w.pass(5 * time.Minute)
	w.want("lost rec cam:1")
	w.set(func() { w.rec = Recording{Idle: cam} })
	w.pass(time.Hour)
	w.set(func() { w.rec = Recording{Unknown: true} })
	w.pass(5 * time.Minute)
	w.set(func() { w.rec = Recording{Stopped: cam} })
	w.pass(5 * time.Minute)
	w.want()
	w.set(func() { w.rec = Recording{} })
	w.pass(5 * time.Minute)
	w.want("back rec cam:1")

	w.set(func() { w.rec = Recording{Full: true, Stopped: cam} })
	w.pass(5 * time.Minute)
	w.want("lost diskFull")
	w.set(func() { w.rec = Recording{Off: true} })
	w.pass(5 * time.Minute)
	w.want()

	w.set(func() { w.rec = Recording{Stopped: cam} })
	w.pass(5 * time.Minute)
	w.want("lost rec cam:1")
	w.set(func() { w.rec = Recording{NotWanted: cam} })
	w.pass(5 * time.Minute)
	w.want()
	if h, _ := w.m.History(context.Background(), 0, 1); h[0].Reason != ReasonOff {
		t.Fatalf("%+v", h[0])
	}
}

func TestQuestionsAreFew(t *testing.T) {
	w := newWorld(t)
	w.pass(time.Hour)
	if w.asks["cam"] != 0 || w.asks["nvr"] < 50 || w.asks["nvr"] > 61 {
		t.Fatalf("asked %v times in an hour", w.asks)
	}
}

func TestConfigChecked(t *testing.T) {
	for _, c := range []Config{{WaitSec: 5}, {WaitSec: 99999}, {QuietStart: "22:00"}, {QuietStart: "25:00", QuietEnd: "06:00"}} {
		if c.Normalize() == nil {
			t.Errorf("accepted %+v", c)
		}
	}
}

func TestText(t *testing.T) {
	at := time.Date(2027, 1, 1, 14, 3, 0, 0, time.Local)
	nvr := store.Outage{Kind: KindDevice, Device: "Kho", Cameras: 16, Start: at}
	cam := store.Outage{Kind: KindCamera, Device: "Nhà", Camera: "Cổng sau", Start: at.Add(time.Minute)}
	got := Text("vi", Batch{Tell: TellLost, Items: []store.Outage{nvr, cam}, Machine: "PC"})
	want := "🔴 2 thiết bị, camera mất kết nối cùng lúc\n• Kho (16 camera)\n• Cổng sau (Nhà)\nTừ lúc: 14:03:00 01/01/2027\nHãy kiểm tra nguồn điện, switch hoặc dây mạng mà các thiết bị này dùng chung.\nVNVR trên máy: PC"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	nvr.End = at.Add(72 * time.Minute)
	got = Text("en", Batch{Tell: TellBack, Items: []store.Outage{nvr}})
	if want = "🟢 Back to normal\n• Kho (16 cameras): away for 1 h 12 min (14:03 – 15:15)"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	many := Batch{Tell: TellLost}
	for range 300 {
		many.Items = append(many.Items, cam)
	}
	if n := len([]rune(Text("vi", many))); n > 2000 {
		t.Errorf("%d characters", n)
	}
	for k := range words["en"] {
		if words["vi"][k] == "" {
			t.Errorf("no Vietnamese for %q", k)
		}
	}
}

// VNVR stops while a message is on its way: it is finished and remembered, so
// the restart does not send it again.
func TestStopWhileSending(t *testing.T) {
	w := newWorld(t)
	w.pass(time.Minute)
	ctx, stop := context.WithCancel(context.Background())
	sent := 0
	w.m.o.Send = func(sctx context.Context, _ []Target, _ Batch) error {
		stop()
		sent++
		return sctx.Err()
	}
	w.set(func() { w.down["nvr"] = true })
	for range 10 {
		w.set(func() { w.now = w.now.Add(every) })
		w.m.Round(ctx)
		w.m.wg.Wait()
		if sent > 0 {
			break
		}
	}
	if sent != 1 {
		t.Fatalf("sent %d", sent)
	}
	w.m.Stop()
	w.start()
	w.pass(5 * time.Minute)
	if len(w.sent) != 0 {
		t.Fatalf("sent again: %+v", w.sent)
	}
}
