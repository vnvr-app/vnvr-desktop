package alerts

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func part(t *testing.T, scope string, ch int, p Part) Part {
	t.Helper()
	if err := p.Normalize(scope, ch); err != nil {
		t.Fatal(err)
	}
	return p
}

func kinds(k ...model.EventKind) []model.EventKind { return k }

func TestNormalize(t *testing.T) {
	p := Part{Enabled: true, Kinds: kinds(model.EventPerson, model.EventPerson), Zones: []string{"z1", "z1"}}
	if err := p.Normalize(ScopeAI, 2); err != nil {
		t.Fatal(err)
	}
	if p.CooldownSec != DefaultCooldown || len(p.Kinds) != 1 || len(p.Zones) != 1 {
		t.Fatalf("normalised %+v", p)
	}
	all := Part{Schedule: strings.Repeat("a", ScheduleHours)}
	if all.Normalize(ScopeCamera, 1) != nil || all.Schedule != "" {
		t.Fatalf("all-week schedule kept: %q", all.Schedule)
	}
	bad := []struct {
		scope string
		ch    int
		p     Part
	}{
		{ScopeCamera, 1, Part{Kinds: kinds("fire")}},
		{ScopeAI, 1, Part{Kinds: kinds(model.EventVideoLoss)}}, // the AI does not see video loss
		{"cloud", 1, Part{}},
		{ScopeAI, 0, Part{Zones: []string{"z1"}}},     // a device rule has no zones
		{ScopeCamera, 1, Part{Zones: []string{"z1"}}}, // device events have no position
		{ScopeAI, 1, Part{Zones: []string{"a", "b", "c", "d", "e"}}},
		{ScopeAI, 1, Part{Zones: []string{""}}},
		{ScopeCamera, 1, Part{Schedule: "aaa"}},
		{ScopeCamera, 1, Part{Schedule: strings.Repeat("c", ScheduleHours)}},
		{ScopeCamera, 1, Part{CooldownSec: -1}},
		{ScopeCamera, 1, Part{CooldownSec: MaxCooldown + 1}},
	}
	for i, c := range bad {
		if err := c.p.Normalize(c.scope, c.ch); !errors.Is(err, ErrInvalid) {
			t.Errorf("case %d: %v", i, err)
		}
	}
	if _, err := Decode("{oops", 1); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad JSON decoded")
	}
	r, err := Decode(`{"camera":{"enabled":true,"kinds":["tamper","videoloss"]}}`, 0)
	if err != nil || r.Camera == nil || r.AI != nil || len(r.Camera.Kinds) != 2 {
		t.Fatalf("decode %+v %v", r, err)
	}
}

func TestDecodeLegacy(t *testing.T) {
	// Before the split a rule had one source; "any" covers both parts.
	r, err := Decode(`{"enabled":true,"kinds":["person","motion"],"source":"any","zones":["z1"],"cooldownSec":120}`, 2)
	if err != nil {
		t.Fatal(err)
	}
	if r.Camera == nil || r.AI == nil {
		t.Fatalf("both parts expected: %+v", r)
	}
	if len(r.Camera.Kinds) != 2 || len(r.Camera.Zones) != 0 || r.Camera.CooldownSec != 120 {
		t.Fatalf("camera part %+v", *r.Camera)
	}
	if len(r.AI.Kinds) != 1 || r.AI.Kinds[0] != model.EventPerson || len(r.AI.Zones) != 1 {
		t.Fatalf("AI part %+v", *r.AI)
	}
	if r, _ := Decode(`{"enabled":false,"kinds":["tamper"],"source":"device"}`, 0); r.AI != nil || r.Camera == nil || r.Camera.Enabled {
		t.Fatalf("device-only legacy rule %+v", r)
	}
	if r, _ := Decode(`{"enabled":true,"kinds":["person"],"source":"ai"}`, 0); r.Camera != nil || r.AI == nil {
		t.Fatalf("AI-only legacy rule %+v", r)
	}
}

func TestSetFallsBackPerScope(t *testing.T) {
	on := &Part{Enabled: true, Kinds: kinds(model.EventPerson)}
	off := &Part{Enabled: false}
	s := NewSet([]Stored{
		{DeviceID: "nvr", Channel: 0, Rule: Rule{Camera: on, AI: on}},
		{DeviceID: "nvr", Channel: 3, Rule: Rule{AI: off}},
		{DeviceID: "cam", Channel: 1, Rule: Rule{Camera: on}},
	})
	if p, ok := s.For("nvr", 1, ScopeAI); !ok || !p.Enabled {
		t.Fatal("channel without a rule should use the device default")
	}
	if p, ok := s.For("nvr", 3, ScopeAI); !ok || p.Enabled {
		t.Fatal("channel AI override (off) should win over the device default")
	}
	if p, ok := s.For("nvr", 3, ScopeCamera); !ok || !p.Enabled {
		t.Fatal("channel without a camera part should use the device's camera part")
	}
	if _, ok := s.For("cam", 1, ScopeAI); ok {
		t.Fatal("no AI part anywhere: nothing")
	}
	if _, ok := s.For("cam", 2, ScopeCamera); ok {
		t.Fatal("no channel rule and no device rule: nothing")
	}
	if _, ok := (Set{}).For("nvr", 1, ScopeCamera); ok {
		t.Fatal("zero Set has rules")
	}
}

func TestScopeOf(t *testing.T) {
	if ScopeOf(model.Event{Source: model.SourceAI}) != ScopeAI || ScopeOf(model.Event{Kind: model.EventTamper}) != ScopeCamera {
		t.Fatal("scope")
	}
}

func TestMatch(t *testing.T) {
	loc := time.UTC
	// Thursday 2026-12-17 14:00 UTC.
	now := time.Date(2026, 12, 17, 14, 0, 0, 0, loc)
	aiIn := model.Event{Kind: model.EventPerson, Source: model.SourceAI, Zones: []string{"z1"}, Start: now}
	aiOut := model.Event{Kind: model.EventPerson, Source: model.SourceAI, Start: now}
	tamper := model.Event{Kind: model.EventTamper, Start: now}

	gate := part(t, ScopeAI, 2, Part{Enabled: true, Kinds: kinds(model.EventPerson), Zones: []string{"z1"}})
	cases := []struct {
		name string
		p    Part
		e    model.Event
		want string
	}{
		{"in zone", gate, aiIn, ""},
		{"outside zone", gate, aiOut, Zone},
		{"kind", gate, model.Event{Kind: model.EventVehicle, Source: model.SourceAI, Zones: []string{"z1"}, Start: now}, Kind},
		{"off", part(t, ScopeAI, 2, Part{Kinds: kinds(model.EventPerson)}), aiIn, RuleOff},
		{"camera covered", part(t, ScopeCamera, 0, Part{Enabled: true, Kinds: kinds(model.EventTamper, model.EventVideoLoss)}), tamper, ""},
		{"no zone", part(t, ScopeAI, 0, Part{Enabled: true, Kinds: kinds(model.EventPerson)}), aiOut, ""},
		{"stale", gate, model.Event{Kind: model.EventPerson, Source: model.SourceAI, Zones: []string{"z1"}, Start: now.Add(-time.Hour)}, Stale},
	}
	for _, c := range cases {
		if got := Match(c.p, c.e, now, loc); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}

	// Schedule: Monday to Friday 08:00-18:00 only.
	b := []byte(strings.Repeat("-", ScheduleHours))
	for d := 0; d < 5; d++ {
		for h := 8; h < 18; h++ {
			b[d*24+h] = 'a'
		}
	}
	work := part(t, ScopeCamera, 1, Part{Enabled: true, Kinds: kinds(model.EventTamper), Schedule: string(b)})
	if got := Match(work, tamper, now, loc); got != "" {
		t.Fatalf("Thursday 14:00: %q", got)
	}
	night := now.Add(8 * time.Hour) // Thursday 22:00
	if got := Match(work, model.Event{Kind: model.EventTamper, Start: night}, night, loc); got != Schedule {
		t.Fatalf("Thursday 22:00: %q", got)
	}
	sat := time.Date(2026, 12, 19, 10, 0, 0, 0, loc)
	if got := Match(work, model.Event{Kind: model.EventTamper, Start: sat}, sat, loc); got != Schedule {
		t.Fatalf("Saturday: %q", got)
	}
	// The schedule follows the given clock: 14:00 UTC is 21:00 in Hanoi.
	hcm := time.FixedZone("ICT", 7*3600)
	if got := Match(work, tamper, now, hcm); got != Schedule {
		t.Fatalf("Hanoi 21:00: %q", got)
	}
}

func TestScheduleSlot(t *testing.T) {
	mon := time.Date(2026, 12, 14, 0, 30, 0, 0, time.UTC)
	sun := time.Date(2026, 12, 20, 23, 59, 0, 0, time.UTC)
	if ScheduleSlot(mon, time.UTC) != 0 || ScheduleSlot(sun, time.UTC) != ScheduleHours-1 {
		t.Fatal("slots")
	}
}

func TestPruneZones(t *testing.T) {
	r := Rule{AI: &Part{Zones: []string{"z1", "z2"}}}
	if !r.PruneZones([]string{"z2", "z3"}) || len(r.AI.Zones) != 1 || r.AI.Zones[0] != "z2" {
		t.Fatalf("pruned %v", r.AI.Zones)
	}
	if r.PruneZones([]string{"z2"}) {
		t.Fatal("nothing to prune")
	}
	if (&Rule{Camera: &Part{}}).PruneZones(nil) {
		t.Fatal("no AI part, nothing to prune")
	}
}
