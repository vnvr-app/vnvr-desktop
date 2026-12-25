package rules

import "github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"

// line_cross: an object of the rule's classes crosses its line in the
// chosen direction ("in" is towards the right-hand side of A->B on the
// screen, as for counting). One violation per track and rule.

// Directions of line_cross.
const (
	DirIn  = "in"
	DirOut = "out"
	DirAny = "any"
)

func init() {
	Register(Type{Type: "line_cross", Group: GroupBehaviour, Zone: NeedLine,
		Classes: []string{"person"},
		Params:  []Param{{Name: "dir", Kind: ParamEnum, Options: []string{DirIn, DirOut, DirAny}, DefaultStr: DirIn}}},
		newLineCross)
}

type lineCross struct {
	s    Spec
	line string
	dir  string
	done map[uint64]bool
}

func newLineCross(s Spec, z zone.Zone) (Rule, error) {
	return &lineCross{s: s, line: z.ID, dir: s.Str("dir"), done: map[uint64]bool{}}, nil
}

func (r *lineCross) Frame(f *Frame) []Violation {
	if f.CameraMoved {
		return nil
	}
	var out []Violation
	for _, c := range f.Crossings {
		if c.Line != r.line || r.done[c.ID] || (r.dir != DirAny && c.Dir != r.dir) {
			continue
		}
		o := find(f, c.ID)
		if o == nil || !classOK(r.s.Classes, o.Class) {
			continue
		}
		r.done[c.ID] = true
		out = append(out, Violation{Key: c.ID, Class: o.Class, Start: c.At, At: c.At,
			Detail: map[string]any{"dir": c.Dir}, Box: o.BoxSlice()})
	}
	return out
}

func (r *lineCross) End(t *TrackEnd) []Violation {
	delete(r.done, t.ID)
	return nil
}

func find(f *Frame, id uint64) *Object {
	for _, o := range f.Objects {
		if o.ID == id {
			return o
		}
	}
	return nil
}
