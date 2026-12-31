package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Groups stores camera groups (SQLite has it). A separate camera names its
// group in Device.GroupID; the channels of recorders are kept with the group.
type Groups interface {
	ListGroups(ctx context.Context) ([]model.Group, error)
	GetGroup(ctx context.Context, id string) (model.Group, error)
	// PutGroup inserts or renames a group, keeping its place in the list,
	// and replaces its channels with g.Channels.
	PutGroup(ctx context.Context, g model.Group) error
	// DropGroupChannels takes every channel of a device out of the groups.
	DropGroupChannels(ctx context.Context, deviceID string) error
	// DeleteGroup removes a group; its cameras stay, on their own.
	DeleteGroup(ctx context.Context, id string) error
}

var _ Groups = (*SQLite)(nil)

func (s *SQLite) ListGroups(ctx context.Context) ([]model.Group, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name FROM device_groups ORDER BY created_at, rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Group{}
	for rows.Next() {
		var g model.Group
		if err := rows.Scan(&g.ID, &g.Name); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close() // there is one connection
	chans, err := s.groupChannels(ctx, `SELECT group_id, device_id, channel FROM device_group_channels ORDER BY pos`)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Channels = chans[out[i].ID]
	}
	return out, nil
}

func (s *SQLite) groupChannels(ctx context.Context, query string, args ...any) (map[string][]model.GroupChannel, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]model.GroupChannel{}
	for rows.Next() {
		var id string
		var c model.GroupChannel
		if err := rows.Scan(&id, &c.DeviceID, &c.Channel); err != nil {
			return nil, err
		}
		out[id] = append(out[id], c)
	}
	return out, rows.Err()
}

func (s *SQLite) GetGroup(ctx context.Context, id string) (model.Group, error) {
	g := model.Group{ID: id}
	err := s.db.QueryRowContext(ctx, `SELECT name FROM device_groups WHERE id = ?`, id).Scan(&g.Name)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return g, ErrNotFound
		}
		return g, err
	}
	chans, err := s.groupChannels(ctx, `SELECT group_id, device_id, channel FROM device_group_channels WHERE group_id = ? ORDER BY pos`, id)
	g.Channels = chans[id]
	return g, err
}

func (s *SQLite) PutGroup(ctx context.Context, g model.Group) error {
	if g.ID == "" {
		return errors.New("group id is empty")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO device_groups (id, name, created_at) VALUES (?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name`, g.ID, g.Name, time.Now().UnixNano()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM device_group_channels WHERE group_id = ?`, g.ID); err != nil {
		return err
	}
	for i, c := range g.Channels {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO device_group_channels (group_id, device_id, channel, pos) VALUES (?, ?, ?, ?)`, g.ID, c.DeviceID, c.Channel, i); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *SQLite) DropGroupChannels(ctx context.Context, deviceID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM device_group_channels WHERE device_id = ?`, deviceID)
	return err
}

func (s *SQLite) DeleteGroup(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM device_groups WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM device_group_channels WHERE group_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE devices SET group_id = '' WHERE group_id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}
