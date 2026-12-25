package gate

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

var t0 = time.Date(2026, 12, 21, 1, 0, 0, 0, time.UTC) // 08:00 in Vietnam

func newStore(t *testing.T) (*Store, *time.Time) {
	t.Helper()
	st, err := store.OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	now := t0
	return &Store{DB: st.DB(), Now: func() time.Time { return now }}, &now
}

// The usual yard: camera 1 sees vehicles coming in, camera 2 going out.
func yard(t *testing.T, s *Store, g Gate) Gate {
	t.Helper()
	if g.ID == "" {
		g = Gate{ID: "yard", Name: "Bãi xe", Kind: KindDepot, Enabled: true, AlertUnknown: true, Capacity: 50,
			Lanes: []Lane{{DeviceID: "dev1", Channel: 1, Role: RoleIn}, {DeviceID: "dev1", Channel: 2, Role: RoleOut}}}
	}
	if err := g.Check(nil); err != nil {
		t.Fatal(err)
	}
	g, err := s.PutGate(context.Background(), g)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func pass(t *testing.T, s *Store, ch int, text string, at time.Time, alts ...string) Outcome {
	t.Helper()
	conf := "high"
	if text == "" {
		conf = "unreadable"
	}
	os, err := s.Record(context.Background(), Pass{DeviceID: "dev1", Channel: ch, Dir: "pass", Plate: text, Alts: alts, Confidence: conf, Class: "car", At: at})
	if err != nil {
		t.Fatal(err)
	}
	if len(os) != 1 {
		t.Fatalf("outcomes %+v", os)
	}
	return os[0]
}

// An entry camera and an exit camera are linked: the exit closes the
// entry's visit, even with a look-alike character read differently.
func TestEntryAndExitCamerasLink(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	yard(t, s, Gate{})
	if _, _, err := s.PutVehicles(ctx, []Vehicle{{Plate: "51F-123.45", Name: "Xe 05", Group: "Tải"}}); err != nil {
		t.Fatal(err)
	}
	in := pass(t, s, 1, "51F12345", t0)
	if in.Dir != "in" || in.Visit.State != StateInside || in.Visit.VehicleName != "Xe 05" || in.Unknown {
		t.Fatalf("in %+v", in)
	}
	stranger := pass(t, s, 1, "30A99999", t0.Add(time.Minute))
	if !stranger.Unknown {
		t.Fatal("a vehicle not on the list is unknown")
	}
	// 7 read as 1 (look-alike) on the exit camera.
	out := pass(t, s, 2, "51F72345", t0.Add(3*time.Hour))
	if out.Dir != "out" || out.Visit.ID != in.Visit.ID || out.Visit.State != StateOut || out.Visit.Match != 0.3 {
		t.Fatalf("out %+v", out)
	}
	st, err := s.Status(ctx, Gate{ID: "yard"}, t0.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if st.Inside != 1 || st.InToday != 2 || st.OutToday != 1 || st.UnknownInside != 1 {
		t.Fatalf("status %+v", st)
	}
	inside, err := s.List(ctx, Query{GateID: "yard", Inside: true, Limit: 10})
	if err != nil || len(inside) != 1 || inside[0].Plate != "30A99999" {
		t.Fatalf("inside %v %+v", err, inside)
	}
}

func TestRepeatsAndMistakes(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	yard(t, s, Gate{})
	a := pass(t, s, 1, "51F12345", t0)
	if r := pass(t, s, 1, "51F12345", t0.Add(40*time.Second)); !r.Ignored {
		t.Fatal("the same plate twice in 2 minutes is one entry")
	}
	// Came in again hours later: the exit was missed.
	b := pass(t, s, 1, "51F12345", t0.Add(5*time.Hour))
	if old, _ := s.Visit(ctx, a.Visit.ID); old.State != StateMissedExit || b.Visit.ID == a.Visit.ID {
		t.Fatalf("missed exit %+v", old)
	}
	// An exit nobody saw come in.
	if o := pass(t, s, 2, "29A11111", t0.Add(6*time.Hour)); o.Visit.State != StateExitOnly {
		t.Fatalf("exit only %+v", o)
	}
	// An unreadable plate still counts inside, and can be corrected.
	u := pass(t, s, 1, "", t0.Add(7*time.Hour))
	if u.Unknown || u.Visit.Plate != "" || u.Visit.State != StateInside {
		t.Fatalf("unread %+v", u)
	}
	fixed, err := s.SetPlate(ctx, u.Visit.ID, "43a-567.89")
	if err != nil || fixed.Plate != "43A56789" {
		t.Fatalf("set plate %v %+v", err, fixed)
	}
	// Then the exit camera matches it.
	if o := pass(t, s, 2, "43A56789", t0.Add(8*time.Hour)); o.Visit.ID != u.Visit.ID {
		t.Fatalf("matched after the fix %+v", o)
	}
	// Closed by hand.
	c, err := s.Close(ctx, b.Visit.ID, "ra cổng sau", "admin")
	if err != nil || c.State != StateClosed || c.ClosedBy != "admin" || c.OutAt.IsZero() {
		t.Fatalf("close %v %+v", err, c)
	}
	if _, err := s.Close(ctx, b.Visit.ID, "", "admin"); !errors.Is(err, ErrInvalid) {
		t.Fatal("a closed visit cannot be closed again")
	}
	// Two cars inside, the exit reads nearer to the newer.
	pass(t, s, 1, "88A00001", t0.Add(9*time.Hour))
	pass(t, s, 1, "88A00007", t0.Add(9*time.Hour+10*time.Minute))
	if o := pass(t, s, 2, "88A00007", t0.Add(10*time.Hour)); o.Visit.Plate != "88A00007" {
		t.Fatalf("nearest plate wins %+v", o)
	}
}

// One camera for both ways uses its counting line; a car passing by is not logged.
func TestBothWaysLane(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	yard(t, s, Gate{ID: "p1", Name: "Bãi gửi", Kind: KindParking, Enabled: true, Lanes: []Lane{{DeviceID: "dev1", Channel: 1, Role: RoleBoth}}})
	rec := func(dir, text string, at time.Time) []Outcome {
		os, err := s.Record(ctx, Pass{DeviceID: "dev1", Channel: 1, Dir: dir, Plate: text, Confidence: "high", At: at})
		if err != nil {
			t.Fatal(err)
		}
		return os
	}
	if os := rec("pass", "59X12345", t0); len(os) != 0 {
		t.Fatal("passing by is not a visit")
	}
	// Unknown is reported; the app alerts only where the gate asks for it.
	if os := rec("in", "59X12345", t0); len(os) != 1 || !os[0].Unknown || os[0].Gate.AlertUnknown {
		t.Fatalf("%+v", os)
	}
	if os := rec("out", "59X12345", t0.Add(time.Hour)); os[0].Visit.State != StateOut {
		t.Fatalf("%+v", os)
	}
	// Another camera, or a gate turned off, does nothing.
	if os, _ := s.Record(ctx, Pass{DeviceID: "dev2", Channel: 1, Dir: "in", Plate: "1", At: t0}); len(os) != 0 {
		t.Fatal("not a lane")
	}
}

func TestRollCall(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	yard(t, s, Gate{})
	if a, _, err := s.PutVehicles(ctx, []Vehicle{{Plate: "51F12345", Name: "Xe 05"}, {Plate: "51F67890", Name: "Xe 06"}, {Plate: "51F11111", Name: "Xe 07"}}); err != nil || a != 3 {
		t.Fatal(err, a)
	}
	pass(t, s, 1, "51F12345", t0)
	pass(t, s, 2, "51F12345", t0.Add(2*time.Hour))
	pass(t, s, 1, "51F67890", t0.Add(time.Hour))
	rolls, err := s.RollCall(ctx, "yard", t0.Add(-8*time.Hour), t0.Add(16*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Roll{}
	for _, r := range rolls {
		got[r.Vehicle.Name] = r
	}
	if r := got["Xe 05"]; r.Inside || r.Visits != 1 || !r.FirstIn.Equal(t0) || !r.LastOut.Equal(t0.Add(2*time.Hour)) {
		t.Fatalf("Xe 05 %+v", r)
	}
	if r := got["Xe 06"]; !r.Inside || r.Visits != 1 {
		t.Fatalf("Xe 06 %+v", r)
	}
	if r := got["Xe 07"]; r.Inside || r.Visits != 0 {
		t.Fatalf("Xe 07 not seen %+v", r)
	}
	// Updating by plate, and the checks.
	if a, u, err := s.PutVehicles(ctx, []Vehicle{{Plate: "51F-111.11", Name: "Xe 07 mới"}}); err != nil || a != 0 || u != 1 {
		t.Fatal(err, a, u)
	}
	if _, _, err := s.PutVehicles(ctx, []Vehicle{{Plate: "5"}}); !errors.Is(err, ErrInvalid) {
		t.Fatal("too short a plate")
	}
}

func TestGateCheck(t *testing.T) {
	ok := func(string, int) bool { return true }
	bad := []Gate{
		{ID: "A B", Name: "x", Kind: KindDepot, Lanes: []Lane{{DeviceID: "d", Channel: 1, Role: RoleIn}}},
		{ID: "a", Name: "", Kind: KindDepot, Lanes: []Lane{{DeviceID: "d", Channel: 1, Role: RoleIn}}},
		{ID: "a", Name: "x", Kind: "Shop!", Lanes: []Lane{{DeviceID: "d", Channel: 1, Role: RoleIn}}},
		{ID: "a", Name: "x", Kind: KindDepot},
		{ID: "a", Name: "x", Kind: KindDepot, Lanes: []Lane{{DeviceID: "d", Channel: 1, Role: "up"}}},
		{ID: "a", Name: "x", Kind: KindDepot, Lanes: []Lane{{DeviceID: "d", Channel: 1, Role: RoleIn}, {DeviceID: "d", Channel: 1, Role: RoleOut}}},
	}
	for i, g := range bad {
		if err := g.Check(ok); err == nil {
			t.Errorf("%d accepted", i)
		}
	}
	g := Gate{ID: "a", Name: "x", Kind: KindDepot, Lanes: []Lane{{DeviceID: "d", Channel: 1, Role: RoleIn}}}
	if err := g.Check(func(string, int) bool { return false }); !errors.Is(err, ErrNotFound) {
		t.Fatal("unknown camera")
	}
}
