package face

import (
	"math"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// fake answers with fixed outputs.
type fake struct{ out map[string][]float32 }

func (f fake) Run([]int64, []float32) (map[string][]float32, error) { return f.out, nil }

// yunet is a detector output with one face at cell (c, r) of stride 8.
func yunet(c, r int, w, h float64) map[string][]float32 {
	o := map[string][]float32{}
	for _, s := range []string{"8", "16", "32"} {
		n := map[string]int{"8": 80, "16": 40, "32": 20}[s]
		o["cls_"+s], o["obj_"+s] = make([]float32, n*n), make([]float32, n*n)
		o["bbox_"+s], o["kps_"+s] = make([]float32, 4*n*n), make([]float32, 10*n*n)
	}
	i := r*80 + c
	o["cls_8"][i], o["obj_8"][i] = 0.9, 0.9
	o["bbox_8"][4*i+2], o["bbox_8"][4*i+3] = float32(math.Log(w/8)), float32(math.Log(h/8))
	for k, p := range [5]Point{{-1, -1}, {1, -1}, {0, 0}, {-1, 1}, {1, 1}} {
		o["kps_8"][10*i+2*k], o["kps_8"][10*i+2*k+1] = p.X, p.Y
	}
	return o
}

func TestFindScalesBack(t *testing.T) {
	// A 1280 px wide picture is halved for the model: results double.
	d := &Detector{Model: fake{yunet(20, 10, 40, 48)}}
	fs, err := d.Find(vision.NewRGB(1280, 720))
	if err != nil || len(fs) != 1 {
		t.Fatalf("faces = %v, %v", fs, err)
	}
	f := fs[0]
	if math.Abs(float64(f.Box.X1)-280) > 0.5 || math.Abs(float64(f.Box.W())-80) > 0.5 || math.Abs(float64(f.Box.H())-96) > 0.5 {
		t.Errorf("box = %+v", f.Box)
	}
	if e := f.EyeDist(); math.Abs(e-32) > 0.1 {
		t.Errorf("eyes %.1f px apart, want 32", e)
	}
	if f.Turn() > 0.01 {
		t.Errorf("turn = %.2f for a face looking at the camera", f.Turn())
	}
	if _, err := (&Detector{Model: fake{map[string][]float32{}}}).Find(vision.NewRGB(64, 64)); err == nil {
		t.Error("a model with other outputs must be refused")
	}
}

func TestAlignPutsMarksInPlace(t *testing.T) {
	// White dots at the marks of a rotated, scaled face land on the template.
	img := vision.NewRGB(400, 400)
	var f Face
	const k, ang = 1.6, 0.35
	for i, p := range template {
		x := k*(math.Cos(ang)*float64(p.X)-math.Sin(ang)*float64(p.Y)) + 120
		y := k*(math.Sin(ang)*float64(p.X)+math.Cos(ang)*float64(p.Y)) + 80
		f.Marks[i] = Point{float32(x), float32(y)}
		for dy := -3; dy <= 3; dy++ {
			for dx := -3; dx <= 3; dx++ {
				o := ((int(y+0.5)+dy)*400 + int(x+0.5) + dx) * 3
				img.Pix[o], img.Pix[o+1], img.Pix[o+2] = 255, 255, 255
			}
		}
	}
	al, err := Align(img, f)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range template {
		if v := al.Pix[(int(p.Y+0.5)*AlignedSize+int(p.X+0.5))*3]; v < 200 {
			t.Errorf("mark %d is not at the template's place (%d)", i, v)
		}
	}
	if _, err := Align(img, Face{}); err == nil {
		t.Error("marks in one point must be refused")
	}
}

func vec(x ...float32) Vector { v, _ := normalise(x); return v }

func TestGallery(t *testing.T) {
	g := &Gallery{People: []Person{
		{ID: "con", Vectors: []Vector{vec(1, 0, 0), vec(1, 0.1, 0)}},
		{ID: "me", Vectors: []Vector{vec(0, 1, 0)}},
		{ID: "old-model", Vectors: []Vector{vec(1, 0)}}, // another model's vectors
	}}
	m, ok := g.Best(vec(1, 0.05, 0))
	if !ok || m.ID != "con" || m.Score < 0.99 || m.Next > 0.2 {
		t.Errorf("match = %+v", m)
	}
	if _, ok := (&Gallery{}).Best(vec(1, 0, 0)); ok {
		t.Error("an empty gallery matches nobody")
	}
	if p := g.AlikePeople(0.5); len(p) != 0 {
		t.Errorf("alike = %v", p)
	}
	// Somebody rather like con, whom the user said is not her.
	twin := vec(0.6, 0, 0.8)
	if m, _ := g.Best(twin); m.ID != "con" {
		t.Errorf("before = %+v", m)
	}
	g.People[0].Not = []Vector{vec(0.62, 0.05, 0.78)}
	if m, _ := g.Best(twin); m.ID == "con" {
		t.Errorf("still asked about after the answer: %+v", m)
	}
	if m, _ := g.Best(vec(1, 0.05, 0.1)); m.ID != "con" || m.Score < 0.99 {
		t.Errorf("con herself must not suffer: %+v", m)
	}
	g.People[1].Vectors = append(g.People[1].Vectors, vec(1, 0.05, 0))
	if p := g.AlikePeople(0.5); len(p) != 1 {
		t.Errorf("alike = %v, want con and me", p)
	}
}

func TestVote(t *testing.T) {
	r := Rule{Sure: 0.5, Maybe: 0.35, Margin: 0.1, Faces: 3}
	con := Match{ID: "con", Score: 0.6, Next: 0.2}
	for _, c := range []struct {
		name string
		ms   []Match
		want Level
	}{
		{"three good faces", []Match{con, con, con}, Sure},
		{"too few faces", []Match{con, con}, Maybe},
		{"no face", nil, None},
		{"nobody alike", []Match{{ID: "con", Score: 0.1}, {ID: "me", Score: 0.2}}, None},
		{"brother nearly as alike", []Match{{"con", 0.6, 0.55}, {"con", 0.6, 0.55}, {"con", 0.6, 0.55}}, Maybe},
		{"weak scores", []Match{{"con", 0.4, 0}, {"con", 0.4, 0}, {"con", 0.4, 0}}, Maybe},
		{"most faces match nobody", []Match{con, con, con, {}, {}, {}}, Maybe},
		{"split between two", []Match{con, con, con, {"me", 0.6, 0.2}, {"me", 0.6, 0.2}, {"me", 0.6, 0.2}}, Maybe},
	} {
		var v Vote
		for _, m := range c.ms {
			v.Add(m)
		}
		if a := v.Decide(r); a.Level != c.want {
			t.Errorf("%s: %+v, want %v", c.name, a, c.want)
		}
	}
}
