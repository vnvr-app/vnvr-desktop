package usage

import (
	"path/filepath"
	"testing"
	"time"
)

func TestCloudflareDays(t *testing.T) {
	now := time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	path := filepath.Join(t.TempDir(), "usage.json")
	s, _ := Open(path, clock)
	s.Add("h", 5) // counted by coturn
	check := func(hub, all int64) {
		t.Helper()
		if s.Used("h") != hub || s.CloudflareUsed() != all {
			t.Fatalf("hub %d, cloudflare %d; want %d, %d", s.Used("h"), s.CloudflareUsed(), hub, all)
		}
	}
	s.SetCloudflareDay(now, map[string]int64{"h": 100, "": 10})
	check(105, 110)
	s.SetCloudflareDay(now, map[string]int64{"h": 90}) // an estimate going down
	check(105, 110)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	s, _ = Open(path, clock) // a restart counts nothing twice
	s.SetCloudflareDay(now, map[string]int64{"h": 150})
	check(155, 160)
	// Next month: late data of December stays in December.
	dec := now
	now = now.Add(2 * time.Hour)
	s.SetCloudflareDay(dec, map[string]int64{"h": 170})
	s.SetCloudflareDay(now, map[string]int64{"h": 1})
	check(1, 1)
	if s.data.Months["2026-12"]["h"] != 175 || s.data.Cloudflare["2026-12"] != 180 {
		t.Fatalf("%+v", s.data)
	}
	now = now.AddDate(0, 0, 10)
	s.SetCloudflareDay(now, map[string]int64{"h": 1})
	if len(s.data.Days) != 1 {
		t.Fatalf("old days kept: %v", s.data.Days)
	}
}
