package stats

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// 20 Dec 2026, 16:10 UTC = 23:10 in Vietnam.
var t0 = time.Date(2026, 12, 20, 16, 10, 0, 0, time.UTC)

func newStore(t *testing.T) (*Store, *store.SQLite) {
	t.Helper()
	ctx := context.Background()
	st, err := store.OpenSQLite(ctx, filepath.Join(t.TempDir(), "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	for _, id := range []string{"dev1", "dev2"} {
		if err := st.PutDevice(ctx, model.Device{ID: id, Host: "10.0.0.2", Info: model.DeviceInfo{Vendor: model.VendorDahua}, Channels: []model.Channel{{Index: 1}}}); err != nil {
			t.Fatal(err)
		}
	}
	return &Store{DB: st.DB(), Now: func() time.Time { return t0 }}, st
}

func rec(t *testing.T, s *Store, o Object) int64 {
	t.Helper()
	id, err := s.Record(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRecordAndStats(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	car := func(at time.Time, dir string) Object {
		o := Object{DeviceID: "dev1", Channel: 1, Kind: "vehicle", Class: "car", First: at.Add(-3 * time.Second), Last: at.Add(2 * time.Second), Dir: dir}
		if dir != proto.DirPass {
			o.Crossings = []proto.Crossing{{Line: "l1", Dir: dir, At: at}}
		}
		return o
	}
	rec(t, s, car(t0, proto.DirIn))
	rec(t, s, car(t0.Add(time.Minute), proto.DirIn))
	rec(t, s, car(t0.Add(2*time.Minute), proto.DirOut))
	rec(t, s, car(t0.Add(-time.Hour), proto.DirPass))
	// "motorcycle" and "motorbike" are one class.
	rec(t, s, Object{DeviceID: "dev1", Channel: 1, Kind: "vehicle", Class: "motorcycle", First: t0, Last: t0, Dir: proto.DirIn})
	rec(t, s, Object{DeviceID: "dev1", Channel: 1, Kind: "person", Class: "person", First: t0, Last: t0, Dir: proto.DirPass})
	// Another camera, not asked for.
	rec(t, s, Object{DeviceID: "dev2", Channel: 1, Kind: "vehicle", Class: "car", First: t0, Last: t0, Dir: proto.DirIn})

	q := Query{Channels: []Channel{{"dev1", 1}}, From: t0.Add(-2 * time.Hour), To: t0.Add(time.Hour)}
	res, err := s.Stats(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Totals["car"]; got != (Counts{In: 2, Out: 1, Pass: 1}) {
		t.Fatalf("car totals %+v", got)
	}
	if got := res.Totals["motorbike"]; got.In != 1 {
		t.Fatalf("motorbike %+v", res.Totals)
	}
	if got := res.Totals["person"]; got.Pass != 1 {
		t.Fatalf("person %+v", res.Totals)
	}
	// Hour buckets: 15:00 (one car passing) and 16:00.
	if len(res.Series) != 4 || !res.Series[0].T.Equal(t0.Add(-time.Hour).Truncate(time.Hour)) || res.Series[0].Class != "car" || res.Series[0].Pass != 1 {
		t.Fatalf("series %+v", res.Series)
	}

	// Classes filter.
	q.Classes = []string{"motorbike"}
	res, _ = s.Stats(ctx, q)
	if len(res.Totals) != 1 || res.Totals["motorbike"].In != 1 {
		t.Fatalf("classes %+v", res.Totals)
	}
}

func TestDayBucketsFollowTheViewersMidnight(t *testing.T) {
	s, _ := newStore(t)
	// 16:10 UTC is 23:10 in Vietnam; 17:10 UTC is 00:10 the next day there.
	for _, at := range []time.Time{t0, t0.Add(time.Hour)} {
		rec(t, s, Object{DeviceID: "dev1", Channel: 1, Kind: "person", Class: "person", First: at, Last: at, Dir: proto.DirPass})
	}
	q := Query{Channels: []Channel{{"dev1", 1}}, From: t0.Add(-24 * time.Hour), To: t0.Add(24 * time.Hour), Bucket: BucketDay}
	res, err := s.Stats(context.Background(), q)
	if err != nil || len(res.Series) != 1 {
		t.Fatalf("UTC days: %+v %v", res.Series, err)
	}
	q.UTCOffsetMin = 420
	res, _ = s.Stats(context.Background(), q)
	if len(res.Series) != 2 {
		t.Fatalf("Vietnam days: %+v", res.Series)
	}
	vn := time.FixedZone("ICT", 7*3600)
	if d := res.Series[0].T.In(vn); d.Hour() != 0 || d.Day() != 20 {
		t.Fatalf("day starts at %v", d)
	}
}

func TestCrossingsStoredAndDeletedWithTheObject(t *testing.T) {
	s, st := newStore(t)
	ctx := context.Background()
	id := rec(t, s, Object{DeviceID: "dev1", Channel: 1, Kind: "vehicle", Class: "car", First: t0, Last: t0, Dir: proto.DirIn,
		Crossings: []proto.Crossing{{Line: "l1", Dir: proto.DirIn, At: t0}, {Line: "l2", Dir: proto.DirOut, At: t0}}})
	var n int
	if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_crossings WHERE object_id = ?`, id).Scan(&n); err != nil || n != 2 {
		t.Fatalf("crossings %d %v", n, err)
	}
	// Objects go after 30 days, counts stay.
	if err := s.Prune(ctx, t0.Add(31*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	_ = st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_crossings`).Scan(&n)
	if n != 0 {
		t.Fatalf("crossings left: %d", n)
	}
	_ = st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_counts`).Scan(&n)
	if n != 1 {
		t.Fatalf("counts left: %d", n)
	}
}

func TestQueryChecks(t *testing.T) {
	s, _ := newStore(t)
	ch := []Channel{{"dev1", 1}}
	bad := []Query{
		{From: t0, To: t0.Add(time.Hour)},
		{Channels: ch, From: t0, To: t0},
		{Channels: ch, From: t0, To: t0.Add(500 * 24 * time.Hour)},
		{Channels: ch, From: t0, To: t0.Add(time.Hour), Bucket: "week"},
		{Channels: ch, From: t0, To: t0.Add(time.Hour), UTCOffsetMin: 2000},
		{Channels: []Channel{{"", 1}}, From: t0, To: t0.Add(time.Hour)},
	}
	for _, q := range bad {
		if _, err := s.Stats(context.Background(), q); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v: %v", q, err)
		}
	}
	if _, err := s.Record(context.Background(), Object{DeviceID: "dev1", Channel: 0, Class: "car"}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}
