package picdir

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

type settings map[string]string

func (s settings) GetSetting(_ context.Context, k string) (string, error) {
	if v, ok := s[k]; ok {
		return v, nil
	}
	return "", errors.New("none")
}
func (s settings) SetSetting(_ context.Context, k, v string) error { s[k] = v; return nil }

func has(t *testing.T, f *Folders, dir, rel, want string) {
	t.Helper()
	b, err := f.Read(dir, rel)
	if want == "" {
		if err == nil {
			t.Fatalf("%s is still there: %q", rel, b)
		}
		return
	}
	if err != nil || string(b) != want {
		t.Fatalf("%s = %q, %v; want %q", rel, b, err, want)
	}
}

func put(t *testing.T, f *Folders, dir, rel string) {
	t.Helper()
	if err := f.Write(dir, rel, []byte(rel)); err != nil {
		t.Fatal(err)
	}
}

func TestNoFolders(t *testing.T) {
	var f *Folders
	dir := filepath.Join(t.TempDir(), "events")
	put(t, f, dir, "1.jpg")
	has(t, f, dir, "1.jpg", "1.jpg")
	f.Remove(dir, "1.jpg")
	has(t, f, dir, "1.jpg", "")
	for _, bad := range []string{"", ".", "..", "../events"} {
		put(t, f, dir, "2.jpg")
		f.Remove(dir, bad)
		has(t, f, dir, "2.jpg", "2.jpg")
	}
}

func TestMoving(t *testing.T) {
	ctx, st := context.Background(), settings{}
	data, a, b := t.TempDir(), t.TempDir(), t.TempDir()
	events, plates := filepath.Join(data, "events"), filepath.Join(data, "ai-plates")
	f := New(ctx, Options{Store: st, Default: data})
	put(t, f, events, "1.jpg")
	if err := f.Set(ctx, a, nil); err != nil {
		t.Fatal(err)
	}
	put(t, f, events, "2.jpg")
	put(t, f, plates, "2026-01-02/2-p.jpg")
	if _, err := os.Stat(filepath.Join(events, "2.jpg")); err == nil {
		t.Fatal("still kept in the data directory")
	}
	if s := f.Status(); s.Dir != a || s.Offline || s.InUse != f.root(place{Dir: a}) || s.Total == 0 {
		t.Fatalf("status %+v", s)
	}
	if err := f.Set(ctx, b, nil); err != nil {
		t.Fatal(err)
	}
	put(t, f, events, "3.jpg")

	// The same after a restart, with every folder still read.
	f = New(ctx, Options{Store: st, Default: data})
	f.Look()
	for _, n := range []string{"1.jpg", "2.jpg", "3.jpg"} {
		has(t, f, events, n, n)
	}
	if got := f.All(events); len(got) != 3 {
		t.Fatalf("all %v", got)
	}
	if got := f.Days(plates); !slices.Equal(got, []string{"2026-01-02"}) {
		t.Fatalf("days %v", got)
	}
	f.Remove(plates, "2026-01-02")
	has(t, f, plates, "2026-01-02/2-p.jpg", "")
	f.RemoveOlder(events, time.Now().Add(-time.Hour))
	has(t, f, events, "3.jpg", "3.jpg")
	f.RemoveOlder(events, time.Now().Add(time.Hour))
	for _, n := range []string{"1.jpg", "2.jpg", "3.jpg"} {
		has(t, f, events, n, "")
	}
	// Back to the data directory.
	if err := f.Set(ctx, "", nil); err != nil {
		t.Fatal(err)
	}
	put(t, f, events, "4.jpg")
	if _, err := os.Stat(filepath.Join(events, "4.jpg")); err != nil {
		t.Fatal(err)
	}
}

// A drive that is gone leaves an empty mount point: nothing may be written
// there, and pictures go on in the data directory.
// The number of a removed event is used again: its old picture, in whatever
// folder, must not be shown for the new one.
func TestNumberUsedAgain(t *testing.T) {
	ctx := context.Background()
	data, one, two := t.TempDir(), filepath.Join(t.TempDir(), "one"), filepath.Join(t.TempDir(), "two")
	events := filepath.Join(data, "events")
	f := New(ctx, Options{Store: settings{}, Default: data})
	for i, dir := range []string{"", one, two, one, ""} {
		if err := f.Set(ctx, dir, nil); err != nil {
			t.Fatal(err)
		}
		want := string(rune('a' + i))
		if err := f.Write(events, "1.jpg", []byte(want)); err != nil {
			t.Fatal(err)
		}
		has(t, f, events, "1.jpg", want)
	}
}

func TestAway(t *testing.T) {
	ctx := context.Background()
	data, nas := t.TempDir(), filepath.Join(t.TempDir(), "nas")
	events := filepath.Join(data, "events")
	f := New(ctx, Options{Store: settings{}, Default: data})
	if err := f.Set(ctx, nas, nil); err != nil {
		t.Fatal(err)
	}
	put(t, f, events, "1.jpg")
	if err := os.Rename(nas, nas+"-gone"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(nas, 0o700); err != nil {
		t.Fatal(err)
	}
	put(t, f, events, "2.jpg")
	if ents, _ := os.ReadDir(nas); len(ents) != 0 {
		t.Fatalf("written to the mount point: %v", ents)
	}
	has(t, f, events, "2.jpg", "2.jpg")
	has(t, f, events, "1.jpg", "")
	if s := f.Status(); !s.Offline || s.InUse != data || s.Dir != nas {
		t.Fatalf("status %+v", s)
	}
	_ = os.Remove(nas)
	if err := os.Rename(nas+"-gone", nas); err != nil {
		t.Fatal(err)
	}
	f.Look()
	has(t, f, events, "1.jpg", "1.jpg")
	put(t, f, events, "3.jpg")
	if _, err := os.Stat(filepath.Join(events, "3.jpg")); err == nil {
		t.Fatal("not back in the chosen folder")
	}
}

func TestTwoComputersOneFolder(t *testing.T) {
	ctx, nas := context.Background(), t.TempDir()
	d1, d2 := t.TempDir(), t.TempDir()
	f1, f2 := New(ctx, Options{Store: settings{}, Default: d1}), New(ctx, Options{Store: settings{}, Default: d2})
	for _, f := range []*Folders{f1, f2} {
		if err := f.Set(ctx, nas, nil); err != nil {
			t.Fatal(err)
		}
	}
	put(t, f1, filepath.Join(d1, "events"), "1.jpg")
	has(t, f2, filepath.Join(d2, "events"), "1.jpg", "")
	f2.RemoveOlder(filepath.Join(d2, "events"), time.Now().Add(time.Hour))
	has(t, f1, filepath.Join(d1, "events"), "1.jpg", "1.jpg")
}

func TestBadFolder(t *testing.T) {
	ctx, st := context.Background(), settings{}
	f := New(ctx, Options{Store: st, Default: t.TempDir()})
	file := filepath.Join(t.TempDir(), "file")
	_ = os.WriteFile(file, nil, 0o600)
	for _, dir := range []string{"relative", file} {
		if err := f.Set(ctx, dir, nil); err == nil {
			t.Fatalf("%s accepted", dir)
		}
	}
	if len(st) != 0 {
		t.Fatalf("saved %v", st)
	}
}
