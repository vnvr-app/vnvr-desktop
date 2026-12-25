package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// AuditEntry is one row of the audit log (package audit computes Hash).
type AuditEntry struct {
	ID        int64
	Time      time.Time
	Kind      string
	ActorKind string // "local" | "remote" | "system"
	ActorID   string
	ActorName string
	Target    string
	Detail    string // JSON object
	PrevHash  string
	Hash      string
}

// AuditQuery filters ListAudit. Zero fields do not filter.
type AuditQuery struct {
	From, To time.Time // ts in [From, To)
	// Kinds keeps entries whose kind equals one of these, or starts with it
	// followed by a dot ("device" matches "device.add").
	Kinds []string
	// Actor is "local", "system" or a remote client id.
	Actor    string
	BeforeID int64 // only entries with a smaller id (paging, newest first)
	// Asc lists oldest first, entries with an id above AfterID only.
	Asc     bool
	AfterID int64
	Limit   int
}

// AuditLog is the append-only table (SQLite has it).
type AuditLog interface {
	LastAudit(ctx context.Context) (AuditEntry, error) // ErrNotFound when empty
	InsertAudit(ctx context.Context, e AuditEntry) error
	// ListAudit returns entries newest first, or oldest first with q.Asc.
	ListAudit(ctx context.Context, q AuditQuery) ([]AuditEntry, error)
	// DeleteAuditBefore removes entries older than t and returns how many,
	// with the last one removed.
	DeleteAuditBefore(ctx context.Context, t time.Time) (int64, AuditEntry, error)
}

var _ AuditLog = (*SQLite)(nil)

const auditCols = `id, ts_ms, kind, actor_kind, actor_id, actor_name, target, detail, prev_hash, hash`

func scanAudit(r interface{ Scan(...any) error }) (AuditEntry, error) {
	var e AuditEntry
	var ts int64
	err := r.Scan(&e.ID, &ts, &e.Kind, &e.ActorKind, &e.ActorID, &e.ActorName, &e.Target, &e.Detail, &e.PrevHash, &e.Hash)
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNotFound
	}
	e.Time = time.UnixMilli(ts)
	return e, err
}

// LastAudit returns the newest entry.
func (s *SQLite) LastAudit(ctx context.Context) (AuditEntry, error) {
	return scanAudit(s.db.QueryRowContext(ctx, `SELECT `+auditCols+` FROM audit_log ORDER BY id DESC LIMIT 1`))
}

// InsertAudit stores an entry with its id. The table has no UPDATE path.
func (s *SQLite) InsertAudit(ctx context.Context, e AuditEntry) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO audit_log (`+auditCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.Time.UnixMilli(), e.Kind, e.ActorKind, e.ActorID, e.ActorName, e.Target, e.Detail, e.PrevHash, e.Hash)
	return err
}

// ListAudit returns the entries matching q.
func (s *SQLite) ListAudit(ctx context.Context, q AuditQuery) ([]AuditEntry, error) {
	var where []string
	var args []any
	if !q.From.IsZero() {
		where, args = append(where, "ts_ms >= ?"), append(args, q.From.UnixMilli())
	}
	if !q.To.IsZero() {
		where, args = append(where, "ts_ms < ?"), append(args, q.To.UnixMilli())
	}
	if len(q.Kinds) > 0 {
		var or []string
		for _, k := range q.Kinds {
			or = append(or, "(kind = ? OR substr(kind, 1, ?) = ?)")
			args = append(args, k, len(k)+1, k+".")
		}
		where = append(where, "("+strings.Join(or, " OR ")+")")
	}
	switch q.Actor {
	case "":
	case "local", "system":
		where, args = append(where, "actor_kind = ?"), append(args, q.Actor)
	default:
		where, args = append(where, "actor_kind = 'remote' AND actor_id = ?"), append(args, q.Actor)
	}
	if q.BeforeID > 0 {
		where, args = append(where, "id < ?"), append(args, q.BeforeID)
	}
	order := "DESC"
	if q.Asc {
		where, args = append(where, "id > ?"), append(args, q.AfterID)
		order = "ASC"
	}
	sqlq := `SELECT ` + auditCols + ` FROM audit_log`
	if len(where) > 0 {
		sqlq += " WHERE " + strings.Join(where, " AND ")
	}
	sqlq += " ORDER BY id " + order
	if q.Limit > 0 {
		sqlq += " LIMIT ?"
		args = append(args, q.Limit)
	}
	rows, err := s.db.QueryContext(ctx, sqlq, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		e, err := scanAudit(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// DeleteAuditBefore removes entries older than t (retention).
func (s *SQLite) DeleteAuditBefore(ctx context.Context, t time.Time) (int64, AuditEntry, error) {
	last, err := scanAudit(s.db.QueryRowContext(ctx, `SELECT `+auditCols+` FROM audit_log WHERE ts_ms < ? ORDER BY id DESC LIMIT 1`, t.UnixMilli()))
	if errors.Is(err, ErrNotFound) {
		return 0, AuditEntry{}, nil
	}
	if err != nil {
		return 0, AuditEntry{}, err
	}
	// Delete by id so the log stays a prefix-free chain even if a clock
	// jumped back and a later entry has an older time.
	res, err := s.db.ExecContext(ctx, `DELETE FROM audit_log WHERE id <= ?`, last.ID)
	if err != nil {
		return 0, AuditEntry{}, err
	}
	n, _ := res.RowsAffected()
	return n, last, nil
}

// DB is the database handle, for tests that tamper with the audit table.
func (s *SQLite) DB() *sql.DB { return s.db }
