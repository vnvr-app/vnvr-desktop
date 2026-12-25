package recorder

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	_ "time/tzdata" // the DST tests need New York's rules on any machine

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// week builds a schedule from a function of (day 0 = Monday, hour).
func week(f func(day, hour int) Window) string {
	var b strings.Builder
	for d := range 7 {
		for h := range 24 {
			b.WriteByte(byte(f(d, h)))
		}
	}
	return b.String()
}

func TestScheduleWindows(t *testing.T) {
	loc := time.FixedZone("ICT", 7*3600)
	// Working hours Mon–Fri 08–18 continuous, events otherwise, Sunday off.
	sched := week(func(d, h int) Window {
		switch {
		case d == 6:
			return WindowOff
		case d < 5 && h >= 8 && h < 18:
			return WindowContinuous
		default:
			return WindowEvents
		}
	})
	cs := ChannelSettings{Enabled: true, Mode: ModeSchedule, Schedule: sched}
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	cases := []struct {
		t    string
		want Window
	}{
		{"2026-12-14 08:00", WindowContinuous}, // Monday
		{"2026-12-14 07:59", WindowEvents},
		{"2026-12-18 17:59", WindowContinuous}, // Friday
		{"2026-12-18 18:00", WindowEvents},
		{"2026-12-19 12:00", WindowEvents}, // Saturday
		{"2026-12-20 00:00", WindowOff},    // Sunday
		{"2026-12-20 23:59", WindowOff},
		{"2026-12-21 00:00", WindowEvents}, // Sunday → Monday
	}
	for _, c := range cases {
		if got := cs.WindowAt(at(c.t), loc); got != c.want {
			t.Errorf("%s: %c, want %c", c.t, got, c.want)
		}
	}
	// The same instant is read in the schedule's zone, not UTC: Monday
	// 06:00 in ICT is Sunday 23:00 UTC.
	if got := cs.WindowAt(at("2026-12-14 06:00").UTC(), loc); got != WindowEvents {
		t.Errorf("UTC instant read as %c", got)
	}
	// Other modes ignore the schedule; off is off.
	if (ChannelSettings{Enabled: true, Mode: ModeEvents, Schedule: sched}).WindowAt(at("2026-12-20 10:00"), loc) != WindowEvents ||
		(ChannelSettings{Enabled: true}).WindowAt(at("2026-12-20 10:00"), loc) != WindowContinuous ||
		(ChannelSettings{Mode: ModeEvents}).WindowAt(at("2026-12-20 10:00"), loc) != WindowOff {
		t.Error("mode not honoured")
	}
	if ValidSchedule(sched[:100]) || ValidSchedule(strings.Repeat("x", ScheduleHours)) || !ValidSchedule("") || !ValidSchedule(sched) {
		t.Error("ValidSchedule")
	}
}

func TestScheduleAcrossDaylightSaving(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no tz data:", err)
	}
	// Spring forward, Sunday 2026-03-08: 02:00 EST becomes 03:00 EDT.
	before := time.Date(2026, 3, 8, 1, 30, 0, 0, ny)
	next := NextHourChange(before, ny)
	if next.Sub(before) != 30*time.Minute || next.In(ny).Hour() != 3 {
		t.Fatalf("spring forward: next change %v (%v later)", next.In(ny), next.Sub(before))
	}
	if ScheduleSlot(next, ny) != 6*24+3 {
		t.Fatalf("slot after spring forward %d", ScheduleSlot(next, ny))
	}
	// Fall back, Sunday 2026-11-01: 01:00–02:00 happens twice; both use the
	// 01:00 cell and the change comes after the second one.
	first := time.Date(2026, 11, 1, 0, 30, 0, 0, ny).Add(time.Hour) // 01:30 EDT
	second := first.Add(time.Hour)                                  // 01:30 EST
	if first.In(ny).Hour() != 1 || second.In(ny).Hour() != 1 {
		t.Fatalf("fixture: %v %v", first.In(ny), second.In(ny))
	}
	if ScheduleSlot(first, ny) != 6*24+1 || ScheduleSlot(second, ny) != 6*24+1 {
		t.Fatal("repeated hour not in the same cell")
	}
	if n := NextHourChange(first, ny); !n.Equal(second.Add(30 * time.Minute)) {
		t.Fatalf("fall back: next change %v", n.In(ny))
	}
	// A schedule with only Sunday 01:00 off records through the gap.
	sched := week(func(d, h int) Window {
		if d == 6 && h == 1 {
			return WindowOff
		}
		return WindowContinuous
	})
	cs := ChannelSettings{Enabled: true, Mode: ModeSchedule, Schedule: sched}
	if cs.WindowAt(second, ny) != WindowOff || cs.WindowAt(second.Add(30*time.Minute), ny) != WindowContinuous {
		t.Fatal("fall back window")
	}
	// Day boundary: Sunday 23:59 → Monday 00:00.
	sun := time.Date(2026, 12, 20, 23, 59, 0, 0, ny)
	if n := NextHourChange(sun, ny); ScheduleSlot(n, ny) != 0 || !n.Equal(sun.Add(time.Minute)) {
		t.Fatalf("week wrap: %v slot %d", n.In(ny), ScheduleSlot(n, ny))
	}
	// India (+05:30): changes come on the local hour, not the UTC one.
	ist := time.FixedZone("IST", 5*3600+1800)
	x := time.Date(2026, 12, 17, 10, 10, 0, 0, ist)
	if n := NextHourChange(x, ist); !n.Equal(time.Date(2026, 12, 17, 11, 0, 0, 0, ist)) {
		t.Fatalf("half-hour zone: %v", n.In(ist))
	}
}

func TestChannelSettingsDefaultsAndLimits(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cs, _ := e.m.GetChannel(ctx, "d1", 1)
	if cs.Mode != ModeContinuous || len(cs.Schedule) != ScheduleHours || *cs.PreSeconds != 5 || *cs.PostSeconds != 10 || len(cs.EventKinds) != len(DefaultEventKinds) {
		t.Fatalf("defaults %+v", cs)
	}
	big, neg := 500, -3
	_ = e.m.SetChannel(ctx, "d1", 1, ChannelSettings{Enabled: true, Mode: ModeEvents, PreSeconds: &big, PostSeconds: &neg,
		EventKinds: []model.EventKind{model.EventPerson, "bogus", model.EventPerson}})
	cs, _ = e.m.GetChannel(ctx, "d1", 1)
	if cs.Mode != ModeEvents || *cs.PreSeconds != MaxPreSeconds || *cs.PostSeconds != 0 || len(cs.EventKinds) != 1 {
		t.Fatalf("clamped %+v", cs)
	}
	if err := e.m.SetChannel(ctx, "d1", 1, ChannelSettings{Enabled: true, Schedule: "nope"}); !errors.Is(err, ErrBadSchedule) {
		t.Fatalf("bad schedule: %v", err)
	}
	// An empty list of kinds is kept: nothing starts event recording.
	_ = e.m.SetChannel(ctx, "d1", 1, ChannelSettings{Enabled: true, Mode: ModeEvents, EventKinds: []model.EventKind{}})
	if cs, _ = e.m.GetChannel(ctx, "d1", 1); len(cs.EventKinds) != 0 {
		t.Fatalf("empty kinds became %v", cs.EventKinds)
	}
}
