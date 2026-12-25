package usage

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMonthsAndFile(t *testing.T) {
	now := time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	path := filepath.Join(t.TempDir(), "usage.json")
	s, err := Open(path, clock)
	if err != nil {
		t.Fatal(err)
	}
	s.Add("hub1", 100)
	s.Add("hub1", 50)
	s.Add("hub2", 7)
	s.Add("", 9)
	s.Add("hub1", -5)
	if s.Used("hub1") != 150 || s.Used("hub2") != 7 || s.Hubs() != 2 {
		t.Fatal(s.Used("hub1"), s.Hubs())
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path, clock)
	if err != nil || s2.Used("hub1") != 150 {
		t.Fatal("not persisted", err)
	}
	// A new month starts at zero; old months are pruned after two.
	now = time.Date(2027, 1, 1, 0, 0, 1, 0, time.UTC)
	if s2.Used("hub1") != 0 {
		t.Fatal("month did not reset")
	}
	s2.Add("hub1", 1)
	now = time.Date(2027, 3, 2, 0, 0, 0, 0, time.UTC)
	s2.Add("hub1", 1)
	if len(s2.data.Months) != 1 {
		t.Fatalf("months kept: %v", s2.data.Months)
	}
	if NextMonth(time.Date(2026, 12, 17, 0, 0, 0, 0, time.FixedZone("ICT", 7*3600))) != time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC) {
		t.Fatal("next month")
	}
	if err := os.WriteFile(path, []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path, clock); err == nil {
		t.Fatal("bad file accepted")
	}
	mem, _ := Open("", clock)
	mem.Add("x", 1)
	if mem.Save() != nil {
		t.Fatal("memory store save")
	}
}

// TestAccountSharesAllowance: a second Hub of an account starts from what the
// first one used, also after a restart of the relay.
func TestAccountSharesAllowance(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.json")
	s, err := Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.SetAccount("first", "a1")
	s.Add("first", 700)
	s.SetAccount("second", "a1")
	s.Add("second", 50)
	s.Add("other", 9)
	if s.Used("first") != 750 || s.Used("second") != 750 || s.Used("other") != 9 {
		t.Fatal(s.Used("first"), s.Used("second"), s.Used("other"))
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(path, nil)
	if err != nil || again.Used("second") != 750 {
		t.Fatal(err, again.Used("second"))
	}
}
