package stats

import (
	"context"
	"fmt"
	"slices"
	"time"
)

// Groups a correction can be made to.
const (
	GroupVehicle = "vehicle"
	GroupPerson  = "person"
)

var vehicleClasses = []string{"car", "motorbike", "bus", "truck", "bicycle"}

// maxAdjusted bounds a corrected number.
const maxAdjusted = 1_000_000

// Target is the number a group should show.
type Target struct {
	In, Out int
}

// adjustments adds up the corrections of the channels made in [from, to).
// With classes, only the groups they belong to.
func (s *Store) adjustments(ctx context.Context, chs []Channel, from, to time.Time, classes []string) (map[string]Counts, error) {
	var out map[string]Counts
	for _, c := range chs {
		rows, err := s.DB.QueryContext(ctx, `SELECT grp, SUM(n_in), SUM(n_out) FROM ai_count_adjust
			WHERE device_id = ? AND channel = ? AND at >= ? AND at <= ? GROUP BY grp`,
			c.DeviceID, c.Channel, from.Unix(), to.Unix())
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var grp string
			var in, o int
			if err := rows.Scan(&grp, &in, &o); err != nil {
				rows.Close()
				return nil, err
			}
			if len(classes) > 0 && !slices.ContainsFunc(classes, func(cl string) bool {
				return grp == GroupPerson && cl == GroupPerson || grp == GroupVehicle && slices.Contains(vehicleClasses, normClass(cl))
			}) {
				continue
			}
			if out == nil {
				out = map[string]Counts{}
			}
			t := out[grp]
			t.In += in
			t.Out += o
			out[grp] = t
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}

// Adjust makes the channel show the given numbers for [from, now], per group.
// What was counted stays; only the difference is written.
func (s *Store) Adjust(ctx context.Context, ch Channel, from time.Time, want map[string]Target) error {
	now := s.now()
	if ch.DeviceID == "" || ch.Channel < 1 || len(want) == 0 || from.IsZero() || !now.After(from) || now.Sub(from) > 48*time.Hour {
		return fmt.Errorf("%w: adjust", ErrInvalid)
	}
	for grp, w := range want {
		if grp != GroupVehicle && grp != GroupPerson || w.In < 0 || w.Out < 0 || w.In > maxAdjusted || w.Out > maxAdjusted {
			return fmt.Errorf("%w: adjust", ErrInvalid)
		}
	}
	res, err := s.Stats(ctx, Query{Channels: []Channel{ch}, From: from, To: now.Add(time.Second)})
	if err != nil {
		return err
	}
	for grp, w := range want {
		have := res.Adjust[grp]
		for class, c := range res.Totals {
			if grp == GroupPerson && class == GroupPerson || grp == GroupVehicle && slices.Contains(vehicleClasses, class) {
				have.In += c.In
				have.Out += c.Out
			}
		}
		if w.In == have.In && w.Out == have.Out {
			continue
		}
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO ai_count_adjust (device_id, channel, at, grp, n_in, n_out) VALUES (?, ?, ?, ?, ?, ?)`,
			ch.DeviceID, ch.Channel, now.Unix(), grp, w.In-have.In, w.Out-have.Out); err != nil {
			return err
		}
	}
	return nil
}

// ClearAdjust takes back the corrections of the channel made since from.
func (s *Store) ClearAdjust(ctx context.Context, ch Channel, from time.Time) error {
	if ch.DeviceID == "" || ch.Channel < 1 || from.IsZero() {
		return fmt.Errorf("%w: adjust", ErrInvalid)
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM ai_count_adjust WHERE device_id = ? AND channel = ? AND at >= ?`,
		ch.DeviceID, ch.Channel, from.Unix())
	return err
}
