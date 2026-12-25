package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Notice is one entry of the in-app notification center.
type Notice struct {
	ID int64
	// Key groups repeats of one condition ("recording.paused"): adding a
	// notice whose key matches an unread one refreshes that one instead.
	Key    string
	Kind   string            // what happened, e.g. "update.available"
	Level  string            // "info", "ok", "warn" or "error"
	Params map[string]string // values for the UI's text and link
	Link   string            // page to open, e.g. "settings/about"
	At     time.Time
	Read   bool
}

// Notices keeps the notification center (SQLite has it).
type Notices interface {
	// AddNotice stores n and returns it with its id and time. With a key
	// matching an unread notice, that notice is updated and moved to now.
	AddNotice(ctx context.Context, n Notice) (Notice, error)
	// ListNotices returns the newest first, at most limit, and the unread count.
	ListNotices(ctx context.Context, limit int) ([]Notice, int, error)
	// MarkNoticesRead marks ids read; no ids marks all.
	MarkNoticesRead(ctx context.Context, ids []int64) error
	// ClearNotices deletes every notice.
	ClearNotices(ctx context.Context) error
	// PruneNotices keeps the newest keep notices.
	PruneNotices(ctx context.Context, keep int) error
}

var _ Notices = (*SQLite)(nil)

const noticeCols = `id, key, kind, level, params, link, created_ms, read`

func (s *SQLite) AddNotice(ctx context.Context, n Notice) (Notice, error) {
	if n.At.IsZero() {
		n.At = time.Now()
	}
	if n.Params == nil {
		n.Params = map[string]string{}
	}
	pj, err := json.Marshal(n.Params)
	if err != nil {
		return n, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return n, err
	}
	defer func() { _ = tx.Rollback() }()
	if n.Key != "" {
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM notices WHERE key = ? AND read = 0 ORDER BY id DESC LIMIT 1`, n.Key).Scan(&id)
		switch {
		case err == nil:
			// Delete and insert again so the id orders it as the newest.
			if _, err := tx.ExecContext(ctx, `DELETE FROM notices WHERE id = ?`, id); err != nil {
				return n, err
			}
		case !errors.Is(err, sql.ErrNoRows):
			return n, err
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO notices (key, kind, level, params, link, created_ms, read) VALUES (?, ?, ?, ?, ?, ?, 0)`,
		n.Key, n.Kind, n.Level, string(pj), n.Link, n.At.UnixMilli())
	if err != nil {
		return n, err
	}
	if n.ID, err = res.LastInsertId(); err != nil {
		return n, err
	}
	n.Read = false
	return n, tx.Commit()
}

func (s *SQLite) ListNotices(ctx context.Context, limit int) ([]Notice, int, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+noticeCols+` FROM notices ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Notice{}
	for rows.Next() {
		var n Notice
		var pj string
		var at int64
		var read int
		if err := rows.Scan(&n.ID, &n.Key, &n.Kind, &n.Level, &pj, &n.Link, &at, &read); err != nil {
			return nil, 0, err
		}
		if err := json.Unmarshal([]byte(pj), &n.Params); err != nil {
			n.Params = map[string]string{}
		}
		n.At = time.UnixMilli(at)
		n.Read = read != 0
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var unread int
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notices WHERE read = 0`).Scan(&unread)
	return out, unread, err
}

func (s *SQLite) MarkNoticesRead(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		_, err := s.db.ExecContext(ctx, `UPDATE notices SET read = 1 WHERE read = 0`)
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE notices SET read = 1 WHERE id = ?`, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *SQLite) ClearNotices(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM notices`)
	return err
}

func (s *SQLite) PruneNotices(ctx context.Context, keep int) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM notices WHERE id NOT IN (SELECT id FROM notices ORDER BY id DESC LIMIT ?)`, keep)
	return err
}
