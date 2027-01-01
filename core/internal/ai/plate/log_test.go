package plate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLog(t *testing.T) {
	ctx, s := context.Background(), newStore(t)
	hanoi := time.FixedZone("ICT", 7*3600)
	// t0 is 23:10 in Hanoi.
	add(t, s, Record{Text: "30E23510", Confidence: High, PlateJPEG: []byte("p"), VehicleJPEG: []byte("v")})
	add(t, s, Record{Text: "30E23570", Confidence: Medium, First: t0.Add(-time.Hour), DeviceID: "dev2", Channel: 1})
	add(t, s, Record{Text: "29B162315", Confidence: High, Class: "motorcycle", First: t0.Add(-20 * time.Hour), Source: "scan"}) // 03:10 the same day
	add(t, s, Record{Confidence: Unreadable, First: t0.Add(-26 * time.Hour), Channel: 2, DeviceID: "dev1"})                     // 21:10 the day before
	if _, err := s.DB.Exec(`INSERT INTO ai_vehicles (plate, name, grp, created) VALUES ('30E23510', 'Boss', 'Office', 0), ('29B162315', 'Mai', 'Blacklist', 0)`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		q    LogQuery
		want string
	}{
		{"all, newest first", LogQuery{}, "30E23510 30E23570 29B162315 -"},
		{"part of the plate", LogQuery{Text: "235"}, "30E23510 30E23570"},
		{"as printed", LogQuery{Text: "30e-235.1"}, "30E23510"},
		{"one character", LogQuery{Text: "b"}, "29B162315"},
		{"pattern", LogQuery{Text: "30E*70"}, "30E23570"},
		{"look-alike off", LogQuery{Text: "30E23S10"}, ""},
		{"look-alike on", LogQuery{Text: "30E23S10", Near: true}, "30E23510 30E23570"},
		{"read", LogQuery{Status: LogRead}, "30E23510 30E23570 29B162315"},
		{"unread", LogQuery{Status: LogUnread}, "-"},
		{"recorder", LogQuery{DeviceID: "dev1"}, "30E23510 29B162315 -"},
		{"camera", LogQuery{DeviceID: "dev1", Channel: 2}, "-"},
		{"class", LogQuery{Class: "motorcycle"}, "29B162315"},
		{"dates", LogQuery{From: t0.Add(-21 * time.Hour), To: t0}, "30E23570 29B162315"},
		{"time of day", LogQuery{FromTime: "03:00", ToTime: "03:10"}, "29B162315"},
		{"over midnight", LogQuery{FromTime: "22:30", ToTime: "04:00"}, "30E23510 29B162315"},
		{"only from", LogQuery{FromTime: "21:00"}, "30E23510 30E23570 -"},
		{"only to", LogQuery{ToTime: "12:00"}, "29B162315"},
		{"time and dates", LogQuery{FromTime: "21:00", From: t0.Add(-2 * time.Hour)}, "30E23510 30E23570"},
		{"listed", LogQuery{List: ListYes}, "30E23510 29B162315"},
		{"not listed", LogQuery{List: ListNo}, "30E23570"},
		{"group", LogQuery{Group: "Blacklist"}, "29B162315"},
		{"several", LogQuery{Text: "30E", DeviceID: "dev1", Class: "car", Status: LogRead}, "30E23510"},
	} {
		c.q.Loc = hanoi
		p, err := s.Log(ctx, c.q)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		var got []string
		for _, h := range p.Plates {
			if h.Plate == "" {
				h.Plate = "-"
			}
			got = append(got, h.Plate)
		}
		if g := strings.Join(got, " "); g != c.want || p.Total != len(got) {
			t.Errorf("%s: %q (%d), want %q", c.name, g, p.Total, c.want)
		}
		if p.Counts != (Counts{Total: 4, Today: 3, Read: 3, Unread: 1, Listed: 2}) {
			t.Errorf("%s: counts %+v", c.name, p.Counts)
		}
	}
	p, err := s.Log(ctx, LogQuery{Limit: 1})
	if err != nil || p.Total != 4 || len(p.Plates) != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	if h := p.Plates[0]; !h.Listed || h.VehicleName != "Boss" || h.Group != "Office" || string(h.PlateJPEG) != "p" || string(h.Vehicle) != "v" || h.Display != "30E-235.10" {
		t.Errorf("%+v", h)
	}
	if p, _ = s.Log(ctx, LogQuery{Limit: 1, Offset: 1}); len(p.Plates) != 1 || p.Plates[0].Plate != "30E23570" || p.Plates[0].Listed {
		t.Errorf("second page %+v", p.Plates)
	}
	for _, q := range []LogQuery{{Limit: -1}, {Limit: 201}, {Offset: -1}, {Channel: 1}, {Class: "person"}, {Status: "x"}, {List: "x"}, {FromTime: "25:00"},
		{ToTime: "x"}, {Text: "--"}, {Text: "**"}, {From: t0, To: t0}} {
		if _, err := s.Log(ctx, q); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", q, err)
		}
	}
}

func TestLogEmpty(t *testing.T) {
	p, err := newStore(t).Log(context.Background(), LogQuery{FromTime: "08:00", ToTime: "09:00", Text: "51", Near: true})
	if err != nil || p.Total != 0 || p.Plates == nil {
		t.Fatalf("%+v %v", p, err)
	}
}

// VNVR_PLATE_LOG=300000 measures the log with that many plates.
func TestLogSpeed(t *testing.T) {
	var n int
	if _, err := fmt.Sscan(os.Getenv("VNVR_PLATE_LOG"), &n); err != nil {
		t.Skip("VNVR_PLATE_LOG not set")
	}
	ctx, s := context.Background(), newStore(t)
	if _, err := s.DB.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO ai_plates (device_id, channel, class, first, last, text, confidence, color)
		SELECT 'dev' || (1 + i % 2), 1, 'car', ? - i * 8000, ? - i * 8000, CASE WHEN i % 7 = 0 THEN '' ELSE '51F' || (10000 + i * 7919 % 90000) END, 'high', 'white' FROM n`,
		n, t0.UnixMilli(), t0.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	for _, q := range []LogQuery{{}, {Text: "123"}, {Text: "51F12345", Near: true}, {DeviceID: "dev1", Status: LogRead}, {FromTime: "08:00", ToTime: "09:00"}, {List: ListNo}} {
		s.countsAt = time.Time{}
		at := time.Now()
		p, err := s.Log(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%+v: %d in %v", q, p.Total, time.Since(at))
	}
}
