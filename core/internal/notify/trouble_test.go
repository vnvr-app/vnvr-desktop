package notify_test

import (
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/alerts"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
)

func troubleEnv(t *testing.T) *env {
	e := newEnv(t, func(o *notify.Options) {
		o.LossWait = 150 * time.Millisecond
		o.OverAfter = func(model.EventKind) time.Duration { return 250 * time.Millisecond }
	})
	e.enable(t, nil)
	return e
}

func endOf(x model.Event, after time.Duration) model.Event {
	x.End = x.Start.Add(after)
	return x
}

// A short loss is one message that already says how long it lasted.
func TestShortLossIsOneMessage(t *testing.T) {
	e := troubleEnv(t)
	x := ev(model.EventVideoLoss, 1, false)
	e.n.Observe(x)
	e.n.Observe(endOf(x, 5*time.Second))
	m := waitMsgs(t, e.api, 1)
	if !strings.Contains(m[0].Text, "Video loss") || !strings.Contains(m[0].Text, "Duration: 5 s") {
		t.Fatalf("%q", m[0].Text)
	}
	time.Sleep(400 * time.Millisecond)
	if n := len(e.api.Messages()); n != 1 {
		t.Fatalf("%d messages", n)
	}
}

// A long loss that comes and goes is told once, and once more when it is over.
func TestLongLossIsToldWhenOver(t *testing.T) {
	e := troubleEnv(t)
	x := ev(model.EventVideoLoss, 1, false)
	e.n.Observe(x)
	if m := waitMsgs(t, e.api, 1); strings.Contains(m[0].Text, "Duration") {
		t.Fatalf("%q", m[0].Text)
	}
	for i := range 3 {
		e.n.Observe(endOf(x, time.Duration(i+1)*time.Minute))
		time.Sleep(50 * time.Millisecond)
		r := x
		r.Resumed = time.Now()
		e.n.Observe(r)
	}
	time.Sleep(400 * time.Millisecond)
	if n := len(e.api.Messages()); n != 1 {
		t.Fatalf("%d messages while it comes and goes", n)
	}
	e.n.Observe(endOf(x, 12*time.Minute+5*time.Second))
	m := waitMsgs(t, e.api, 2)
	if !strings.Contains(m[1].Text, "Video is back") || !strings.Contains(m[1].Text, "Duration: 12 min 5 s") {
		t.Fatalf("%q", m[1].Text)
	}
}

// Losing the recorder is not the camera being back; neither is turning its
// events off, and one from before a restart was told then.
func TestTroubleEndUnknown(t *testing.T) {
	e := troubleEnv(t)
	x := ev(model.EventVideoLoss, 1, false)
	e.n.Observe(x)
	waitMsgs(t, e.api, 1)
	cut := endOf(x, time.Minute)
	cut.Cut = true
	e.n.Observe(cut)
	time.Sleep(400 * time.Millisecond)
	e.n.Observe(endOf(x, time.Minute))
	e.n.ForgetTroubles(x.DeviceID)
	old := ev(model.EventVideoLoss, 2, false)
	old.Resumed = time.Now()
	e.n.Observe(old)
	time.Sleep(400 * time.Millisecond)
	if n := len(e.api.Messages()); n != 1 {
		t.Fatalf("%d messages", n)
	}
}

// One that was not sent at first (the rule was off) is checked again when it goes on.
func TestTroubleCheckedAgain(t *testing.T) {
	e := troubleEnv(t)
	e.n.SetRules(nil)
	x := ev(model.EventVideoLoss, 1, false)
	x.Start = time.Now().Add(-time.Hour)
	e.n.Observe(x)
	e.n.Observe(endOf(x, 50*time.Minute))
	e.rules(t, ruleAll())
	x.Resumed = time.Now()
	e.n.Observe(x)
	waitMsgs(t, e.api, 1)
}

func ruleAll() alerts.Stored {
	return alerts.Stored{DeviceID: "d1", Rule: both(model.EventKinds...)}
}
