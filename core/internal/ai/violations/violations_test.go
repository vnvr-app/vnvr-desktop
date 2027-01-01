package violations

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/stats"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

var t0 = time.Date(2026, 12, 20, 16, 10, 0, 0, time.UTC)

var jpeg = []byte{0xFF, 0xD8, 0xFF, 0xD9}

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
	// prunedAt: no automatic prune during the tests.
	return &Store{DB: st.DB(), Dir: filepath.Join(t.TempDir(), "v"), Now: func() time.Time { return t0 }, prunedAt: t0}, st
}

func msg(rule, typ string, key uint64, at time.Time) proto.Message {
	return proto.Message{Type: proto.TypeViolation, Rule: rule, RuleType: typ, RuleName: "Cổng", Key: key, Class: "person",
		Start: at.Add(-time.Minute), At: at, Zone: "z1", Detail: map[string]any{"seconds": 60.0}, Box: []float64{0.1, 0.2, 0.3, 0.4}}
}

func TestRecordListReview(t *testing.T) {
	s, st := newStore(t)
	ctx := context.Background()
	ev, err := st.PutEvent(ctx, model.Event{DeviceID: "dev1", Channel: 1, Kind: model.EventViolation, Raw: "loiter", Start: t0, Source: model.SourceAI})
	if err != nil {
		t.Fatal(err)
	}
	v := FromMessage("dev1", 1, msg("r1", "loiter", 7, t0))
	v.EventID = ev.ID
	id, err := s.Record(ctx, v, jpeg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Record(ctx, FromMessage("dev2", 1, msg("r2", "crowd", 0, t0.Add(time.Minute))), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Record(ctx, Violation{DeviceID: "dev1"}, nil); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad violation stored")
	}
	got, err := s.Get(ctx, id)
	if err != nil || got.EventID != ev.ID || got.Status != StatusNew || got.Pictures != PicScene || got.Detail["seconds"] != 60.0 ||
		got.Detail["box"] == nil || !got.At.Equal(t0) || got.RuleName != "Cổng" {
		t.Fatalf("%+v %v", got, err)
	}
	if b, err := s.Picture(ctx, id); err != nil || len(b) != 4 {
		t.Fatalf("picture %v", err)
	}
	list, n, err := s.List(ctx, Query{})
	if err != nil || len(list) != 2 || n != 2 || list[0].RuleType != "crowd" {
		t.Fatalf("list %+v %d %v", list, n, err)
	}
	if _, err := s.Picture(ctx, list[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("picture without a file")
	}
	list, _, _ = s.List(ctx, Query{Channels: []Channel{{"dev1", 1}}, Types: []string{"loiter"}})
	if len(list) != 1 || list[0].ID != id {
		t.Fatalf("filtered %+v", list)
	}
	r, err := s.Review(ctx, id, StatusConfirmed, "đúng", "Máy chủ")
	if err != nil || r.Status != StatusConfirmed || r.ReviewedBy != "Máy chủ" || !r.ReviewedAt.Equal(t0) || r.Note != "đúng" {
		t.Fatalf("review %+v %v", r, err)
	}
	list, n, _ = s.List(ctx, Query{Status: StatusNew})
	if len(list) != 1 || n != 1 {
		t.Fatalf("new %+v %d", list, n)
	}
	if _, err := s.Review(ctx, id, "maybe", "", ""); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad status")
	}
	if _, err := s.Review(ctx, 999, StatusDismissed, "", ""); !errors.Is(err, ErrNotFound) {
		t.Fatal("missing id")
	}
	if r, _ := s.Review(ctx, id, StatusNew, "", "x"); r.ReviewedBy != "" || !r.ReviewedAt.IsZero() {
		t.Fatalf("back to new %+v", r)
	}
	// Paging.
	list, _, _ = s.List(ctx, Query{Limit: 1})
	more, _, _ := s.List(ctx, Query{Limit: 1, Before: list[0].ID})
	if len(list) != 1 || len(more) != 1 || more[0].ID == list[0].ID {
		t.Fatalf("paging %+v %+v", list, more)
	}
	if _, _, err := s.List(ctx, Query{Status: "x"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad query")
	}
}

func TestLinkObject(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	id, _ := s.Record(ctx, FromMessage("dev1", 1, msg("r1", "loiter", 7, t0)), nil)
	old, _ := s.Record(ctx, FromMessage("dev1", 1, msg("r1", "loiter", 7, t0.Add(-time.Hour))), nil) // same key, earlier session
	st := &stats.Store{DB: s.DB}
	oid, err := st.Record(ctx, stats.Object{DeviceID: "dev1", Channel: 1, Kind: "person", Class: "person", First: t0.Add(-2 * time.Minute), Last: t0.Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.LinkObject(ctx, "dev1", 1, 7, t0.Add(-2*time.Minute), t0.Add(time.Minute), oid); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Get(ctx, id); v.ObjectID != oid {
		t.Fatalf("not linked %+v", v)
	}
	if v, _ := s.Get(ctx, old); v.ObjectID != 0 {
		t.Fatal("linked to the wrong session's track")
	}
}

func TestPrune(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	old := t0.Add(-31 * 24 * time.Hour)
	a, _ := s.Record(ctx, FromMessage("dev1", 1, msg("r1", "loiter", 1, old)), jpeg)
	b, _ := s.Record(ctx, FromMessage("dev1", 1, msg("r1", "loiter", 2, old)), jpeg)
	c, _ := s.Record(ctx, FromMessage("dev1", 1, msg("r1", "loiter", 3, t0)), jpeg)
	if _, err := s.Review(ctx, b, StatusConfirmed, "", ""); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Prune(ctx, t0); err != nil || n != 1 {
		t.Fatalf("pruned %d %v", n, err)
	}
	if _, err := s.Get(ctx, a); !errors.Is(err, ErrNotFound) {
		t.Fatal("old one kept")
	}
	if _, err := os.Stat(filepath.Join(s.Dir, pictureName(a))); !os.IsNotExist(err) {
		t.Fatal("old picture kept")
	}
	for _, id := range []int64{b, c} {
		if _, err := s.Get(ctx, id); err != nil {
			t.Fatalf("%d deleted", id)
		}
	}
}
