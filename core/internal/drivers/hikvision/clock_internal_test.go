package hikvision

import (
	"testing"
	"time"
)

func TestParseLocalTime(t *testing.T) {
	dt, err := parseLocalTime("2026-12-17T10:05:06+07:00")
	if err != nil || !dt.HasOffset || dt.Offset != 7*3600 || dt.Wall != time.Date(2026, 12, 17, 10, 5, 6, 0, time.UTC) {
		t.Fatalf("%+v %v", dt, err)
	}
	dt, err = parseLocalTime("2026-12-17T10:05:06Z")
	if err != nil || dt.HasOffset || dt.Wall.Hour() != 10 {
		t.Fatalf("Z: %+v %v", dt, err)
	}
	if _, err := parseLocalTime("nope"); err == nil {
		t.Fatal("accepted garbage")
	}
}
