package rules

import (
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

// crowd: at least N people (of the rule's classes) in an area together for
// at least M seconds. One violation per gathering; it ends when fewer than
// N are there for Gap (5 s), and only then can the next one be reported.

func init() {
	Register(Type{Type: "crowd", Group: GroupBehaviour, Zone: NeedArea,
		Classes: []string{"person"},
		Params: []Param{
			{Name: "count", Kind: ParamNumber, Min: 2, Max: 100, Step: 1, Default: 5},
			{Name: "seconds", Kind: ParamNumber, Unit: "s", Min: 0, Max: 3600, Step: 1, Default: 10},
		}},
		newCrowd)
}

// crowdGap is how long a gathering may thin out before it is over.
const crowdGap = 5 * time.Second

type crowd struct {
	s     Spec
	area  string
	count int
	min   time.Duration
	since time.Time // gathering began (zero: none)
	last  time.Time // last frame with enough people
	most  int
	sent  bool
}

func newCrowd(s Spec, z zone.Zone) (Rule, error) {
	return &crowd{s: s, area: z.ID, count: int(s.Num("count")), min: secs(s.Num("seconds"))}, nil
}

func (r *crowd) Frame(f *Frame) []Violation {
	if f.CameraMoved {
		r.since, r.sent, r.most = time.Time{}, false, 0
		return nil
	}
	n := 0
	for _, o := range f.Objects {
		if _, in := o.In[r.area]; in && classOK(r.s.Classes, o.Class) {
			n++
		}
	}
	if n < r.count {
		if !r.since.IsZero() && f.T.Sub(r.last) > crowdGap {
			r.since, r.sent, r.most = time.Time{}, false, 0
		}
		return nil
	}
	if r.since.IsZero() {
		r.since = f.T
	}
	r.last, r.most = f.T, max(r.most, n)
	if r.sent || f.T.Sub(r.since) < r.min {
		return nil
	}
	r.sent = true
	return []Violation{{Class: r.s.Classes[0], Start: r.since, At: f.T,
		Detail: map[string]any{"count": n, "seconds": round1(f.T.Sub(r.since).Seconds())}}}
}

func (r *crowd) End(*TrackEnd) []Violation { return nil }
