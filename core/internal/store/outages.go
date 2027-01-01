package store

import (
	"context"
	"time"
)

// Outage is one time something was lost: a device, a camera of a recorder,
// recording on this computer, its disk, or VNVR itself. Names are kept as
// they were, so the history still reads well after a device is renamed or
// removed.
type Outage struct {
	ID       int64
	Kind     string // package outage, Kind*
	DeviceID string
	Channel  int
	Device   string // device name, or the folder of a disk
	Camera   string
	Cameras  int // cameras behind the device
	Start    time.Time
	End      time.Time // zero while it lasts
	// Why it ended, when it did not come back: "removed" or "off". For VNVR
	// itself: "stopped", "sleep" or "" (cut off).
	Reason string
	// Muted: one of many in a row, left out of the messages.
	Muted bool
	// Noticed and Sent are bits: 1 the loss, 2 the return.
	Noticed, Sent int
}

// Outages keeps the history of outages (SQLite has it).
type Outages interface {
	// PutOutage inserts o (ID 0) or updates it, and returns it with its id.
	PutOutage(ctx context.Context, o Outage) (Outage, error)
	// ListOutages returns those before id before (0: all), newest first.
	ListOutages(ctx context.Context, before int64, limit int) ([]Outage, error)
	// RecentOutages returns those open, not fully told, or started since t,
	// oldest first.
	RecentOutages(ctx context.Context, t time.Time) ([]Outage, error)
	// DeleteOutagesBefore removes those that ended before t.
	DeleteOutagesBefore(ctx context.Context, t time.Time) error
}

var _ Outages = (*SQLite)(nil)

const outageCols = `id, kind, device_id, channel, device, camera, cameras, start_ms, end_ms, reason, muted, noticed, sent`

func (s *SQLite) PutOutage(ctx context.Context, o Outage) (Outage, error) {
	end := int64(0)
	if !o.End.IsZero() {
		end = o.End.UnixMilli()
	}
	var id any
	if o.ID > 0 {
		id = o.ID
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO outages (`+outageCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET end_ms = excluded.end_ms, reason = excluded.reason, muted = excluded.muted, noticed = excluded.noticed, sent = excluded.sent`,
		id, o.Kind, o.DeviceID, o.Channel, o.Device, o.Camera, o.Cameras, o.Start.UnixMilli(), end, o.Reason, o.Muted, o.Noticed, o.Sent)
	if err != nil {
		return o, err
	}
	if o.ID == 0 {
		o.ID, err = res.LastInsertId()
	}
	return o, err
}

func (s *SQLite) ListOutages(ctx context.Context, before int64, limit int) ([]Outage, error) {
	return s.outages(ctx, `WHERE ? = 0 OR id < ? ORDER BY id DESC LIMIT ?`, before, before, limit)
}

func (s *SQLite) RecentOutages(ctx context.Context, t time.Time) ([]Outage, error) {
	return s.outages(ctx, `WHERE end_ms = 0 OR start_ms >= ? OR (muted = 0 AND (noticed < 3 OR sent < 3)) ORDER BY id`, t.UnixMilli())
}

func (s *SQLite) DeleteOutagesBefore(ctx context.Context, t time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM outages WHERE end_ms > 0 AND end_ms < ?`, t.UnixMilli())
	return err
}

func (s *SQLite) outages(ctx context.Context, where string, args ...any) ([]Outage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+outageCols+` FROM outages `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Outage{}
	for rows.Next() {
		var o Outage
		var start, end int64
		if err := rows.Scan(&o.ID, &o.Kind, &o.DeviceID, &o.Channel, &o.Device, &o.Camera, &o.Cameras, &start, &end, &o.Reason, &o.Muted, &o.Noticed, &o.Sent); err != nil {
			return nil, err
		}
		o.Start = time.UnixMilli(start)
		if end > 0 {
			o.End = time.UnixMilli(end)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}
