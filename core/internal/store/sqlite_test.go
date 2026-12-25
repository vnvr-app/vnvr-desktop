package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func TestSQLite(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "core.db")
	s, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := s.SchemaVersion(ctx); v != len(migrations) {
		t.Fatalf("schema %d", v)
	}

	if _, err := s.GetDevice(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetDevice missing: %v", err)
	}
	if err := s.DeleteDevice(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteDevice missing: %v", err)
	}

	a := model.Device{ID: "a1", Name: "NVR", Host: "192.168.1.10", Port: 80,
		Info:     model.DeviceInfo{Vendor: model.VendorHikvision, Model: "DS-7616", ChannelCount: 2},
		Channels: []model.Channel{{Index: 1, Name: "Gate", Online: true, Main: model.StreamInfo{Codec: "h265"}}}}
	b := model.Device{ID: "b2", Name: "Cam", Host: "192.168.1.11", Port: 554, Info: model.DeviceInfo{Vendor: model.VendorRTSP}, RTSPURL: "rtsp://192.168.1.11/stream1"}
	for _, d := range []model.Device{a, b} {
		if err := s.PutDevice(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	// Update keeps order.
	a.Name = "NVR renamed"
	if err := s.PutDevice(ctx, a); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListDevices(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("list: %v %v", list, err)
	}
	if list[0].ID != "a1" || list[0].Name != "NVR renamed" || list[1].ID != "b2" {
		t.Fatalf("order/update: %+v", list)
	}
	if list[0].Channels[0].Main.Codec != "h265" || list[0].Info.Model != "DS-7616" {
		t.Fatalf("round trip: %+v", list[0])
	}
	if list[1].Channels == nil || list[1].RTSPURL != b.RTSPURL {
		t.Fatalf("rtsp device: %+v", list[1])
	}
	if err := s.DeleteDevice(ctx, "a1"); err != nil {
		t.Fatal(err)
	}

	if _, err := s.GetSetting(ctx, "ui.theme"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing setting: %v", err)
	}
	_ = s.SetSetting(ctx, "ui.theme", "dark")
	_ = s.SetSetting(ctx, "ui.theme", "light")
	if v, _ := s.GetSetting(ctx, "ui.theme"); v != "light" {
		t.Fatalf("setting %q", v)
	}
	s.Close()

	// Reopen: data persists, migrations are not re-run.
	s, err = OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	list, _ = s.ListDevices(ctx)
	if len(list) != 1 || list[0].ID != "b2" {
		t.Fatalf("after reopen: %+v", list)
	}
	if v, _ := s.GetSetting(ctx, "ui.theme"); v != "light" {
		t.Fatalf("setting after reopen %q", v)
	}
}

func TestSQLiteNewerSchema(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "core.db")
	s, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	s.db.Exec(`PRAGMA user_version = 999`)
	s.Close()
	if _, err := OpenSQLite(ctx, path); err == nil {
		t.Fatal("opened a newer schema")
	}
}
