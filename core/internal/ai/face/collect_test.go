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
	// Told before they leave, once, and again when they do.
	if early, end, ended, _ := walk(stranger, stranger, stranger, stranger, stranger, stranger, stranger, stranger); len(early) != 1 || early[0].Level != None || early[0].Found != StrangerFaces || !ended || end.Level != None {
		t.Errorf("a stranger who stays = %+v %+v", early, end)
	}
	// Seen badly at first, known in the end.
	if l, _, ended, _ := walk(stranger, stranger, stranger, stranger, stranger, stranger, con, con, con, con, con); len(l) == 0 || l[len(l)-1].Level != Sure && !ended {
		t.Errorf("known later = %+v", l)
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

type faceScript struct {
	ls []Look
	n  int
}

func (s *faceScript) Look(*vision.RGB, vision.Box) (Look, bool, error) {
	i := s.n
	s.n++
	if i >= len(s.ls) {
		return Look{}, false, nil
	}
	return s.ls[i], true, nil
}

func frontalLook(score float32, v Vector) Look {
	f := Face{Score: score, Box: vision.Box{X1: 40, Y1: 40, X2: 84, Y2: 96}}
	f.Marks = [5]Point{{X: 51, Y: 60}, {X: 73, Y: 60}, {X: 62, Y: 70}, {X: 54, Y: 80}, {X: 70, Y: 80}}
	return Look{Face: f, Vector: v}
}

func runFaceScript(g *Gallery, ls ...Look) (out []Seen, end Seen, ended bool) {
	s := &faceScript{ls: ls}
	c := NewCollector(s, g, Rule{}, Pace{})
	img := vision.NewRGB(200, 200)
	now := time.Now()
	tr := track.New(track.Config{})
	var alive []*track.Track
	for i := 0; i < 3; i++ {
		alive, _ = tr.Update(now.Add(time.Duration(i-3)*200*time.Millisecond), []vision.Detection{{Class: vision.Person, Score: 0.9, Box: vision.Box{X1: 20, Y1: 20, X2: 100, Y2: 190}}})
	}
	for i := range len(ls) {
		x, _ := c.Push(now.Add(time.Duration(i)*200*time.Millisecond), img, alive)
		out = append(out, x...)
	}
	end, ended = c.End(alive[0].ID)
	return out, end, ended
}

func TestCollectorCentroidAndFastStranger(t *testing.T) {
	g := &Gallery{People: []Person{
		{ID: "con", Vectors: []Vector{vec(1, 0, 0, 0)}},
		{ID: "me", Vectors: []Vector{vec(0, 1, 0, 0)}},
	}}
	// Each frame scores 0.48 against "con" (Maybe <= s < Sure 0.50), with moderate
	// orthogonal noise (all step cosines >= 0.45 so it stays a coherent track):
	// f1·f2 = 0.48^2 + 0.75^2 - 0.455^2 = 0.58 >= 0.45.
	// f1+f2 norm = (0.539,0,0.842,0); f3=(0.48,0,0.30,0.824) => f3·c = 0.511 >= 0.45.
	// sum=(1.44,0,1.80,0.824), |sum|=2.448 => cos(centroid,con)=0.588 >= 0.50!
	f1 := frontalLook(0.9, vec(0.48, 0, 0.75, 0.455))
	f2 := frontalLook(0.9, vec(0.48, 0, 0.75, -0.455))
	f3 := frontalLook(0.9, vec(0.48, 0, 0.30, 0.824))
	out, _, ended := runFaceScript(g, f1, f2, f3)
	if len(out) != 1 || out[0].Level != Sure || out[0].ID != "con" || out[0].Portrait == nil || ended {
		t.Fatalf("centroid promotion failed: out=%+v ended=%v", out, ended)
	}

	// ID-switch guard: 2 frames of "con" then 3 frames of an orthogonal stranger must reset
	// the centroid and never promote to "con".
	con := frontalLook(0.9, vec(1, 0, 0, 0))
	str := frontalLook(0.9, vec(0, 0, 1, 0))
	out, end, _ := runFaceScript(g, con, con, str, str, str)
	for _, s := range out {
		if s.Level == Sure {
			t.Fatalf("ID-switch must not produce Sure: out=%+v", out)
		}
	}
	if end.Level == Sure {
		t.Fatalf("ID-switch end must not be Sure: end=%+v", end)
	}

	// Fast frontal stranger emits early in-view None at FastStrangerFaces (3).
	out, end, ended = runFaceScript(g, str, str, str, str)
	if len(out) != 1 || out[0].Level != None || out[0].Found != FastStrangerFaces || !ended || end.Level != None {
		t.Fatalf("fast frontal stranger failed: out=%+v end=%+v ended=%v", out, end, ended)
	}
}
