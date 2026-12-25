package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Groups stores camera groups (SQLite has it). A device names its group in
// Device.GroupID.
type Groups interface {
	ListGroups(ctx context.Context) ([]model.Group, error)
	GetGroup(ctx context.Context, id string) (model.Group, error)
	// PutGroup inserts or renames a group, keeping its place in the list.
	PutGroup(ctx context.Context, g model.Group) error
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
	return g, nil
}

func (s *SQLite) PutGroup(ctx context.Context, g model.Group) error {
	if g.ID == "" {
		return errors.New("group id is empty")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO device_groups (id, name, created_at) VALUES (?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name`, g.ID, g.Name, time.Now().UnixNano())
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
	if _, err := tx.ExecContext(ctx, `UPDATE devices SET group_id = '' WHERE group_id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}
