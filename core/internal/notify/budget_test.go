package notify_test

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/alerts"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
)

func TestViolationBudget(t *testing.T) {
	var mu sync.Mutex
	now := time.Now()
	var due []func()
	e := newEnv(t, func(o *notify.Options) {
		o.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
		o.AfterFunc = func(d time.Duration, f func()) *time.Timer {
			mu.Lock()
			due = append(due, f)
			mu.Unlock()
			return time.NewTimer(time.Hour)
		}
		o.PictureWait = -1
	})
	e.rules(t, alerts.Stored{DeviceID: "d1", Rule: alerts.Rule{AI: &alerts.Part{Enabled: true,
		Kinds: []model.EventKind{model.EventViolation, model.EventPerson}, MaxPerHour: 2}}})
	e.enable(t, nil)
	viol := func(raw string) model.Event {
		mu.Lock()
		at := now
		mu.Unlock()
		v := ev(model.EventViolation, 1, false)
		v.Source, v.Raw, v.Start = model.SourceAI, raw, at
		return v
	}
	// A person alert does not start a cooldown for violations; violations
	// have none among themselves either.
	p := ev(model.EventPerson, 1, false)
	p.Source = model.SourceAI
	e.n.Observe(p)
	for range 4 {
		e.n.Observe(viol("loiter"))
	}
	e.n.Observe(viol("crowd")) // another rule type has its own budget
	m := waitMsgs(t, e.api, 4)
	quiet(t, e.api, 4)
	var got []string
	for _, c := range e.n.Recent(6) {
		got = append(got, c.Result)
	}
	if strings.Join(got, ",") != "sent,budget,budget,sent,sent,sent" {
		t.Fatalf("recent %v", got)
	}
	if !strings.Contains(m[1].Text, "Violation: Loitering") {
		t.Fatalf("text %q", m[1].Text)
	}
	// The hour ends: one summary of the two held.
	mu.Lock()
	now = now.Add(time.Hour)
	fs := due
	mu.Unlock()
	if len(fs) != 1 {
		t.Fatalf("%d timers", len(fs))
	}
	fs[0]()
	m = waitMsgs(t, e.api, 5)
	if !strings.Contains(m[4].Text, "2 more in the last hour") || !strings.Contains(m[4].Text, "Loitering") {
		t.Fatalf("summary %q", m[4].Text)
	}
	// A new hour: sent again.
	e.n.Observe(viol("loiter"))
	waitMsgs(t, e.api, 6)
}

func TestBudgetValidation(t *testing.T) {
	for _, c := range []struct {
		scope string
		n     int
		ok    bool
	}{{alerts.ScopeAI, 0, true}, {alerts.ScopeAI, 50, true}, {alerts.ScopeAI, -1, false}, {alerts.ScopeAI, 5000, false}, {alerts.ScopeCamera, 5, false}} {
		p := alerts.Part{Enabled: true, MaxPerHour: c.n}
		if err := p.Normalize(c.scope, 1); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c, err)
		}
	}
	if (alerts.Part{}).Budget() != alerts.DefaultMaxPerHour {
		t.Error("default budget")
	}
	p := alerts.Part{Enabled: true, Kinds: []model.EventKind{model.EventViolation}}
	if err := p.Normalize(alerts.ScopeAI, 1); err != nil {
		t.Errorf("violation kind refused: %v", err)
	}
}
