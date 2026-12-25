package face

import (
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/track"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// script answers each look with the next vector (nil: no face).
type script struct {
	vs []Vector
	n  int
}

func (s *script) Look(*vision.RGB, vision.Box) (Look, bool, error) {
	i := s.n
	s.n++
	if i >= len(s.vs) || s.vs[i] == nil {
		return Look{}, false, nil
	}
	f := Face{Box: vision.Box{X1: 40, Y1: 40, X2: 80, Y2: 90}}
	f.Marks[1].X = 20
	return Look{Face: f, Vector: s.vs[i]}, true, nil
}

func walk(vs ...Vector) (sure []Seen, end Seen, ended bool, looks int) {
	s := &script{vs: vs}
	c := NewCollector(s, &Gallery{People: []Person{{ID: "con", Vectors: []Vector{vec(1, 0, 0)}}, {ID: "me", Vectors: []Vector{vec(0, 1, 0)}}}}, Rule{}, Pace{})
	img := vision.NewRGB(200, 200)
	now := time.Now()
	tr := track.New(track.Config{})
	var alive []*track.Track
	for i := 0; i < 3; i++ {
		alive, _ = tr.Update(now.Add(time.Duration(i-3)*200*time.Millisecond), []vision.Detection{{Class: vision.Person, Score: 0.9, Box: vision.Box{X1: 20, Y1: 20, X2: 100, Y2: 190}}})
	}
	for i := 0; i < 20; i++ {
		x, _ := c.Push(now.Add(time.Duration(i)*200*time.Millisecond), img, alive)
		sure = append(sure, x...)
	}
	end, ended = c.End(alive[0].ID)
	return sure, end, ended, s.n
}

func TestCollector(t *testing.T) {
	con, stranger, near := vec(1, 0.2, 0.2), vec(0.1, 0.1, 1), vec(0.45, 0, 0.89)
	sure, _, ended, looks := walk(nil, con, con, nil, con, con, con)
	if len(sure) != 1 || sure[0].ID != "con" || sure[0].Portrait == nil || ended {
		t.Errorf("sure = %+v, ended %v", sure, ended)
	}
	if looks != 5 {
		t.Errorf("%d looks: it must stop once it knows who it is", looks)
	}
	if sure, end, ended, _ := walk(stranger, stranger, stranger, stranger); len(sure) != 0 || !ended || end.Level != None || end.Found != 4 || end.Portrait == nil {
		t.Errorf("a stranger = %+v %+v", sure, end)
	}
	if sure, end, ended, _ := walk(near, near, near, near); len(sure) != 0 || !ended || end.Level != Maybe || end.ID != "con" || end.Portrait == nil {
		t.Errorf("somebody a little alike = %+v %+v %v", sure, end, ended)
	}
	if _, end, _, _ := walk(con, stranger, stranger, nil); end.Level != Maybe || end.ID != "con" {
		t.Errorf("one face very much like her is worth asking about: %+v", end)
	}
	if _, end, _, _ := walk(near, stranger, nil); end.Level != None || end.ID != "con" {
		t.Errorf("one face a little alike is not worth asking about: %+v", end)
	}
	if _, end, ended, _ := walk(); !ended || end.Found != 0 || end.Looks == 0 || end.Portrait != nil {
		t.Errorf("no face at all = %+v %v", end, ended)
	}
}
