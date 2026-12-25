package rules

import (
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

// parked: a vehicle stands still in an area longer than N minutes. Still
// means its bottom-centre stayed within Engine.StillMove box sides. One
// violation per stop: it must move (or leave) to be reported again.
//
// There is no traffic-jam guard here: in a car park every car standing still
// is normal. no_stopping (traffic, later) adds it.

func init() {
	Register(Type{Type: "parked", Group: GroupBehaviour, Zone: NeedArea,
		Classes: []string{"car", "truck", "bus"},
		Choices: []string{"car", "truck", "bus", "motorbike", "bicycle"},
		Params:  []Param{{Name: "minutes", Kind: ParamNumber, Unit: "min", Min: 0.5, Max: 1440, Default: 5}}},
		newParked)
}

type parked struct {
	s    Spec
	area string
	min  time.Duration
	done map[uint64]time.Time // track -> the stop reported (its start)
}

func newParked(s Spec, z zone.Zone) (Rule, error) {
	return &parked{s: s, area: z.ID, min: secs(s.Num("minutes") * 60), done: map[uint64]time.Time{}}, nil
}

func (r *parked) Frame(f *Frame) []Violation {
	if f.CameraMoved {
		return nil
	}
	var out []Violation
	for _, o := range f.Objects {
		since, in := o.In[r.area]
		if !in || o.Lost || !o.Vehicle || !classOK(r.s.Classes, o.Class) {
			continue
		}
		start := since
		if o.StillSince.After(start) {
			start = o.StillSince
		}
		if d, ok := r.done[o.ID]; ok && d.Equal(start) {
			continue
		}
		if stay := f.T.Sub(start); stay >= r.min {
			r.done[o.ID] = start
			out = append(out, Violation{Key: o.ID, Class: o.Class, Start: start, At: f.T,
				Detail: map[string]any{"minutes": round1(stay.Minutes())}, Box: o.BoxSlice()})
		}
	}
	return out
}

func (r *parked) End(t *TrackEnd) []Violation {
	delete(r.done, t.ID)
	return nil
}
