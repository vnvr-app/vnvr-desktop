package people

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

func open(t *testing.T) (*Store, *store.SQLite) {
	t.Helper()
	ctx := context.Background()
	st, err := store.OpenSQLite(ctx, filepath.Join(t.TempDir(), "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	v, err := vault.OpenFileVault(vault.Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.PutDevice(ctx, model.Device{ID: "d1", Name: "Cam"}); err != nil {
		t.Fatal(err)
	}
	return &Store{DB: st.DB(), Vault: v}, st
}

func TestMemory(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	p, err := s.Add(ctx, "  Con   gái ", true)
	if err != nil || p.Name != "Con gái" {
		t.Fatalf("add: %+v, %v", p, err)
	}
	if _, err := s.Add(ctx, "Con gái", true); !errors.Is(err, ErrInvalid) {
		t.Errorf("same name again: %v", err)
	}
	if _, err := s.Add(ctx, "Ông", false); !errors.Is(err, ErrInvalid) {
		t.Errorf("without consent: %v", err)
	}
	pic, vec := []byte("a jpeg of a face"), []float32{0.6, -0.8}
	rev := s.Rev()
	f, err := s.AddFace(ctx, p.ID, "m1", vec, pic)
	if err != nil {
		t.Fatal(err)
	}
	if s.Rev() == rev {
		t.Error("a new picture must change the revision")
	}
	got, err := s.Vectors(ctx, "m1")
	if err != nil || len(got[p.ID]) != 1 || got[p.ID][0][1] != -0.8 {
		t.Fatalf("vectors = %v, %v", got, err)
	}
	if got, _ := s.Vectors(ctx, "m2"); len(got) != 0 {
		t.Error("vectors of another model must not be used")
	}
	l, err := s.List(ctx, "m2")
	if err != nil || len(l) != 1 || !bytes.Equal(l[0].Faces[0].Picture, pic) || !l[0].Faces[0].Stale {
		t.Fatalf("list = %+v, %v", l, err)
	}

	// Sealed: neither the picture nor the vector is readable in the database,
	// and a row moved to somebody else does not open.
	var rawPic, rawVec []byte
	if err := s.DB.QueryRow(`SELECT picture, vector FROM ai_faces WHERE id = ?`, f.ID).Scan(&rawPic, &rawVec); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(rawPic, pic) || len(rawVec) == 8 {
		t.Error("stored in the clear")
	}
	q, _ := s.Add(ctx, "Con trai", true)
	if _, err := s.DB.Exec(`UPDATE ai_faces SET person_id = ?`, q.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Vectors(ctx, "m1"); err == nil {
		t.Error("a vector moved to another person must not open")
	}
}

// A lost key must not be replaced by a new one: the old data would be
// unreadable for good, without anybody noticing.
func TestLostKey(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	p, _ := s.Add(ctx, "Bà", true)
	if _, err := s.AddFace(ctx, p.ID, "m", []float32{1}, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := s.Vault.Delete(VaultKey); err != nil {
		t.Fatal(err)
	}
	s2 := &Store{DB: s.DB, Vault: s.Vault}
	if _, err := s2.AddFace(ctx, p.ID, "m", []float32{1}, []byte("y")); err == nil {
		t.Error("made a new key over existing data")
	}
	if _, err := s2.Vectors(ctx, "m"); err == nil {
		t.Error("read without the key")
	}
	// Removing the person still works.
	if err := s2.Remove(ctx, p.ID); err != nil {
		t.Error(err)
	}
}

func TestSightings(t *testing.T) {
	ctx := context.Background()
	s, st := open(t)
	now := time.Date(2026, 12, 22, 17, 12, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	p, _ := s.Add(ctx, "Con gái", true)
	see := func(at time.Time, status string) (Seen, bool) {
		t.Helper()
		x, fresh, err := s.Record(ctx, Seen{PersonID: p.ID, DeviceID: "d1", Channel: 1, At: at, Status: status, Score: 0.6, Picture: []byte("face")})
		if err != nil {
			t.Fatal(err)
		}
		return x, fresh
	}
	a, fresh := see(now, Sure)
	if !fresh || a.Name != "Con gái" {
		t.Errorf("first = %+v fresh %v", a, fresh)
	}
	if b, fresh := see(now.Add(4*time.Minute), Sure); fresh || b.ID != a.ID || !b.At.Equal(now) {
		t.Errorf("four minutes later = %+v fresh %v, want the same sighting", b, fresh)
	}
	if _, fresh := see(now.Add(30*time.Minute), Sure); !fresh {
		t.Error("half an hour later is a new sighting")
	}
	r, _ := see(now.Add(31*time.Minute), Review)
	if n, _ := s.ToReview(ctx); n != 1 {
		t.Errorf("to review = %d", n)
	}
	l, err := s.Seen(ctx, Query{Statuses: []string{Review}})
	if err != nil || len(l) != 1 || string(l[0].Picture) != "face" {
		t.Fatalf("review = %+v, %v", l, err)
	}
	if err := s.Answer(ctx, r.ID, false); err != nil {
		t.Fatal(err)
	}
	ps, _ := s.List(ctx, "")
	if ps[0].LastSeen == nil || !ps[0].LastSeen.At.Equal(now.Add(30*time.Minute)) {
		t.Errorf("last seen = %+v: a wrong one must not count", ps[0].LastSeen)
	}
	if _, _, err := s.Record(ctx, Seen{PersonID: "gone", DeviceID: "d1", Channel: 1, At: now, Status: Sure}); !errors.Is(err, ErrNotFound) {
		t.Errorf("somebody removed: %v", err)
	}
	// 30 days on, the log is empty; the person stays.
	now = now.AddDate(0, 0, KeepDays+1)
	if ps, _ = s.List(ctx, ""); len(ps) != 1 || ps[0].LastSeen != nil {
		t.Errorf("after 31 days = %+v", ps)
	}
	see(now, Sure)
	if err := s.Remove(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	for _, tb := range []string{"ai_people", "ai_faces", "ai_person_seen"} {
		var n int
		if err := st.DB().QueryRow(`SELECT COUNT(*) FROM ` + tb).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s has %d rows after removing the person (%v)", tb, n, err)
		}
	}
}

// A busy place: only the most alike wait for an answer, for a while.
func TestReviewIsBounded(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	now := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	p, _ := s.Add(ctx, "Con gái", true)
	for i := range 40 {
		if _, _, err := s.Record(ctx, Seen{PersonID: p.ID, DeviceID: "d1", Channel: 1, At: now.Add(time.Duration(i) * 15 * time.Minute), Status: Review, Score: 0.42 + float64(i%10)/100}); err != nil {
			t.Fatal(err)
		}
	}
	l, err := s.Seen(ctx, Query{Statuses: []string{Review}, Likest: true})
	if err != nil || len(l) != MaxReview || l[0].Score < 0.505 || l[MaxReview-1].Score < 0.495 {
		t.Fatalf("%d waiting, %+v, %v: want the %d most alike", len(l), l, err, MaxReview)
	}
	for i := range MaxWrong + 5 {
		if err := s.AddWrong(ctx, p.ID, "m", []float32{float32(i), 1}); err != nil {
			t.Fatal(err)
		}
	}
	w, err := s.Wrong(ctx, "m")
	if err != nil || len(w[p.ID]) != MaxWrong {
		t.Errorf("%d wrong faces, %v", len(w[p.ID]), err)
	}
	if v, _ := s.Vectors(ctx, "m"); len(v) != 0 {
		t.Error("a wrong face must not count as the person")
	}
	if ps, _ := s.List(ctx, "m"); len(ps[0].Faces) != 0 {
		t.Error("a wrong face must not be shown")
	}
	now = now.AddDate(0, 0, ReviewDays+1)
	s.pruned = time.Time{}
	_, _ = s.List(ctx, "m")
	if n, _ := s.ToReview(ctx); n != 0 {
		t.Errorf("%d still waiting after a week", n)
	}
}
