// Package alerts holds the per-camera alert rules: a rule per device (the default of its channels) and per channel (an
// override), and the check that decides whether an event may be sent to the
// notification providers. It is pure: no store, no network.
//
// A rule has two independent parts, one per place in the app where alerts
// are chosen: Camera (the device's own events: covered, video lost, motion,
// line crossing...) is set with the camera, AI (what VNVR's AI sees) is set
// in the AI page. Each part falls back on its own: a channel without an AI
// part uses the device's AI part even if it has its own Camera part.
package alerts

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Scopes: which part of a rule an event is checked against.
const (
	ScopeCamera = "camera"
	ScopeAI     = "ai"
)

// Scopes lists every scope, for validating requests.
var Scopes = []string{ScopeCamera, ScopeAI}

// ScopeOf is the part of a rule that decides about e: VNVR's AI events go
// to the AI part, everything a device sends to the Camera part.
func ScopeOf(e model.Event) string {
	if e.Source == model.SourceAI {
		return ScopeAI
	}
	return ScopeCamera
}

const (
	// DefaultCooldown is used when a part says 0.
	DefaultCooldown = 60
	// MaxCooldown is a day.
	MaxCooldown = 24 * 3600
	// ScheduleHours is one cell per hour of a week, Monday 00:00 first.
	ScheduleHours = 7 * 24
	// DeviceChannel is the channel number of a device's default rule.
	DeviceChannel = 0
	maxZones      = 4
)

// Results of a check, in the order they are tested.
const (
	NoRule     = "no-rule"
	RuleOff    = "rule-off"
	Kind       = "kind"
	Zone       = "zone"
	Schedule   = "schedule"
	Stale      = "stale"
	Cooldown   = "cooldown"
	Budget     = "budget" // violations of this rule type spent the hour's budget; held ones go out as one summary
	NoProvider = "no-provider"
	Quiet      = "quiet"
	Sent       = "sent"
)

// StaleAfter: an event that started longer ago is not sent (a recorder
// replaying its backlog after a reconnect).
const StaleAfter = 5 * time.Minute

// ErrInvalid wraps every validation error.
var ErrInvalid = errors.New("invalid alert rule")

// aiKinds are what VNVR's AI reports; other is a detector's own class,
// violation an AI rule's finding.
var aiKinds = []model.EventKind{model.EventPerson, model.EventVehicle, model.EventOther, model.EventViolation}

// FromAI reports whether VNVR's AI raises events of kind k.
func FromAI(k model.EventKind) bool { return slices.Contains(aiKinds, k) }

// Violation alert budget: at most
// MaxPerHour alerts per hour for violations of one rule type on one channel;
// the rest are held and sent as one summary when the hour ends. Violations
// do not use CooldownSec: two people loitering at once are two alerts.
const (
	DefaultMaxPerHour = 10
	MaxMaxPerHour     = 1000
)

// Part says which events of one scope alert.
type Part struct {
	Enabled bool              `json:"enabled"`
	Kinds   []model.EventKind `json:"kinds"`
	// Zones are ids of the channel's AI zones; empty means anywhere. Only
	// the AI part of a channel rule has them.
	Zones []string `json:"zones,omitempty"`
	// Schedule is "" (always) or 168 cells of 'a' (alert) or '-' (not).
	Schedule    string `json:"schedule,omitempty"`
	CooldownSec int    `json:"cooldownSec"`
	// MaxPerHour is the violation budget (0: DefaultMaxPerHour). AI part
	// only.
	MaxPerHour int `json:"maxPerHour,omitempty"`
}

// Budget is the violation alerts one rule type may send per hour.
func (p Part) Budget() int {
	if p.MaxPerHour > 0 {
		return p.MaxPerHour
	}
	return DefaultMaxPerHour
}

// Rule is what a device or channel stores: either part may be missing
// (nil: the channel follows its device for that scope, a device sends
// nothing for it).
type Rule struct {
	Camera *Part `json:"camera,omitempty"`
	AI     *Part `json:"ai,omitempty"`
}

// Get returns the part of scope (nil when missing).
func (r Rule) Get(scope string) *Part {
	if scope == ScopeAI {
		return r.AI
	}
	return r.Camera
}

// With returns r with the part of scope replaced (nil removes it).
func (r Rule) With(scope string, p *Part) Rule {
	if scope == ScopeAI {
		r.AI = p
	} else {
		r.Camera = p
	}
	return r
}

// Empty reports whether r has no part left (the row can be deleted).
func (r Rule) Empty() bool { return r.Camera == nil && r.AI == nil }

// Stored is a rule with the device and channel it belongs to; channel 0 is
// the device's default.
type Stored struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
	Rule     Rule   `json:"rule"`
}

func invalidf(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
}

// Normalize checks p as the part of scope in a rule of channel (0: the
// device default) and cleans it.
func (p *Part) Normalize(scope string, channel int) error {
	if !slices.Contains(Scopes, scope) {
		return invalidf("scope %q", scope)
	}
	allowed := model.EventKinds
	if scope == ScopeAI {
		allowed = aiKinds
	}
	kinds := []model.EventKind{}
	for _, k := range p.Kinds {
		if !slices.Contains(allowed, k) {
			return invalidf("event kind %q", k)
		}
		if !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	p.Kinds = kinds
	if len(p.Zones) > 0 && (scope != ScopeAI || channel == DeviceChannel) {
		return invalidf("zones belong to the AI part of a channel rule")
	}
	zones := []string{}
	for _, z := range p.Zones {
		if z == "" || len(z) > 16 {
			return invalidf("zone id")
		}
		if !slices.Contains(zones, z) {
			zones = append(zones, z)
		}
	}
	if len(zones) > maxZones {
		return invalidf("at most %d zones", maxZones)
	}
	p.Zones = zones
	if !ValidSchedule(p.Schedule) {
		return invalidf("schedule")
	}
	if p.Schedule == allWeek {
		p.Schedule = ""
	}
	if p.CooldownSec == 0 {
		p.CooldownSec = DefaultCooldown
	}
	if p.CooldownSec < 0 || p.CooldownSec > MaxCooldown {
		return invalidf("cooldown")
	}
	if p.MaxPerHour < 0 || p.MaxPerHour > MaxMaxPerHour || (p.MaxPerHour > 0 && scope != ScopeAI) {
		return invalidf("maxPerHour")
	}
	return nil
}

// Normalize checks both parts of r.
func (r *Rule) Normalize(channel int) error {
	for _, s := range Scopes {
		if p := r.Get(s); p != nil {
			if err := p.Normalize(s, channel); err != nil {
				return err
			}
		}
	}
	return nil
}

var allWeek = func() string {
	b := make([]byte, ScheduleHours)
	for i := range b {
		b[i] = 'a'
	}
	return string(b)
}()

// ValidSchedule reports whether s is "" or a full week of 'a' and '-'.
func ValidSchedule(s string) bool {
	if s == "" {
		return true
	}
	if len(s) != ScheduleHours {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] != 'a' && s[i] != '-' {
			return false
		}
	}
	return true
}

// ScheduleSlot is the cell of t's wall-clock hour in loc (Monday 00:00 is
// 0), like the recording schedule.
func ScheduleSlot(t time.Time, loc *time.Location) int {
	lt := t.In(loc)
	day := (int(lt.Weekday()) + 6) % 7
	return day*24 + lt.Hour()
}

// legacy is the one-part rule stored before the split (2026-12-18):
// source chose which events it applied to.
type legacy struct {
	Enabled     *bool             `json:"enabled"`
	Kinds       []model.EventKind `json:"kinds"`
	Source      string            `json:"source"`
	Zones       []string          `json:"zones"`
	Schedule    string            `json:"schedule"`
	CooldownSec int               `json:"cooldownSec"`
}

// fromLegacy turns an old rule into parts: "ai" → AI, "device" → Camera,
// "any" → both. Kinds the AI part cannot have are dropped from it, and
// zones stay with the AI part only.
func fromLegacy(l legacy) Rule {
	base := Part{Enabled: *l.Enabled, Kinds: l.Kinds, Schedule: l.Schedule, CooldownSec: l.CooldownSec}
	var r Rule
	if l.Source != "ai" {
		cam := base
		cam.Kinds = slices.Clone(l.Kinds)
		r.Camera = &cam
	}
	if l.Source != "device" {
		a := base
		a.Kinds = slices.DeleteFunc(slices.Clone(l.Kinds), func(k model.EventKind) bool { return !slices.Contains(aiKinds, k) })
		a.Zones = slices.Clone(l.Zones)
		r.AI = &a
	}
	return r
}

// Decode reads a stored rule (either form); the channel decides what is
// valid.
func Decode(raw string, channel int) (Rule, error) {
	var l legacy
	if err := json.Unmarshal([]byte(raw), &l); err != nil {
		return Rule{}, invalidf("unreadable")
	}
	var r Rule
	if l.Enabled != nil {
		r = fromLegacy(l)
	} else if err := json.Unmarshal([]byte(raw), &r); err != nil {
		return Rule{}, invalidf("unreadable")
	}
	if err := r.Normalize(channel); err != nil {
		return Rule{}, err
	}
	return r, nil
}

type key struct {
	device  string
	channel int
}

// Set is every rule, ready to look up. The zero value has none.
type Set struct {
	m map[key]Rule
}

// NewSet indexes rules; later entries win over earlier ones.
func NewSet(list []Stored) Set {
	s := Set{m: make(map[key]Rule, len(list))}
	for _, x := range list {
		s.m[key{x.DeviceID, x.Channel}] = x.Rule
	}
	return s
}

// For returns the part of scope in force for a channel: the
// channel's own part, else the device's. ok is false when neither exists.
func (s Set) For(deviceID string, channel int, scope string) (p Part, ok bool) {
	if r, has := s.m[key{deviceID, channel}]; has {
		if x := r.Get(scope); x != nil {
			return *x, true
		}
	}
	if r, has := s.m[key{deviceID, DeviceChannel}]; has {
		if x := r.Get(scope); x != nil {
			return *x, true
		}
	}
	return Part{}, false
}

// Match checks e against p at now (the part's own steps) and returns
// "" when it passes, else the first reason it does not.
func Match(p Part, e model.Event, now time.Time, loc *time.Location) string {
	if !p.Enabled {
		return RuleOff
	}
	if !slices.Contains(p.Kinds, e.Kind) {
		return Kind
	}
	if e.Source == model.SourceAI && len(p.Zones) > 0 && !slices.ContainsFunc(e.Zones, func(z string) bool { return slices.Contains(p.Zones, z) }) {
		return Zone
	}
	if p.Schedule != "" {
		if loc == nil {
			loc = time.Local
		}
		if p.Schedule[ScheduleSlot(now, loc)] != 'a' {
			return Schedule
		}
	}
	if !e.Start.IsZero() && now.Sub(e.Start) > StaleAfter {
		return Stale
	}
	return ""
}

// PruneZones drops zone ids that are not in keep from the AI part (a
// channel's zones changed); it reports whether anything was dropped.
func (r *Rule) PruneZones(keep []string) bool {
	if r.AI == nil {
		return false
	}
	out := r.AI.Zones[:0:0]
	for _, z := range r.AI.Zones {
		if slices.Contains(keep, z) {
			out = append(out, z)
		}
	}
	changed := len(out) != len(r.AI.Zones)
	r.AI.Zones = out
	return changed
}
