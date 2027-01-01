package store

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func TestGroups(t *testing.T) {
	ctx := context.Background()
	s, err := OpenSQLite(ctx, filepath.Join(t.TempDir(), "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.PutGroup(ctx, model.Group{ID: "g1", Name: "Kho"}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutGroup(ctx, model.Group{ID: "g2", Name: "Cổng"}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutGroup(ctx, model.Group{ID: "g1", Name: "Kho 2"}); err != nil {
		t.Fatal(err)
	}
	l, err := s.ListGroups(ctx)
	if err != nil || len(l) != 2 || l[0].ID != "g1" || l[0].Name != "Kho 2" || l[1].ID != "g2" {
		t.Fatalf("list %+v %v", l, err)
	}
	cam := model.Device{ID: "c1", Name: "Cam", Host: "h", Port: 554, Info: model.DeviceInfo{Vendor: model.VendorRTSP}, GroupID: "g1"}
	if err := s.PutDevice(ctx, cam); err != nil {
		t.Fatal(err)
	}
	if d, _ := s.GetDevice(ctx, "c1"); d.GroupID != "g1" {
		t.Fatalf("group id %q", d.GroupID)
	}
	if err := s.DeleteGroup(ctx, "g1"); err != nil {
		t.Fatal(err)
	}
	if d, _ := s.GetDevice(ctx, "c1"); d.GroupID != "" {
		t.Fatalf("camera kept a deleted group: %q", d.GroupID)
	}
	if _, err := s.GetGroup(ctx, "g1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetGroup deleted: %v", err)
	}
	if err := s.DeleteGroup(ctx, "g1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteGroup twice: %v", err)
	}
}

// Migration 12 names the only channel of a camera after the camera.
func TestMigrationSoloChannelName(t *testing.T) {
	ctx := context.Background()
	s2 := openAt(t, 11)
	_, err := s2.db.ExecContext(ctx, `INSERT INTO devices (id, name, host, port, vendor, rtsp_url, info, channels, created_at) VALUES
		('c1', 'Gate cam', '192.168.1.5', 554, 'rtsp', 'rtsp://192.168.1.5/x', '{}', '[{"index":1,"name":"192.168.1.5"}]', 1),
		('n1', 'NVR', '192.168.1.9', 80, 'hikvision', '', '{}', '[{"index":1,"name":"A"},{"index":2,"name":"B"}]', 2)`)
	if err != nil {
		t.Fatal(err)
	}
	if err := s2.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	c, _ := s2.GetDevice(ctx, "c1")
	n, _ := s2.GetDevice(ctx, "n1")
	if c.Channels[0].Name != "Gate cam" || c.GroupID != "" || n.Channels[0].Name != "A" || n.Channels[1].Name != "B" {
		t.Fatalf("after migration %+v %+v", c.Channels, n.Channels)
	}
}

func TestGroupChannels(t *testing.T) {
	ctx := context.Background()
	s, err := OpenSQLite(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	chans := []model.GroupChannel{{DeviceID: "b", Channel: 2}, {DeviceID: "a", Channel: 1}}
	if err := s.PutGroup(ctx, model.Group{ID: "g1", Name: "G", Channels: chans}); err != nil {
		t.Fatal(err)
	}
	if g, err := s.GetGroup(ctx, "g1"); err != nil || !slices.Equal(g.Channels, chans) {
		t.Fatalf("%+v %v", g, err)
	}
	if err := s.DropGroupChannels(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if l, err := s.ListGroups(ctx); err != nil || len(l) != 1 || !slices.Equal(l[0].Channels, chans[1:]) {
		t.Fatalf("%+v %v", l, err)
	}
	if err := s.DeleteGroup(ctx, "g1"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM device_group_channels`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d rows left, %v", n, err)
	}
}
