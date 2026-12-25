package scan

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// The tables are created by store migration 11. Times are Unix ms.

func ms(t time.Time) int64 { return t.UnixMilli() }
func at(v int64) time.Time { return time.UnixMilli(v).UTC() }

type db struct{ *sql.DB }

func (d db) coverage(ctx context.Context, ch Channel, from, to time.Time, plates bool) ([]Range, error) {
	rows, err := d.QueryContext(ctx, `SELECT start, end FROM ai_coverage
		WHERE device_id = ? AND channel = ? AND start < ? AND end > ? AND plates = ? ORDER BY start`,
		ch.DeviceID, ch.Channel, ms(to), ms(from), plates)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Range
	for rows.Next() {
		var s, e int64
		if err := rows.Scan(&s, &e); err != nil {
			return nil, err
		}
		out = append(out, Range{at(s), at(e)})
	}
	return Merge(Clip(out, from, to), 0), rows.Err()
}

func (d db) addCoverage(ctx context.Context, ch Channel, r Range, plates bool) error {
	if !r.End.After(r.Start) {
		return nil
	}
	_, err := d.ExecContext(ctx, `INSERT INTO ai_coverage (device_id, channel, start, end, plates) VALUES (?, ?, ?, ?, ?)`,
		ch.DeviceID, ch.Channel, ms(r.Start), ms(r.End), plates)
	return err
}

const appearanceCols = `id, device_id, channel, kind, class, start, end, max_count, score, picture, source`

func scanAppearance(sc interface{ Scan(...any) error }) (Appearance, error) {
	var a Appearance
	var s, e int64
	var pic int
	err := sc.Scan(&a.ID, &a.DeviceID, &a.Channel, &a.Kind, &a.Class, &s, &e, &a.MaxCount, &a.Score, &pic, &a.Source)
	a.Start, a.End, a.Picture = at(s), at(e), pic != 0
	return a, err
}

func (d db) appearances(ctx context.Context, ch Channel, from, to time.Time, kinds []string, limit int) ([]Appearance, error) {
	q := `SELECT ` + appearanceCols + ` FROM ai_appearances
		WHERE device_id = ? AND channel = ? AND start < ? AND end >= ?`
	args := []any{ch.DeviceID, ch.Channel, ms(to), ms(from)}
	if len(kinds) > 0 {
		q += ` AND kind IN (?` + strings.Repeat(`, ?`, len(kinds)-1) + `)`
		for _, k := range kinds {
			args = append(args, k)
		}
	}
	q += ` ORDER BY start LIMIT ?`
	args = append(args, limit)
	rows, err := d.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Appearance{}
	for rows.Next() {
		a, err := scanAppearance(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (d db) appearance(ctx context.Context, id int64) (Appearance, error) {
	a, err := scanAppearance(d.QueryRowContext(ctx, `SELECT `+appearanceCols+` FROM ai_appearances WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	return a, err
}

func (d db) addAppearance(ctx context.Context, a Appearance) (int64, error) {
	res, err := d.ExecContext(ctx, `INSERT INTO ai_appearances (device_id, channel, kind, class, start, end, max_count, score, picture, source)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.DeviceID, a.Channel, a.Kind, a.Class, ms(a.Start), ms(a.End), a.MaxCount, a.Score, a.Picture, a.Source)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (d db) setPicture(ctx context.Context, id int64) error {
	_, err := d.ExecContext(ctx, `UPDATE ai_appearances SET picture = 1 WHERE id = ?`, id)
	return err
}

// ---- jobs ----

func (d db) addJob(ctx context.Context, j *job) error {
	params, _ := json.Marshal(j.query)
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO ai_jobs (id, params, state, created_at) VALUES (?, ?, ?, ?)`,
		j.id, string(params), j.state, ms(j.created)); err != nil {
		return err
	}
	for _, c := range j.chunks {
		if _, err := tx.ExecContext(ctx, `INSERT INTO ai_job_chunks
			(job_id, idx, device_id, channel, start, end, video_start, source, ref, priority, state)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			j.id, c.idx, c.ch.DeviceID, c.ch.Channel, ms(c.Start), ms(c.End), ms(c.VideoStart), c.Source, c.Ref, c.priority, c.state); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (d db) setJob(ctx context.Context, j *job) error {
	var ended int64
	if !j.ended.IsZero() {
		ended = ms(j.ended)
	}
	_, err := d.ExecContext(ctx, `UPDATE ai_jobs SET state = ?, error = ?, ended_at = ? WHERE id = ?`, j.state, j.err, ended, j.id)
	return err
}

func (d db) setChunk(ctx context.Context, jobID string, c *chunk) error {
	_, err := d.ExecContext(ctx, `UPDATE ai_job_chunks SET state = ?, found = ?, error = ? WHERE job_id = ? AND idx = ?`,
		c.state, c.found, c.err, jobID, c.idx)
	return err
}

// loadJobs returns the jobs that were running (their running chunks go
// back to pending) and the finished ones since keep.
func (d db) loadJobs(ctx context.Context, since time.Time) ([]*job, error) {
	if _, err := d.ExecContext(ctx, `UPDATE ai_job_chunks SET state = 'pending' WHERE state = 'running'`); err != nil {
		return nil, err
	}
	rows, err := d.QueryContext(ctx, `SELECT id, params, state, error, created_at, ended_at FROM ai_jobs
		WHERE state = 'running' OR ended_at >= ? ORDER BY created_at`, ms(since))
	if err != nil {
		return nil, err
	}
	var jobs []*job
	for rows.Next() {
		j := &job{}
		var params string
		var created, ended int64
		if err := rows.Scan(&j.id, &params, &j.state, &j.err, &created, &ended); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal([]byte(params), &j.query)
		j.created = at(created)
		if ended > 0 {
			j.ended = at(ended)
		}
		jobs = append(jobs, j)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, j := range jobs {
		crows, err := d.QueryContext(ctx, `SELECT idx, device_id, channel, start, end, video_start, source, ref, priority, state, found, error
			FROM ai_job_chunks WHERE job_id = ? ORDER BY idx`, j.id)
		if err != nil {
			return nil, err
		}
		for crows.Next() {
			c := &chunk{}
			var s, e, vs int64
			if err := crows.Scan(&c.idx, &c.ch.DeviceID, &c.ch.Channel, &s, &e, &vs, &c.Source, &c.Ref, &c.priority, &c.state, &c.found, &c.err); err != nil {
				crows.Close()
				return nil, err
			}
			c.Start, c.End, c.VideoStart = at(s), at(e), at(vs)
			c.Plates = j.query.Plates
			j.chunks = append(j.chunks, c)
		}
		crows.Close()
	}
	return jobs, nil
}

// prune removes what is older than before and finished jobs older than
// jobsBefore; it returns the ids of the appearances removed (pictures).
func (d db) prune(ctx context.Context, before, jobsBefore time.Time) ([]int64, error) {
	rows, err := d.QueryContext(ctx, `SELECT id FROM ai_appearances WHERE end < ? AND picture = 1`, ms(before))
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, q := range []struct {
		sql string
		arg int64
	}{
		{`DELETE FROM ai_appearances WHERE end < ?`, ms(before)},
		{`DELETE FROM ai_coverage WHERE end < ?`, ms(before)},
		{`DELETE FROM ai_jobs WHERE state != 'running' AND ended_at < ?`, ms(jobsBefore)},
	} {
		if _, err := d.ExecContext(ctx, q.sql, q.arg); err != nil {
			return ids, err
		}
	}
	return ids, nil
}
