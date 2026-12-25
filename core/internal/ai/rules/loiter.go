package rules

import (
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

// loiter: someone stays in an area longer than N seconds. One violation per
// visit: the track must leave the area (LeaveGrace) to be reported again.

func init() {
	Register(Type{Type: "loiter", Group: GroupBehaviour, Zone: NeedArea,
		Classes: []string{"person"},
		Params:  []Param{{Name: "seconds", Kind: ParamNumber, Unit: "s", Min: 5, Max: 3600, Step: 1, Default: 60}}},
		newLoiter)
}

type loiter struct {
	s    Spec
	area string
	min  time.Duration
	done map[uint64]time.Time // track -> the visit (entry time) reported
}

func newLoiter(s Spec, z zone.Zone) (Rule, error) {
	return &loiter{s: s, area: z.ID, min: secs(s.Num("seconds")), done: map[uint64]time.Time{}}, nil
}

func (r *loiter) Frame(f *Frame) []Violation {
	if f.CameraMoved {
		return nil
	}
	var out []Violation
	for _, o := range f.Objects {
		since, in := o.In[r.area]
		if !in || o.Lost || !classOK(r.s.Classes, o.Class) {
			continue
		}
		if d, ok := r.done[o.ID]; ok && d.Equal(since) {
			continue
		}
		if stay := f.T.Sub(since); stay >= r.min {
			r.done[o.ID] = since
			out = append(out, Violation{Key: o.ID, Class: o.Class, Start: since, At: f.T,
				Detail: map[string]any{"seconds": round1(stay.Seconds())}, Box: o.BoxSlice()})
		}
	}
	return out
}

func (r *loiter) End(t *TrackEnd) []Violation {
	delete(r.done, t.ID)
	return nil
}

func secs(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }
