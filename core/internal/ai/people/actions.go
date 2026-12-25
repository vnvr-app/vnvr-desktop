package people

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Actions is what happens when a person is recognised for sure. Nothing by
// default.
type Actions struct {
	// Notice shows it in VNVR's notification centre (the bell).
	Notice bool `json:"notice"`
	// Message sends it to every provider that is on (Telegram, Zalo,
	// webhook), with the face when Picture is set.
	Message bool `json:"message"`
	Picture bool `json:"picture"`
	// GapMin is how long to stay quiet about this person after telling.
	GapMin int `json:"gapMin"`
}

// Gaps the user can choose, in minutes; DefaultGap is preselected.
var Gaps = []int{10, 30, 60, 240, 720}

// DefaultGap minutes.
const DefaultGap = 30

func readActions(s string) Actions {
	a := Actions{Picture: true, GapMin: DefaultGap}
	if s != "" {
		_ = json.Unmarshal([]byte(s), &a)
	}
	if !slices.Contains(Gaps, a.GapMin) {
		a.GapMin = DefaultGap
	}
	return a
}

// SetActions stores what to do for a person.
func (s *Store) SetActions(ctx context.Context, id string, a Actions) error {
	if !slices.Contains(Gaps, a.GapMin) {
		return ErrInvalid
	}
	b, _ := json.Marshal(a)
	return one(s.DB.ExecContext(ctx, `UPDATE ai_people SET actions = ? WHERE id = ?`, string(b), id))
}

// Tell returns what to do about a person seen now, and remembers that it is
// done; ok is false when nothing is asked for or it is too soon.
func (s *Store) Tell(ctx context.Context, id string, now time.Time) (a Actions, ok bool, err error) {
	var act string
	var told int64
	if err := s.DB.QueryRowContext(ctx, `SELECT actions, told FROM ai_people WHERE id = ?`, id).Scan(&act, &told); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrNotFound
		}
		return a, false, err
	}
	a = readActions(act)
	if !a.Notice && !a.Message {
		return a, false, nil
	}
	// A clock set back must not silence it for long: only the past counts.
	if since := now.Sub(time.UnixMilli(told)); since >= 0 && since < time.Duration(a.GapMin)*time.Minute {
		return a, false, nil
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE ai_people SET told = ? WHERE id = ?`, now.UnixMilli(), id)
	return a, err == nil, err
}

// slack is how far a face may be outside its event's times.
const slack = 3 * time.Second

// Link ties a person to the AI person event going on where and when they
// were seen, and returns the event (0: none, e.g. the camera's cooldown).
func (s *Store) Link(ctx context.Context, personID, deviceID string, channel int, at time.Time) (int64, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM events WHERE device_id = ? AND channel = ? AND kind = ? AND source = ?
		AND start_ms <= ? AND (end_ms = 0 OR end_ms >= ?) ORDER BY start_ms DESC LIMIT 1`,
		deviceID, channel, string(model.EventPerson), model.SourceAI, at.Add(slack).UnixMilli(), at.Add(-slack).UnixMilli()).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO ai_event_people (event_id, person_id) VALUES (?, ?)`, id, personID)
	return id, err
}

// Fill adds the recognised people to AI person events.
func (s *Store) Fill(ctx context.Context, es []model.Event) error {
	at := map[int64]int{}
	var args []any
	for i, e := range es {
		if e.Kind == model.EventPerson && e.Source == model.SourceAI && e.ID > 0 {
			at[e.ID] = i
			args = append(args, e.ID)
		}
	}
	for len(args) > 0 {
		n := min(len(args), 500)
		rows, err := s.DB.QueryContext(ctx, `SELECT l.event_id, p.id, p.name FROM ai_event_people l JOIN ai_people p ON p.id = l.person_id
			WHERE l.event_id IN (?`+strings.Repeat(", ?", n-1)+`) ORDER BY p.name`, args[:n]...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			var p model.PersonRef
			if err := rows.Scan(&id, &p.ID, &p.Name); err != nil {
				rows.Close()
				return err
			}
			es[at[id]].People = append(es[at[id]].People, p)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		args = args[n:]
	}
	return nil
}
