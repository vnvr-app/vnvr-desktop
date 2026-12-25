package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestHubClients(t *testing.T) {
	ctx := context.Background()
	s, err := OpenSQLite(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.UnixMilli(time.Now().UnixMilli())
	c := HubClient{ID: "aaaaaaaaaaaaaaaa", Pub: make([]byte, 32), Name: "Laptop", Platform: "desktop", Role: "viewer",
		Channels: []HubChan{{DeviceID: "abc", Channel: 2}}, PairedAt: now}
	if err := s.PutHubClient(ctx, c); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetHubClient(ctx, c.ID)
	if err != nil || got.Name != "Laptop" || len(got.Channels) != 1 || !got.PairedAt.Equal(now) || !got.LastSeen.IsZero() {
		t.Fatalf("get: %+v %v", got, err)
	}
	if err := s.TouchHubClient(ctx, c.ID, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	list, _ := s.ListHubClients(ctx)
	if len(list) != 1 || list[0].LastSeen.IsZero() {
		t.Fatalf("list: %+v", list)
	}
	if err := s.DeleteHubClient(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetHubClient(ctx, c.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
	if err := s.DeleteHubClient(ctx, c.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
}
