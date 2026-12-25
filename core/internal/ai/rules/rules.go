// Package rules is the rules engine of vnvr-ai: after
// the tracker, the channel filter and the counter, each of a channel's rules
// looks at the frame and reports violations (someone loitering, a vehicle
// parked too long, a crowd, a line crossed the wrong way...).
//
// A rule type is a small module that registers itself in init() with its
// table entry (zone it needs, default classes, parameters) and a Factory.
// What every rule needs (how long a track has been in an area, how long it
// has stood still, which lines it crossed this frame, whether the camera is
// turning) is measured once by the Engine and handed to the rules in Frame.
//
// Adding a type is: a module here, an entry in its init(), and its strings
// in the UI. No protocol change, no migration: a violation's measurements
// travel in Violation.Detail, a free-form object.
//
// The package depends on zone only, so the core (validation, ai.rules.types)
// and vnvr-ai (the engine) both use it.
package rules

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

const (
	// MaxRules is the most rules one channel may have.
	MaxRules = 16
	maxName  = 40
	// ScheduleHours is one cell per hour of a week, Monday 00:00 first,
	// like alert rules.
	ScheduleHours = 7 * 24
)

var idRE = regexp.MustCompile(`^[a-z0-9]{1,16}$`)

func invalidf(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{zone.ErrInvalid}, a...)...)
}

// Spec is one rule of a channel, as stored in its AI settings and sent to
// vnvr-ai in the Hello.
type Spec struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Name string `json:"name,omitempty"`
	// Zones are ids of the channel's zones (areas or lines, as the type
	// needs).
	Zones []string `json:"zones"`
	// Classes the rule applies to; empty: the type's defaults.
	Classes []string `json:"classes,omitempty"`
	// Params are the type's own (Type.Params); missing ones take their
	// default. Numbers are float64, enums strings.
	Params map[string]any `json:"params,omitempty"`
	// Schedule is "" (always) or 168 cells of 'a' (on) or '-' (off), in
	// the computer's local time.
	Schedule string `json:"schedule,omitempty"`
	Enabled  bool   `json:"enabled"`
}

// Num returns a number parameter (its default when missing).
func (s Spec) Num(name string) float64 {
	if v, ok := s.Params[name].(float64); ok {
		return v
	}
	if t, ok := lookup(s.Type); ok {
		for _, p := range t.Params {
			if p.Name == name {
				return p.Default
			}
		}
	}
	return 0
}

// Str returns an enum parameter (its default when missing).
func (s Spec) Str(name string) string {
	if v, ok := s.Params[name].(string); ok {
		return v
	}
	if t, ok := lookup(s.Type); ok {
		for _, p := range t.Params {
			if p.Name == name {
				return p.DefaultStr
			}
		}
	}
	return ""
}

// Param kinds.
const (
	ParamNumber = "number"
	ParamEnum   = "enum"
)

// Param describes one parameter of a type, so the UI can build its form.
type Param struct {
	Name       string   `json:"name"`
	Kind       string   `json:"kind"` // ParamNumber or ParamEnum
	Unit       string   `json:"unit,omitempty"`
	Min        float64  `json:"min,omitempty"`
	Max        float64  `json:"max,omitempty"`
	Step       float64  `json:"step,omitempty"` // 1: whole numbers
	Default    float64  `json:"default,omitempty"`
	Options    []string `json:"options,omitempty"`
	DefaultStr string   `json:"defaultStr,omitempty"`
}

// Zone kinds a type needs.
const (
	NeedArea = zone.TypeArea
	NeedLine = zone.TypeLine
)

// Groups of types (how the UI sorts them).
const (
	GroupBehaviour = "behaviour"
	GroupTraffic   = "traffic"
)

// Type is one entry of the table of rule types.
type Type struct {
	Type  string `json:"type"`
	Group string `json:"group"`
	// Zone is the kind of zone the rule points at (NeedArea or NeedLine);
	// a rule has exactly one.
	Zone string `json:"zone"`
	// Classes are the defaults; Choices what may be picked (empty: any).
	Classes []string `json:"classes"`
	Choices []string `json:"choices,omitempty"`
	Params  []Param  `json:"params"`
	// Ready is false for a type that is announced but not built yet
	// (traffic types): listed so the UI can say "coming", refused by
	// Normalize.
	Ready bool `json:"ready"`

	factory Factory
}

// Factory makes a rule from its checked spec and the zone it points at.
type Factory func(spec Spec, z zone.Zone) (Rule, error)

// Rule is one running rule of a channel. It is not safe for concurrent use.
type Rule interface {
	// Frame sees every frame after the tracker, the filter and the
	// counter.
	Frame(f *Frame) []Violation
	// End is called when a track ends.
	End(t *TrackEnd) []Violation
}

var (
	regMu sync.RWMutex
	reg   = map[string]Type{}
)

// Register adds a rule type; f nil announces a type that is not built yet.
// Each module calls it in init(). Registering a type twice panics.
func Register(t Type, f Factory) {
	regMu.Lock()
	defer regMu.Unlock()
	if _, dup := reg[t.Type]; dup {
		panic("rules: type registered twice: " + t.Type)
	}
	t.factory = f
	t.Ready = f != nil
	if t.Classes == nil {
		t.Classes = []string{}
	}
	if t.Params == nil {
		t.Params = []Param{}
	}
	reg[t.Type] = t
}

func lookup(typ string) (Type, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	t, ok := reg[typ]
	return t, ok
}

// Types lists every registered type: ready ones first, then by group and
// registration name.
func Types() []Type {
	regMu.RLock()
	out := make([]Type, 0, len(reg))
	for _, t := range reg {
		out = append(out, t)
	}
	regMu.RUnlock()
	order := map[string]int{"line_cross": 0, "loiter": 1, "parked": 2, "crowd": 3}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Ready != b.Ready {
			return a.Ready
		}
		oa, ka := order[a.Type]
		ob, kb := order[b.Type]
		if ka && kb {
			return oa < ob
		}
		if ka != kb {
			return ka
		}
		return a.Type < b.Type
	})
	return out
}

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

// On reports whether a schedule allows t (in t's location).
func On(schedule string, t time.Time) bool {
	if schedule == "" {
		return true
	}
	day := (int(t.Weekday()) + 6) % 7
	return schedule[day*24+t.Hour()] == 'a'
}

// Normalize checks a channel's rules against its zones and returns them
// cleaned (never nil): known, ready types; unique ids; one zone of the kind
// the type needs; classes; parameters inside their bounds (missing ones
// filled with defaults); a valid schedule. Errors wrap zone.ErrInvalid.
func Normalize(specs []Spec, zones []zone.Zone) ([]Spec, error) {
	if len(specs) > MaxRules {
		return nil, invalidf("at most %d rules", MaxRules)
	}
	byID := map[string]zone.Zone{}
	for _, z := range zones {
		byID[z.ID] = z
	}
	out := make([]Spec, 0, len(specs))
	seen := map[string]bool{}
	for _, s := range specs {
		if !idRE.MatchString(s.ID) || seen[s.ID] {
			return nil, invalidf("rule id %q", s.ID)
		}
		seen[s.ID] = true
		t, ok := lookup(s.Type)
		if !ok {
			return nil, invalidf("rule type %q", s.Type)
		}
		if !t.Ready {
			return nil, invalidf("rule type %q is not available yet", s.Type)
		}
		if len([]rune(s.Name)) > maxName {
			return nil, invalidf("rule name too long")
		}
		if len(s.Zones) != 1 {
			return nil, invalidf("a %s rule has one zone", s.Type)
		}
		z, ok := byID[s.Zones[0]]
		if !ok {
			return nil, invalidf("rule zone %q", s.Zones[0])
		}
		if (t.Zone == NeedLine) != z.IsLine() {
			return nil, invalidf("a %s rule needs a %s", s.Type, t.Zone)
		}
		classes, err := zone.NormalizeClasses(s.Classes)
		if err != nil {
			return nil, err
		}
		if len(classes) == 0 {
			classes = slices.Clone(t.Classes)
		}
		for _, c := range classes {
			if len(t.Choices) > 0 && !slices.Contains(t.Choices, c) {
				return nil, invalidf("class %q for %s", c, s.Type)
			}
		}
		params, err := normParams(t, s.Params)
		if err != nil {
			return nil, err
		}
		if !ValidSchedule(s.Schedule) {
			return nil, invalidf("schedule")
		}
		if !slices.Contains([]byte(s.Schedule), '-') {
			s.Schedule = ""
		}
		out = append(out, Spec{ID: s.ID, Type: s.Type, Name: s.Name, Zones: []string{z.ID}, Classes: classes,
			Params: params, Schedule: s.Schedule, Enabled: s.Enabled})
	}
	return out, nil
}

func normParams(t Type, in map[string]any) (map[string]any, error) {
	out := map[string]any{}
	for k := range in {
		if !slices.ContainsFunc(t.Params, func(p Param) bool { return p.Name == k }) {
			return nil, invalidf("parameter %q for %s", k, t.Type)
		}
	}
	for _, p := range t.Params {
		v, has := in[p.Name]
		switch p.Kind {
		case ParamNumber:
			n := p.Default
			if has {
				f, ok := v.(float64)
				if !ok {
					if i, isInt := v.(int); isInt {
						f, ok = float64(i), true
					}
				}
				if !ok || math.IsNaN(f) || f < p.Min || f > p.Max {
					return nil, invalidf("parameter %s of %s: %v", p.Name, t.Type, v)
				}
				if p.Step == 1 && f != math.Trunc(f) {
					return nil, invalidf("parameter %s of %s is a whole number", p.Name, t.Type)
				}
				n = f
			}
			out[p.Name] = n
		case ParamEnum:
			s := p.DefaultStr
			if has {
				x, ok := v.(string)
				if !ok || !slices.Contains(p.Options, x) {
					return nil, invalidf("parameter %s of %s: %v", p.Name, t.Type, v)
				}
				s = x
			}
			out[p.Name] = s
		}
	}
	return out, nil
}

// Prune drops the rules whose zone is not in zones any more (the channel's
// zones changed) and reports whether any was dropped.
func Prune(specs []Spec, zones []zone.Zone) ([]Spec, bool) {
	out := specs[:0:0]
	for _, s := range specs {
		if len(s.Zones) == 1 && slices.ContainsFunc(zones, func(z zone.Zone) bool { return z.ID == s.Zones[0] }) {
			out = append(out, s)
		}
	}
	return out, len(out) != len(specs)
}

// classOK reports whether class is one of classes ("motorcycle" is
// "motorbike").
func classOK(classes []string, class string) bool {
	if class == "motorcycle" {
		class = "motorbike"
	}
	return slices.Contains(classes, class)
}
