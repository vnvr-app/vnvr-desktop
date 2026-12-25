package stats

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
)

func TestListObjects(t *testing.T) {
	s, _ := newStore(t)
	s.ThumbDir = filepath.Join(t.TempDir(), "thumbs")
	ctx := context.Background()
	jpg := []byte{0xFF, 0xD8, 0xFF, 1, 2, 3}
	obj := func(min int, class, col, col2, conf, dir string) Object {
		at := t0.Add(time.Duration(min) * time.Minute)
		kind := "vehicle"
		if class == "person" {
			kind = "person"
		}
		return Object{DeviceID: "dev1", Channel: 1, Kind: kind, Class: class, First: at, Last: at.Add(time.Second), Dir: dir,
			Score: 0.8, Color: col, Color2: col2, Confidence: conf, Thumb: jpg}
	}
	red := rec(t, s, obj(0, "car", "red", "", "high", proto.DirIn))
	rec(t, s, obj(1, "car", "white", "", "medium", proto.DirOut))
	rec(t, s, obj(2, "motorcycle", "red", "", "medium", proto.DirPass))
	shirt := rec(t, s, obj(3, "person", "white", "black", "high", proto.DirPass))
	rec(t, s, obj(4, "person", "white", "blue", "low", proto.DirPass))
	rec(t, s, obj(5, "car", "unknown", "", "low", proto.DirIn))
	other := obj(0, "car", "red", "", "high", proto.DirIn)
	other.DeviceID = "dev2"
	rec(t, s, other)

	q := func(f func(*ObjectQuery)) ObjectPage {
		t.Helper()
		oq := ObjectQuery{Channels: []Channel{{"dev1", 1}}, From: t0.Add(-time.Hour), To: t0.Add(time.Hour)}
		f(&oq)
		p, err := s.List(ctx, oq)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	all := q(func(*ObjectQuery) {})
	if len(all.Objects) != 6 || all.Objects[0].Color != "unknown" || all.Next != "" {
		t.Fatalf("all: %d objects, first %+v", len(all.Objects), all.Objects[0])
	}
	if !bytes.Equal(all.Objects[0].Thumb, jpg) {
		t.Errorf("thumb %v", all.Objects[0].Thumb)
	}
	if p := q(func(q *ObjectQuery) { q.Colors = []string{"red"}; q.Classes = []string{"car"} }); len(p.Objects) != 1 || p.Objects[0].ID != red {
		t.Errorf("red car: %+v", p.Objects)
	}
	// "motorcycle" and "motorbike" are one class.
	if p := q(func(q *ObjectQuery) { q.Colors = []string{"red"}; q.Classes = []string{"motorbike"} }); len(p.Objects) != 1 {
		t.Errorf("red motorbike: %d", len(p.Objects))
	}
	// White shirt, black trousers.
	if p := q(func(q *ObjectQuery) { q.Colors = []string{"white"}; q.Colors2 = []string{"black"} }); len(p.Objects) != 1 || p.Objects[0].ID != shirt {
		t.Errorf("white over black: %+v", p.Objects)
	}
	if p := q(func(q *ObjectQuery) { q.Confidence = "medium" }); len(p.Objects) != 4 {
		t.Errorf("medium+: %d", len(p.Objects))
	}
	if p := q(func(q *ObjectQuery) { q.Confidence = "high"; q.Kinds = []string{"person"} }); len(p.Objects) != 1 {
		t.Errorf("high people: %d", len(p.Objects))
	}
	if p := q(func(q *ObjectQuery) { q.Dirs = []string{"in", "out"} }); len(p.Objects) != 3 {
		t.Errorf("in/out: %d", len(p.Objects))
	}
	// Paging: 4 + 2, newest first, no repeats.
	p1 := q(func(q *ObjectQuery) { q.Limit = 4 })
	p2 := q(func(q *ObjectQuery) { q.Limit = 4; q.Cursor = p1.Next })
	if len(p1.Objects) != 4 || p1.Next == "" || len(p2.Objects) != 2 || p2.Next != "" || p2.Objects[1].ID != red {
		t.Fatalf("pages %d (%q) + %d", len(p1.Objects), p1.Next, len(p2.Objects))
	}
	for _, bad := range []func(*ObjectQuery){
		func(q *ObjectQuery) { q.Colors = []string{"silver"} },
		func(q *ObjectQuery) { q.Dirs = []string{"up"} },
		func(q *ObjectQuery) { q.Confidence = "sure" },
		func(q *ObjectQuery) { q.Cursor = "x" },
		func(q *ObjectQuery) { q.Limit = 1000 },
		func(q *ObjectQuery) { q.From = q.To.Add(-40 * 24 * time.Hour) },
		func(q *ObjectQuery) { q.Channels = nil },
	} {
		oq := ObjectQuery{Channels: []Channel{{"dev1", 1}}, From: t0.Add(-time.Hour), To: t0.Add(time.Hour)}
		bad(&oq)
		if _, err := s.List(ctx, oq); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", oq, err)
		}
	}
	// Thumbs go with their day.
	day := filepath.Join(s.ThumbDir, t0.Format("20060102"))
	if _, err := os.Stat(day); err != nil {
		t.Fatal(err)
	}
	if err := s.Prune(ctx, t0.Add(32*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(day); !os.IsNotExist(err) {
		t.Errorf("day folder still there: %v", err)
	}
}

// Without a thumb folder objects are kept, without thumbs.
func TestListWithoutThumbDir(t *testing.T) {
	s, _ := newStore(t)
	rec(t, s, Object{DeviceID: "dev1", Channel: 1, Kind: "vehicle", Class: "car", First: t0, Last: t0, Dir: proto.DirPass, Thumb: []byte{1}})
	p, err := s.List(context.Background(), ObjectQuery{Channels: []Channel{{"dev1", 1}}, From: t0.Add(-time.Hour), To: t0.Add(time.Hour)})
	if err != nil || len(p.Objects) != 1 || p.Objects[0].Thumb != nil {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestWhiteAlsoFindsSilverVehicles(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	add := func(min int, kind, class, col string) int64 {
		at := t0.Add(time.Duration(min) * time.Minute)
		return rec(t, s, Object{DeviceID: "dev1", Channel: 1, Kind: kind, Class: class, First: at, Last: at.Add(time.Second),
			Dir: proto.DirPass, Score: 0.8, Color: col, Confidence: "medium"})
	}
	white := add(0, "vehicle", "car", "white")
	silver := add(1, "vehicle", "car", "grey")
	add(2, "person", "person", "grey") // a grey shirt is not a white one
	add(3, "vehicle", "car", "black")
	list := func(exact bool, cols ...string) []ListedObject {
		t.Helper()
		p, err := s.List(ctx, ObjectQuery{Channels: []Channel{{"dev1", 1}}, From: t0.Add(-time.Hour), To: t0.Add(time.Hour),
			Colors: cols, ExactColor: exact})
		if err != nil {
			t.Fatal(err)
		}
		return p.Objects
	}
	got := list(false, "white")
	if len(got) != 2 || got[0].ID != silver || !got[0].Near || got[1].ID != white || got[1].Near {
		t.Fatalf("white: %+v", got)
	}
	if got := list(false, "grey"); len(got) != 3 || !got[2].Near {
		t.Fatalf("grey: %+v", got)
	}
	if got := list(true, "white"); len(got) != 1 || got[0].ID != white {
		t.Fatalf("exact white: %+v", got)
	}
	if got := list(false, "white", "grey"); len(got) != 3 || got[0].Near || got[1].Near || got[2].Near {
		t.Fatalf("both asked: %+v", got)
	}
}
