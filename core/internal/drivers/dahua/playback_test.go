package dahua

import (
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
)

func TestParseAndMergeRecordings(t *testing.T) {
	loc := time.FixedZone("device", 7*3600)
	kv := parseKV([]byte("found=3\r\n" +
		"items[0].StartTime=2026-12-17 00:00:00\r\nitems[0].EndTime=2026-12-17 01:00:00\r\nitems[0].Flags[0]=Timing\r\n" +
		"items[1].StartTime=2026-12-17 01:00:01\r\nitems[1].EndTime=2026-12-17 02:00:00\r\nitems[1].Flags[0]=Timing\r\n" +
		"items[2].StartTime=2026-12-17 03:00:00\r\nitems[2].EndTime=2026-12-17 03:05:00\r\nitems[2].Flags[0]=Event\r\n"))
	from := time.Date(2026, 12, 16, 17, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	got := drivers.MergeRecordings(parseFiles(kv, loc), from, to)
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	if !got[0].Start.Equal(from) || !got[0].End.Equal(from.Add(2*time.Hour)) || got[0].Event {
		t.Fatalf("first %+v", got[0])
	}
	if !got[1].Event || !got[1].Start.Equal(from.Add(3*time.Hour)) {
		t.Fatalf("second %+v", got[1])
	}
}
