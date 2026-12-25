package recorder

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Mode is how a channel that is turned on records.
type Mode string

const (
	// ModeContinuous records all the time (the default).
	ModeContinuous Mode = "continuous"
	// ModeSchedule follows the channel's weekly schedule.
	ModeSchedule Mode = "schedule"
	// ModeEvents records only around events, all week.
	ModeEvents Mode = "events"
)

// Window is what a channel does during one hour.
type Window byte

const (
	WindowOff        Window = '-'
	WindowContinuous Window = 'c'
	WindowEvents     Window = 'e'
)

// ScheduleHours is the length of a schedule: Monday 00–01 first, Sunday
// 23–24 last.
const ScheduleHours = 7 * 24

// Event recording limits, in seconds.
const (
	DefaultPreSeconds  = 5
	MaxPreSeconds      = 30
	DefaultPostSeconds = 10
	MaxPostSeconds     = 120
)

// DefaultEventKinds start event recording when the user has not chosen.
var DefaultEventKinds = []model.EventKind{model.EventPerson, model.EventVehicle, model.EventMotion, model.EventLine, model.EventIntrusion}

// ErrBadSchedule is returned for a schedule that is not 168 of '-', 'c', 'e'.
var ErrBadSchedule = errors.New("invalid schedule")

// ValidSchedule reports whether s is a full week of known windows ("" is
// valid and means continuous all week).
func ValidSchedule(s string) bool {
	if s == "" {
		return true
	}
	if len(s) != ScheduleHours {
		return false
	}
	for i := 0; i < len(s); i++ {
		switch Window(s[i]) {
		case WindowOff, WindowContinuous, WindowEvents:
		default:
			return false
		}
	}
	return true
}

// ScheduleSlot is the schedule index of t's wall-clock hour in loc. It uses
// the local calendar day and hour, so a day boundary or a daylight saving
// change follows what the clock on the wall shows: the skipped hour simply
// never comes, and the repeated hour uses the same cell twice.
func ScheduleSlot(t time.Time, loc *time.Location) int {
	lt := t.In(loc)
	day := (int(lt.Weekday()) + 6) % 7 // Monday = 0
	return day*24 + lt.Hour()
}

// NextHourChange is the first instant after t at which the wall-clock hour
// in loc differs from t's. Every time zone's offset is a multiple of 15
// minutes, so it is found by stepping through quarter hours, which is safe
// across daylight saving changes.
func NextHourChange(t time.Time, loc *time.Location) time.Time {
	cur := t.In(loc)
	c := t.Truncate(15 * time.Minute)
	for range 12 {
		c = c.Add(15 * time.Minute)
		n := c.In(loc)
		if n.Hour() != cur.Hour() || n.YearDay() != cur.YearDay() {
			return c
		}
	}
	return c
}

// WindowAt is what cs asks for at t (the master switch is not considered).
func (cs ChannelSettings) WindowAt(t time.Time, loc *time.Location) Window {
	if !cs.Enabled {
		return WindowOff
	}
	switch cs.Mode {
	case ModeEvents:
		return WindowEvents
	case ModeSchedule:
		if len(cs.Schedule) != ScheduleHours {
			return WindowContinuous
		}
		return Window(cs.Schedule[ScheduleSlot(t, loc)])
	default:
		return WindowContinuous
	}
}

// normalize fills defaults and clamps values read from storage or a request.
func (cs *ChannelSettings) normalize() {
	if cs.Stream != model.StreamSub {
		cs.Stream = model.StreamMain
	}
	switch cs.Mode {
	case ModeContinuous, ModeSchedule, ModeEvents:
	default:
		cs.Mode = ModeContinuous
	}
	if !ValidSchedule(cs.Schedule) {
		cs.Schedule = ""
	}
	if cs.Schedule == "" {
		cs.Schedule = strings.Repeat(string(WindowContinuous), ScheduleHours)
	}
	if cs.EventKinds == nil {
		cs.EventKinds = slices.Clone(DefaultEventKinds)
	}
	kinds := cs.EventKinds[:0:0]
	for _, k := range cs.EventKinds {
		if slices.Contains(model.EventKinds, k) && !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	cs.EventKinds = kinds
	if cs.PreSeconds == nil {
		v := DefaultPreSeconds
		cs.PreSeconds = &v
	}
	if cs.PostSeconds == nil {
		v := DefaultPostSeconds
		cs.PostSeconds = &v
	}
	*cs.PreSeconds = min(max(*cs.PreSeconds, 0), MaxPreSeconds)
	*cs.PostSeconds = min(max(*cs.PostSeconds, 0), MaxPostSeconds)
}

func (cs ChannelSettings) pre() time.Duration {
	if cs.PreSeconds == nil {
		return DefaultPreSeconds * time.Second
	}
	return time.Duration(*cs.PreSeconds) * time.Second
}

func (cs ChannelSettings) post() time.Duration {
	if cs.PostSeconds == nil {
		return DefaultPostSeconds * time.Second
	}
	return time.Duration(*cs.PostSeconds) * time.Second
}
