package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestNotices(t *testing.T) {
	ctx := context.Background()
	s, err := OpenSQLite(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	a, err := s.AddNotice(ctx, Notice{Kind: "update.available", Level: "info", Params: map[string]string{"version": "0.2.0"}, Link: "settings/about", Key: "update.available"})
	if err != nil || a.ID == 0 {
		t.Fatal(a, err)
	}
	b, _ := s.AddNotice(ctx, Notice{Kind: "recording.paused", Level: "warn", Key: "recording.paused"})
	// The same unread condition again replaces the first and becomes the newest.
	c, _ := s.AddNotice(ctx, Notice{Kind: "update.available", Level: "info", Params: map[string]string{"version": "0.3.0"}, Key: "update.available"})
	list, unread, err := s.ListNotices(ctx, 10)
	if err != nil || len(list) != 2 || unread != 2 {
		t.Fatalf("list %v unread %d err %v", list, unread, err)
	}
	if list[0].ID != c.ID || list[0].Params["version"] != "0.3.0" || list[1].ID != b.ID {
		t.Fatalf("order %+v", list)
	}

	if err := s.MarkNoticesRead(ctx, []int64{b.ID}); err != nil {
		t.Fatal(err)
	}
	// Once read, a repeat is a new entry.
	if _, err := s.AddNotice(ctx, Notice{Kind: "recording.paused", Level: "warn", Key: "recording.paused"}); err != nil {
		t.Fatal(err)
	}
	list, unread, _ = s.ListNotices(ctx, 10)
	if len(list) != 3 || unread != 2 || !list[2].Read {
		t.Fatalf("after read: %+v unread %d", list, unread)
	}
	if err := s.MarkNoticesRead(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if _, unread, _ = s.ListNotices(ctx, 10); unread != 0 {
		t.Fatal("unread", unread)
	}
	if err := s.PruneNotices(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if list, _, _ = s.ListNotices(ctx, 10); len(list) != 1 {
		t.Fatal("prune", len(list))
	}
	if err := s.ClearNotices(ctx); err != nil {
		t.Fatal(err)
	}
	if list, _, _ = s.ListNotices(ctx, 10); len(list) != 0 {
		t.Fatal("clear", len(list))
	}
}
