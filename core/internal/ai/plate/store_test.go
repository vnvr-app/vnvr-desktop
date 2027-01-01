package plate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

var t0 = time.Date(2026, 12, 20, 16, 10, 0, 0, time.UTC)

func newStore(t *testing.T) *Store {
	t.Helper()
	ctx := context.Background()
	st, err := store.OpenSQLite(ctx, filepath.Join(t.TempDir(), "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	for _, id := range []string{"dev1", "dev2"} {
		if err := st.PutDevice(ctx, model.Device{ID: id, Host: "10.0.0.2", Info: model.DeviceInfo{Vendor: model.VendorDahua},
			Channels: []model.Channel{{Index: 1}, {Index: 2}}}); err != nil {
			t.Fatal(err)
		}
	}
	return &Store{DB: st.DB(), Dir: filepath.Join(t.TempDir(), "plates"), Now: func() time.Time { return t0 }}
}

func add(t *testing.T, s *Store, r Record) int64 {
	t.Helper()
	if r.DeviceID == "" {
		r.DeviceID, r.Channel = "dev1", 1
	}
	if r.First.IsZero() {
		r.First = t0
	}
	if r.Class == "" {
		r.Class = "car"
	}
	id, err := s.Add(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func search(t *testing.T, s *Store, text, mode string) SearchResult {
	t.Helper()
	res, err := s.Search(context.Background(), SearchQuery{Channels: []Channel{{"dev1", 1}, {"dev1", 2}},
		From: t0.Add(-time.Hour), To: t0.Add(time.Hour), Query: Query{Text: text, Mode: mode}})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestStoreSearch(t *testing.T) {
	s := newStore(t)
	add(t, s, Record{Text: "30E23510", Score: 0.93, Confidence: High, PlateJPEG: []byte("p"), VehicleJPEG: []byte("v")})
	add(t, s, Record{Text: "30E23570", Score: 0.7, Confidence: Medium, First: t0.Add(time.Minute)})
	add(t, s, Record{Text: "30E23513", Score: 0.9, Confidence: High, First: t0.Add(2 * time.Minute)})
	add(t, s, Record{Text: "29B162315", Class: "motorcycle", Score: 0.9, Confidence: High})
	add(t, s, Record{Confidence: Unreadable, Alts: []Alt{{Text: "30E23516", Score: 0.3}}, First: t0.Add(3 * time.Minute)})
	add(t, s, Record{Confidence: Unreadable, Channel: 2, DeviceID: "dev1"})
	// Out of range and another camera: never results.
	add(t, s, Record{Text: "30E23510", Confidence: High, First: t0.Add(-2 * time.Hour)})
	add(t, s, Record{Text: "30E23510", Confidence: High, DeviceID: "dev2", Channel: 1})

	res := search(t, s, "30E-235.10", ModeExact)
	if len(res.Results) != 1 || res.Results[0].Display != "30E-235.10" || string(res.Results[0].PlateJPEG) != "p" || string(res.Results[0].Vehicle) != "v" {
		t.Fatalf("exact: %+v", res.Results)
	}

	res = search(t, s, "30e23510", ModeFuzzy)
	var got []string
	for _, h := range res.Results {
		got = append(got, h.Plate+"/"+h.Match.Mode)
	}
	// Exact first, then the look-alike 1↔7 (0.3), then 0≠3 and the
	// unreadable plate's guess (1.0), the surer and newer first.
	want := []string{"30E23510/exact", "30E23570/fuzzy", "30E23513/fuzzy", "/fuzzy"}
	if len(got) != len(want) {
		t.Fatalf("fuzzy: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("fuzzy: %v, want %v", got, want)
		}
	}
	if e := res.Results[1].Match.Edits; len(e) != 1 || e[0].Kind != EditConfusable || e[0].Want != "1" || e[0].Got != "7" {
		t.Errorf("edits %+v", e)
	}
	if r := res.Results[3]; r.Confidence != Unreadable || r.Match.Alt != "30E23516" {
		t.Errorf("unreadable guess %+v", r)
	}

	res = search(t, s, "29B1", ModePrefix)
	if len(res.Results) != 1 || res.Results[0].Display != "29B1-623.15" {
		t.Fatalf("prefix %+v", res.Results)
	}
	res = search(t, s, "*2315", ModePattern)
	if len(res.Results) != 1 {
		t.Fatalf("pattern %+v", res.Results)
	}
	// Cameras: channel 1 has 5 vehicles in range, 4 read, 3 high; too few
	// to judge. Channel 2 had one unreadable.
	if c := res.Cameras[0]; c.Vehicles != 5 || c.Read != 4 || c.High != 3 || c.Readability != ReadUnknown {
		t.Errorf("camera 1 %+v", c)
	}
	if c := res.Cameras[1]; c.Vehicles != 1 || c.Read != 0 {
		t.Errorf("camera 2 %+v", c)
	}

	// Minimum confidence drops medium and unreadable.
	r2, err := s.Search(context.Background(), SearchQuery{Channels: []Channel{{"dev1", 1}}, From: t0.Add(-time.Hour), To: t0.Add(time.Hour),
		Query: Query{Text: "30E23510"}, Confidence: High})
	if err != nil || len(r2.Results) != 2 {
		t.Fatalf("high only: %+v %v", r2.Results, err)
	}
}

func TestRecent(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a := add(t, s, Record{Text: "30E23510", Confidence: High, PlateJPEG: []byte("p"), VehicleJPEG: []byte("v")})
	b := add(t, s, Record{Confidence: Unreadable, DeviceID: "dev2", Channel: 1, First: t0.Add(time.Minute)})
	c := add(t, s, Record{Text: "29B162315", Class: "motorcycle", Confidence: Low, First: t0.Add(2 * time.Minute)})
	add(t, s, Record{Text: "51F12341", Confidence: High, Source: "scan", First: t0.Add(-time.Hour)})

	ids := func(q RecentQuery) (out []int64, more bool) {
		t.Helper()
		hits, more, err := s.Recent(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range hits {
			out = append(out, h.ID)
		}
		return out, more
	}
	if got, more := ids(RecentQuery{}); !slices.Equal(got, []int64{c, b, a}) || more {
		t.Errorf("all: %v %v", got, more)
	}
	if got, more := ids(RecentQuery{Limit: 1, ReadOnly: true}); !slices.Equal(got, []int64{c}) || !more {
		t.Errorf("first page: %v %v", got, more)
	}
	if got, more := ids(RecentQuery{Limit: 1, ReadOnly: true, Before: c}); !slices.Equal(got, []int64{a}) || more {
		t.Errorf("next page: %v %v", got, more)
	}
	hits, _, _ := s.Recent(ctx, RecentQuery{})
	if h := hits[2]; h.Display != "30E-235.10" || string(h.PlateJPEG) != "p" || string(h.Vehicle) != "v" || !h.First.Equal(t0) {
		t.Errorf("%+v", h)
	}
	if _, _, err := s.Recent(ctx, RecentQuery{Limit: MaxLimit + 1}); !errors.Is(err, ErrInvalid) {
		t.Errorf("limit: %v", err)
	}
}

func TestReadability(t *testing.T) {
	cases := []struct {
		v, r, h int
		want    string
	}{{5, 5, 5, ReadUnknown}, {20, 15, 12, ReadGood}, {20, 8, 2, ReadPartial}, {40, 2, 0, ReadNone}}
	for _, c := range cases {
		if got := Readability(c.v, c.r, c.h); got != c.want {
			t.Errorf("Readability(%d,%d,%d) = %s", c.v, c.r, c.h, got)
		}
	}
}

func TestSearchInvalid(t *testing.T) {
	s := newStore(t)
	bad := []SearchQuery{
		{From: t0, To: t0.Add(time.Hour), Query: Query{Text: "30E"}},
		{Channels: []Channel{{"dev1", 1}}, From: t0, To: t0, Query: Query{Text: "30E"}},
		{Channels: []Channel{{"dev1", 1}}, From: t0, To: t0.Add(40 * 24 * time.Hour), Query: Query{Text: "30E"}},
		{Channels: []Channel{{"dev1", 1}}, From: t0, To: t0.Add(time.Hour), Query: Query{Text: "3"}},
		{Channels: []Channel{{"dev1", 1}}, From: t0, To: t0.Add(time.Hour), Query: Query{Text: "30E", Mode: "regex"}},
		{Channels: []Channel{{"dev1", 1}}, From: t0, To: t0.Add(time.Hour), Query: Query{Text: "30E"}, Confidence: "sure"},
	}
	for i, q := range bad {
		if _, err := s.Search(context.Background(), q); !errors.Is(err, ErrInvalid) {
			t.Errorf("%d: %v", i, err)
		}
	}
}

func TestPrune(t *testing.T) {
	s := newStore(t)
	old := add(t, s, Record{Text: "30E23510", Confidence: High, First: t0.Add(-40 * 24 * time.Hour), PlateJPEG: []byte("p")})
	cur := add(t, s, Record{Text: "30E23511", Confidence: High, PlateJPEG: []byte("p")})
	if err := s.Prune(context.Background(), t0); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = s.DB.QueryRow(`SELECT COUNT(*) FROM ai_plates`).Scan(&n)
	if n != 1 {
		t.Fatalf("rows %d", n)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, picRel(old, t0.Add(-40*24*time.Hour), "p"))); !os.IsNotExist(err) {
		t.Errorf("old picture kept: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, picRel(cur, t0, "p"))); err != nil {
		t.Errorf("new picture gone: %v", err)
	}
}

// A plate found in an old recording is kept from the day it was found, and
// the same vehicle is not stored twice.
func TestScannedPlateKept(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	old := s.now().Add(-90 * 24 * time.Hour)
	r := Record{DeviceID: "dev1", Channel: 1, Class: "car", First: old, Text: "51F12345", Confidence: High, Source: "scan"}
	if _, err := s.Add(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := s.Prune(ctx, s.now()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		at   time.Duration
		want bool
	}{{3 * time.Second, true}, {time.Minute, false}} {
		r.First = old.Add(c.at)
		if seen, err := s.Seen(ctx, r); err != nil || seen != c.want {
			t.Fatalf("seen at +%v = %v %v", c.at, seen, err)
		}
	}
}

// A vehicle whose plate was not read is listed whatever text is searched, so
// it can be checked by eye.
func TestSearchListsUnreadVehicles(t *testing.T) {
	s := newStore(t)
	add(t, s, Record{Text: "30E23510", Confidence: High})
	add(t, s, Record{Confidence: Unreadable, VehicleJPEG: []byte("v")})
	for _, mode := range []string{ModeExact, ModeFuzzy} {
		r := search(t, s, "99Z999", mode)
		if len(r.Results) != 0 || r.UnreadTotal != 1 || len(r.Unread) != 1 || string(r.Unread[0].Vehicle) != "v" {
			t.Fatalf("%s: %d results, unread %d %+v", mode, len(r.Results), r.UnreadTotal, r.Unread)
		}
	}
}
