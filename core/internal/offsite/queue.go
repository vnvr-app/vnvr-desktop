package offsite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Kinds of files.
const (
	KindClip      = "clip"
	KindRecording = "recording"
)

// States of a file.
const (
	FileWaiting = "waiting"
	FileSent    = "sent"
	FileFailed  = "failed"
	// FileMissing: nothing was recorded on this computer at that time, or
	// the recording was deleted before its turn came.
	FileMissing = "missing"
)

// File is one clip or recording, waiting or on the storage.
type File struct {
	ID        int64     `json:"id"`
	Install   string    `json:"-"`
	Kind      string    `json:"kind"`
	DeviceID  string    `json:"deviceId"`
	Channel   int       `json:"channel"`
	Camera    string    `json:"camera"`
	Label     string    `json:"label"` // event kinds, or "recording"
	Start     time.Time `json:"start"`
	End       time.Time `json:"end"`
	State     string    `json:"state"`
	Path      string    `json:"path"`
	RemoteID  string    `json:"-"`
	Size      int64     `json:"size"`
	Encrypted bool      `json:"encrypted"`
	Tries     int       `json:"-"`
	SentAt    time.Time `json:"sentAt,omitzero"`
	Error     string    `json:"error,omitempty"`
	// Computer made the file; Mine when it is this installation, Locked
	// when its password has not been given here.
	Computer string `json:"computer"`
	Mine     bool   `json:"mine"`
	Locked   bool   `json:"locked"`
}

const fileColumns = `id, install, kind, device_id, channel, camera, label, start_ms, end_ms, state, path, remote_id, size, encrypted, tries, sent_ms, error`

func (s *Service) query(ctx context.Context, tail string, args ...any) ([]File, error) {
	rows, err := s.o.DB.QueryContext(ctx, `SELECT `+fileColumns+` FROM offsite_files `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []File{}
	for rows.Next() {
		var f File
		var start, end, sent int64
		if err := rows.Scan(&f.ID, &f.Install, &f.Kind, &f.DeviceID, &f.Channel, &f.Camera, &f.Label, &start, &end, &f.State, &f.Path,
			&f.RemoteID, &f.Size, &f.Encrypted, &f.Tries, &sent, &f.Error); err != nil {
			return nil, err
		}
		f.Start, f.End = time.UnixMilli(start), time.UnixMilli(end)
		if sent > 0 {
			f.SentAt = time.UnixMilli(sent)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// add queues a file once.
func (s *Service) add(ctx context.Context, f File, tgt string) (bool, error) {
	r, err := s.o.DB.ExecContext(ctx, `INSERT OR IGNORE INTO offsite_files (install, target, kind, device_id, channel, camera, label, start_ms, end_ms, state)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, f.Install, tgt, f.Kind, f.DeviceID, f.Channel, f.Camera, f.Label, f.Start.UnixMilli(), f.End.UnixMilli(), FileWaiting)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n > 0, err
}

// next is the file to send now: the newest clip, as what just happened
// matters most, or the oldest recording, as it is deleted here first.
func (s *Service) next(ctx context.Context, me, tgt, kind string) (*File, error) {
	order := "DESC"
	if kind == KindRecording {
		order = "ASC"
	}
	l, err := s.query(ctx, `WHERE state = ? AND kind = ? AND install = ? AND target = ? AND retry_ms <= ? ORDER BY tries > 0, start_ms `+order+` LIMIT 1`,
		FileWaiting, kind, me, tgt, s.o.Now().UnixMilli())
	if err != nil || len(l) == 0 {
		return nil, err
	}
	return &l[0], nil
}

// adopt moves what waits for another storage to the chosen one, and drops
// what a restored database still had waiting on the other computer.
func (s *Service) adopt(ctx context.Context, me, tgt string) error {
	_, err1 := s.o.DB.ExecContext(ctx, `DELETE FROM offsite_files WHERE state <> ? AND install <> ?`, FileSent, me)
	_, err2 := s.o.DB.ExecContext(ctx, `UPDATE OR REPLACE offsite_files SET target = ?, tries = 0, retry_ms = 0 WHERE state <> ? AND install = ? AND target <> ?`, tgt, FileSent, me, tgt)
	return errors.Join(err1, err2)
}

func (s *Service) markSent(ctx context.Context, f File, tgt string) error {
	_, err := s.o.DB.ExecContext(ctx, `UPDATE offsite_files SET state = ?, path = ?, remote_id = ?, size = ?, encrypted = ?, sent_ms = ?, start_ms = ?, end_ms = ?, error = '' WHERE id = ? AND install = ? AND target = ?`,
		FileSent, f.Path, f.RemoteID, f.Size, f.Encrypted, s.o.Now().UnixMilli(), f.Start.UnixMilli(), f.End.UnixMilli(), f.ID, f.Install, tgt)
	return err
}

func (s *Service) markFailed(ctx context.Context, f File, state, msg string, retry time.Time) error {
	ms := int64(0)
	if !retry.IsZero() {
		ms = retry.UnixMilli()
	}
	_, err := s.o.DB.ExecContext(ctx, `UPDATE offsite_files SET state = ?, error = ?, tries = tries + 1, retry_ms = ? WHERE id = ?`, state, msg, ms, f.ID)
	return err
}

func (s *Service) forget(ctx context.Context, id int64) error {
	removeOf(s.dir("view"), id, "")
	_, err := s.o.DB.ExecContext(ctx, `DELETE FROM offsite_files WHERE id = ?`, id)
	return err
}

// Retry puts the files that failed back in the queue and tries at once.
func (s *Service) Retry(ctx context.Context) error {
	_, err := s.o.DB.ExecContext(ctx, `UPDATE offsite_files SET state = ?, tries = 0, retry_ms = 0, error = '' WHERE state IN (?, ?)`, FileWaiting, FileWaiting, FileFailed)
	s.restart()
	return err
}

func (s *Service) counts(ctx context.Context, me, tgt string, st *Status) {
	rows, err := s.o.DB.QueryContext(ctx, `SELECT state, COUNT(*), COALESCE(SUM(size), 0), MAX(sent_ms), MAX(CASE WHEN state = 'failed' THEN error ELSE '' END),
		MAX(CASE WHEN target = ?2 THEN 1 ELSE 0 END)
		FROM offsite_files WHERE install = ?1 AND (state <> 'sent' OR target = ?2) AND (state <> 'missing' OR start_ms > ?3) GROUP BY state`,
		me, tgt, s.o.Now().AddDate(0, 0, -7).UnixMilli())
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var state, msg string
		var n int
		var size, sent, here int64
		if rows.Scan(&state, &n, &size, &sent, &msg, &here) != nil {
			return
		}
		switch state {
		case FileWaiting:
			st.Waiting = n
		case FileFailed:
			st.Failed, st.FailedMsg = n, msg
		case FileMissing:
			st.Missing = n
		case FileSent:
			st.Sent, st.SentBytes = n, size
			if sent > 0 {
				st.LastAt = time.UnixMilli(sent)
			}
		}
	}
}

// Query selects files for the app.
type Query struct {
	From, To time.Time
	DeviceID string
	Channel  int
	Kind     string
	Limit    int
}

// Files lists what is on the chosen storage, newest first, of every computer.
func (s *Service) Files(ctx context.Context, q Query) ([]File, error) {
	_, tgt, err := s.dest(s.Config(ctx))
	if err != nil {
		return nil, err
	}
	where, args := []string{"state = ?", "target = ?"}, []any{FileSent, tgt}
	and := func(w string, a ...any) { where, args = append(where, w), append(args, a...) }
	if !q.From.IsZero() {
		and("start_ms >= ?", q.From.UnixMilli())
	}
	if !q.To.IsZero() {
		and("start_ms < ?", q.To.UnixMilli())
	}
	if q.DeviceID != "" {
		and("device_id = ?", q.DeviceID)
	}
	if q.Channel > 0 {
		and("channel = ?", q.Channel)
	}
	if q.Kind != "" {
		and("kind = ?", q.Kind)
	}
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 1000
	}
	l, err := s.query(ctx, `WHERE `+strings.Join(where, " AND ")+` ORDER BY start_ms DESC LIMIT ?`, append(args, q.Limit)...)
	if err != nil {
		return nil, err
	}
	me, err := s.o.Install()
	if err != nil {
		return nil, err
	}
	ids := identities(s.keys())
	for i := range l {
		f := &l[i]
		f.Mine = f.Install == me
		f.Computer, _, _ = cutInstall(strings.SplitN(f.Path, "/", 2)[0])
		f.Locked = f.Encrypted && !named(&File{Path: f.Path}, ids...)
	}
	return l, nil
}

func (s *Service) file(ctx context.Context, id int64) (File, error) {
	l, err := s.query(ctx, `WHERE id = ?`, id)
	if err != nil {
		return File{}, err
	}
	if len(l) == 0 || l[0].State != FileSent {
		return File{}, sql.ErrNoRows
	}
	return l[0], nil
}
