package store

import (
	"context"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// A device from schema 28 (0.10.0) keeps its events; the switch is stored
// apart from what PutDevice writes.
func TestEventsOffUpgrade(t *testing.T) {
	ctx := context.Background()
	s := openAt(t, 28)
	if _, err := s.db.Exec(`INSERT INTO devices (id, name, host, port, vendor, rtsp_url, info, channels, created_at) VALUES ('d1', 'A', 'h', 80, 'dahua', '', '{}', '[]', 1)`); err != nil {
		t.Fatal(err)
	}
	if err := s.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	d, err := s.GetDevice(ctx, "d1")
	if err != nil || d.EventsOff {
		t.Fatalf("%+v %v", d, err)
	}
	if err := s.SetDeviceEventsOff(ctx, "d1", true); err != nil {
		t.Fatal(err)
	}
	if err := s.PutDevice(ctx, *d); err != nil { // the copy still says on
		t.Fatal(err)
	}
	if d, _ = s.GetDevice(ctx, "d1"); !d.EventsOff {
		t.Fatal("PutDevice turned it on again")
	}
	if err := s.SetDeviceEventsOff(ctx, "nope", true); err != ErrNotFound {
		t.Fatal(err)
	}
	if err := s.PutDevice(ctx, model.Device{ID: "d2", EventsOff: true}); err != nil {
		t.Fatal(err)
	}
	if d, _ = s.GetDevice(ctx, "d2"); !d.EventsOff {
		t.Fatal("a new device lost the switch")
	}
}
