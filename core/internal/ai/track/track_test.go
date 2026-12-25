package track

import (
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

var t0 = time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)

func at(i int) time.Time { return t0.Add(time.Duration(i) * 200 * time.Millisecond) }

func det(x, y float32, score float32, c vision.Class) vision.Detection {
	return vision.Detection{Box: vision.Box{X1: x, Y1: y, X2: x + 40, Y2: y + 100}, Score: score, Class: c}
}

func TestFollowsMovingObject(t *testing.T) {
	tr := New(Config{})
	var id uint64
	for i := 0; i < 20; i++ {
		alive, _ := tr.Update(at(i), []vision.Detection{det(float32(10+i*8), 50, 0.9, vision.Person)})
		if len(alive) != 1 {
			t.Fatalf("frame %d: %d tracks", i, len(alive))
		}
		if id == 0 {
			id = alive[0].ID
		} else if alive[0].ID != id {
			t.Fatalf("frame %d: track id changed %d -> %d", i, id, alive[0].ID)
		}
	}
	alive, _ := tr.Update(at(20), nil)
	tk := alive[0]
	if tk.Hits != 20 || tk.Strong != 20 || !tk.Lost || tk.Class() != vision.Person || tk.Moved < 1.5 {
		t.Fatalf("track %+v", tk)
	}
}

func TestLowScoreKeepsTrackButCannotStartOne(t *testing.T) {
	tr := New(Config{})
	tr.Update(at(0), []vision.Detection{det(10, 10, 0.9, vision.Person)})
	// Occluded: only weak detections for a while.
	for i := 1; i <= 5; i++ {
		alive, _ := tr.Update(at(i), []vision.Detection{det(10+float32(i), 10, 0.3, vision.Person)})
		if len(alive) != 1 || alive[0].Lost || alive[0].Hits != i+1 || alive[0].Strong != 1 {
			t.Fatalf("frame %d: %+v", i, alive)
		}
	}
	// A weak detection elsewhere starts nothing.
	alive, _ := tr.Update(at(6), []vision.Detection{det(300, 300, 0.4, vision.Person)})
	if len(alive) != 1 || !alive[0].Lost {
		t.Fatalf("weak detection started a track: %+v", alive)
	}
}

func TestGroupsDoNotMix(t *testing.T) {
	tr := New(Config{})
	tr.Update(at(0), []vision.Detection{det(10, 10, 0.9, vision.Person)})
	alive, _ := tr.Update(at(1), []vision.Detection{det(10, 10, 0.9, vision.Car)})
	if len(alive) != 2 {
		t.Fatalf("want a person and a car track, got %d", len(alive))
	}
}

func TestVehicleClassVotes(t *testing.T) {
	tr := New(Config{})
	classes := []vision.Class{vision.Car, vision.Truck, vision.Car, vision.Car}
	var alive []*Track
	for i, c := range classes {
		alive, _ = tr.Update(at(i), []vision.Detection{det(10, 10, 0.9, c)})
	}
	if len(alive) != 1 || alive[0].Class() != vision.Car {
		t.Fatalf("class %v", alive[0].Class())
	}
}

func TestDropsAfterMaxLost(t *testing.T) {
	tr := New(Config{MaxLost: time.Second})
	tr.Update(at(0), []vision.Detection{det(10, 10, 0.9, vision.Person)})
	alive, dropped := tr.Update(at(5), nil) // 1 s later
	if len(alive) != 1 || len(dropped) != 0 {
		t.Fatalf("dropped too early")
	}
	alive, dropped = tr.Update(at(6), nil)
	if len(alive) != 0 || len(dropped) != 1 {
		t.Fatalf("not dropped: alive %d dropped %d", len(alive), len(dropped))
	}
}

func TestTwoCrossingPeopleKeepIDs(t *testing.T) {
	tr := New(Config{})
	var a, b uint64
	for i := 0; i < 15; i++ {
		x1, x2 := float32(10+i*12), float32(300-i*12)
		alive, _ := tr.Update(at(i), []vision.Detection{det(x1, 50, 0.9, vision.Person), det(x2, 60, 0.85, vision.Person)})
		if len(alive) != 2 {
			t.Fatalf("frame %d: %d tracks", i, len(alive))
		}
		if i == 0 {
			a, b = alive[0].ID, alive[1].ID
		}
	}
	// The left starter must have ended up on the right.
	alive, _ := tr.Update(at(15), nil)
	for _, tk := range alive {
		if tk.ID == a && tk.Box.X1 < 150 || tk.ID == b && tk.Box.X1 > 150 {
			t.Fatalf("ids swapped: %+v", tk)
		}
	}
}

func TestCustomClassesAreOwnGroups(t *testing.T) {
	helmet, _ := vision.ClassNamed("helmet")
	fire, _ := vision.ClassNamed("fire")
	if GroupOf(helmet) == GroupOf(fire) || GroupOf(helmet) == GroupPerson || GroupOf(helmet) == GroupVehicle {
		t.Fatalf("groups %v %v", GroupOf(helmet), GroupOf(fire))
	}
	tr := New(Config{})
	tr.Update(at(0), []vision.Detection{det(10, 10, 0.9, vision.Person)})
	tr.Update(at(1), []vision.Detection{det(10, 10, 0.9, helmet)})
	alive, _ := tr.Update(at(2), []vision.Detection{det(10, 10, 0.9, fire)})
	if len(alive) != 3 {
		t.Fatalf("want person, helmet and fire tracks, got %d", len(alive))
	}
}

func TestFastObjectWithoutOverlapKeepsItsTrack(t *testing.T) {
	// 40 px wide, 60 px a frame sideways: no frame overlaps the last.
	ids := func(cfg Config) map[uint64]bool {
		tr := New(cfg)
		seen := map[uint64]bool{}
		for i := 0; i < 10; i++ {
			alive, _ := tr.Update(at(i), []vision.Detection{det(float32(10+i*60), 50, 0.9, vision.Motorcycle)})
			for _, tk := range alive {
				if !tk.Lost {
					seen[tk.ID] = true
				}
			}
		}
		return seen
	}
	if n := len(ids(Config{})); n != 1 {
		t.Fatalf("%d tracks, want 1", n)
	}
	if n := len(ids(Config{Near: -1})); n < 2 {
		t.Fatalf("off: %d tracks", n)
	}
}

func TestNearNeedsLikeSizeAndDistance(t *testing.T) {
	for name, d := range map[string]vision.Detection{
		"far":   det(250, 50, 0.9, vision.Motorcycle), // 2 box sides away
		"small": {Box: vision.Box{X1: 70, Y1: 120, X2: 85, Y2: 150}, Score: 0.9, Class: vision.Motorcycle},
		"group": det(70, 50, 0.9, vision.Person),
	} {
		tr := New(Config{})
		a, _ := tr.Update(at(0), []vision.Detection{det(10, 50, 0.9, vision.Motorcycle)})
		alive, _ := tr.Update(at(1), []vision.Detection{d})
		for _, tk := range alive {
			if tk.ID == a[0].ID && !tk.Lost {
				t.Errorf("%s: the old track took the detection", name)
			}
		}
	}
}
