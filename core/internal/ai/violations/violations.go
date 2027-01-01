// Package violations keeps what AI rules found:
// one ai_violations row per violation (store migration 13), its picture in
// a folder, and the review (confirm or dismiss) a person gives it.
//
// Every violation is also an event of kind "violation" (made by the AI
// manager), so the events page, the Playback timeline and alert rules see it
// without knowing about this package.
package violations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/picdir"
)

// Review states.
const (
	StatusNew       = "new"
	StatusConfirmed = "confirmed"
	StatusDismissed = "dismissed"
)

// Pictures bits.
const (
	PicScene  = 1 << iota // the whole frame at the violation
	PicBefore             // line crossings: before (later)
	PicAfter              // line crossings: after (later)
	PicPlate              // the plate, when read (A3, later)
)

// Limits.
const (
	// Days is how long a violation that is not confirmed is kept, like AI
	// events. Confirmed ones stay until deleted.
	Days = 30
	// MaxList is the most rows one list returns.
	MaxList = 200
	// MaxNote bounds a review note.
	MaxNote = 500
)

// ErrInvalid wraps every validation error; ErrNotFound is a missing id.
var (
	ErrInvalid  = errors.New("invalid violation query")
	ErrNotFound = errors.New("violation not found")
)

// Violation is one row.
type Violation struct {
	ID       int64  `json:"id"`
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
	EventID  int64  `json:"eventId,omitempty"`
	ObjectID int64  `json:"objectId,omitempty"`
	RuleID   string `json:"ruleId"`
	RuleType string `json:"ruleType"`
	RuleName string `json:"ruleName,omitempty"`
	Class    string `json:"class,omitempty"`
	// Start is when the condition began, At when it became a violation.
	Start time.Time `json:"start"`
	At    time.Time `json:"at"`
	Zone  string    `json:"zone,omitempty"`
	// Detail is the rule's measurements ({"seconds": 75}, {"dir": "in"});
	// "box" is the object's box, normalised, for an outline on the picture.
	Detail     map[string]any `json:"detail"`
	Pictures   int            `json:"pictures"`
	Status     string         `json:"status"`
	ReviewedBy string         `json:"reviewedBy,omitempty"`
	ReviewedAt time.Time      `json:"reviewedAt,omitzero"`
	Note       string         `json:"note,omitempty"`
	key        uint64
}

// FromMessage turns a sidecar "violation" line into a Violation.
func FromMessage(deviceID string, channel int, m proto.Message) Violation {
	d := map[string]any{}
	for k, v := range m.Detail {
		d[k] = v
	}
	if len(m.Box) == 4 {
		d["box"] = m.Box
	}
	return Violation{DeviceID: deviceID, Channel: channel, RuleID: m.Rule, RuleType: m.RuleType, RuleName: m.RuleName,
		Class: m.Class, Start: m.Start, At: m.At, Zone: m.Zone, Detail: d, key: m.Key}
}

// Channel names one camera.
type Channel struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
}

// Query selects violations, newest first. Empty fields select everything.
type Query struct {
	Channels []Channel
	From, To time.Time
	Status   string   // one of the states, or ""
	Types    []string // rule types
	// Before (an id) pages: only rows older than it.
	Before int64
	Limit  int
}

// Store reads and writes the table and the pictures. Safe for concurrent
// use.
type Store struct {
	DB *sql.DB
	// Dir keeps one picture per violation (<id>.jpg); empty: none.
	Dir string
	// Folders says where else pictures are kept (nil: nowhere).
	Folders *picdir.Folders
	// Now is the clock (tests); nil: time.Now.
	Now func() time.Time

	mu       sync.Mutex
	prunedAt time.Time
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Record stores v with its picture (a JPEG, may be nil) and returns its id.
func (s *Store) Record(ctx context.Context, v Violation, jpeg []byte) (int64, error) {
	if v.DeviceID == "" || v.Channel < 1 || v.RuleID == "" || v.RuleType == "" || v.At.IsZero() {
		return 0, fmt.Errorf("%w: violation", ErrInvalid)
	}
	if v.Start.IsZero() || v.Start.After(v.At) {
		v.Start = v.At
	}
	detail, _ := json.Marshal(v.Detail)
	if v.Detail == nil {
		detail = []byte("{}")
	}
	var ev any
	if v.EventID > 0 {
		ev = v.EventID
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO ai_violations (device_id, channel, event_id, track_key, rule_id, rule_type, rule_name,
		class, start, at, zone_id, detail_json) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		v.DeviceID, v.Channel, ev, int64(v.key), v.RuleID, v.RuleType, v.RuleName, v.Class, v.Start.UnixMilli(), v.At.UnixMilli(), v.Zone, string(detail))
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if s.savePicture(id, jpeg) {
		_, _ = s.DB.ExecContext(ctx, `UPDATE ai_violations SET pictures = pictures | ? WHERE id = ?`, PicScene, id)
	}
	s.maybePrune(ctx)
	return id, nil
}

func pictureName(id int64) string { return fmt.Sprintf("%d.jpg", id) }

func (s *Store) savePicture(id int64, jpg []byte) bool {
	if s.Dir == "" || len(jpg) < 3 || jpg[0] != 0xFF || jpg[1] != 0xD8 {
		return false
	}
	return s.Folders.Write(s.Dir, pictureName(id), jpg) == nil
}

// Picture returns the whole-frame picture of a violation.
func (s *Store) Picture(ctx context.Context, id int64) ([]byte, error) {
	v, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if v.Pictures&PicScene == 0 || s.Dir == "" {
		return nil, ErrNotFound
	}
	b, err := s.Folders.Read(s.Dir, pictureName(id))
	if err != nil {
		return nil, ErrNotFound
	}
	return b, nil
}

// LinkObject points the violations of a finished track at its object row
// (the track key alone is not unique: it restarts with every sidecar
// session, so the times must match too).
func (s *Store) LinkObject(ctx context.Context, deviceID string, channel int, key uint64, first, last time.Time, objectID int64) error {
	if key == 0 {
		return nil
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE ai_violations SET object_id = ? WHERE device_id = ? AND channel = ? AND track_key = ?
		AND object_id IS NULL AND at >= ? AND at <= ?`,
		objectID, deviceID, channel, int64(key), first.Add(-time.Second).UnixMilli(), last.Add(time.Second).UnixMilli())
	return err
}

const columns = `id, device_id, channel, COALESCE(event_id, 0), COALESCE(object_id, 0), rule_id, rule_type, rule_name, class,
	start, at, zone_id, detail_json, pictures, status, reviewed_by, reviewed_at, note`

func scan(r interface{ Scan(...any) error }) (Violation, error) {
	var v Violation
	var start, at, reviewed int64
	var detail string
	err := r.Scan(&v.ID, &v.DeviceID, &v.Channel, &v.EventID, &v.ObjectID, &v.RuleID, &v.RuleType, &v.RuleName, &v.Class,
		&start, &at, &v.Zone, &detail, &v.Pictures, &v.Status, &v.ReviewedBy, &reviewed, &v.Note)
	if err != nil {
		return v, err
	}
	v.Start, v.At = time.UnixMilli(start).UTC(), time.UnixMilli(at).UTC()
	if reviewed > 0 {
		v.ReviewedAt = time.UnixMilli(reviewed).UTC()
	}
	if json.Unmarshal([]byte(detail), &v.Detail) != nil || v.Detail == nil {
		v.Detail = map[string]any{}
	}
	return v, nil
}

// Get returns one violation.
func (s *Store) Get(ctx context.Context, id int64) (Violation, error) {
	v, err := scan(s.DB.QueryRowContext(ctx, `SELECT `+columns+` FROM ai_violations WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	return v, err
}

// Check validates q and fills its defaults.
func (q *Query) Check() error {
	if len(q.Channels) > 64 || len(q.Types) > 32 {
		return fmt.Errorf("%w: too many channels or types", ErrInvalid)
	}
	for _, c := range q.Channels {
		if c.DeviceID == "" || c.Channel < 1 {
			return fmt.Errorf("%w: channel", ErrInvalid)
		}
	}
	switch q.Status {
	case "", StatusNew, StatusConfirmed, StatusDismissed:
	default:
		return fmt.Errorf("%w: status", ErrInvalid)
	}
	if !q.From.IsZero() && !q.To.IsZero() && !q.To.After(q.From) {
		return fmt.Errorf("%w: from/to", ErrInvalid)
	}
	if q.Limit <= 0 || q.Limit > MaxList {
		q.Limit = MaxList
	}
	return nil
}

// List returns the violations of q, newest first, and how many of them in
// all (ignoring Before and Limit) are still to review.
func (s *Store) List(ctx context.Context, q Query) (list []Violation, unreviewed int, err error) {
	if err := q.Check(); err != nil {
		return nil, 0, err
	}
	var where []string
	var args []any
	if len(q.Channels) > 0 {
		var or []string
		for _, c := range q.Channels {
			or = append(or, `(device_id = ? AND channel = ?)`)
			args = append(args, c.DeviceID, c.Channel)
		}
		where = append(where, `(`+strings.Join(or, ` OR `)+`)`)
	}
	if !q.From.IsZero() {
		where, args = append(where, `at >= ?`), append(args, q.From.UnixMilli())
	}
	if !q.To.IsZero() {
		where, args = append(where, `at < ?`), append(args, q.To.UnixMilli())
	}
	if len(q.Types) > 0 {
		where = append(where, `rule_type IN (?`+strings.Repeat(`, ?`, len(q.Types)-1)+`)`)
		for _, t := range q.Types {
			args = append(args, t)
		}
	}
	base := `1 = 1`
	if len(where) > 0 {
		base = strings.Join(where, ` AND `)
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_violations WHERE `+base+` AND status = 'new'`, args...).Scan(&unreviewed); err != nil {
		return nil, 0, err
	}
	if q.Status != "" {
		base, args = base+` AND status = ?`, append(args, q.Status)
	}
	if q.Before > 0 {
		base, args = base+` AND id < ?`, append(args, q.Before)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+columns+` FROM ai_violations WHERE `+base+` ORDER BY at DESC, id DESC LIMIT ?`,
		append(args, q.Limit)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	list = []Violation{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, 0, err
		}
		list = append(list, v)
	}
	return list, unreviewed, rows.Err()
}

// Review sets a violation's status (new puts it back to review) and note;
// by says who (the local user or a paired device's name).
func (s *Store) Review(ctx context.Context, id int64, status, note, by string) (Violation, error) {
	switch status {
	case StatusNew, StatusConfirmed, StatusDismissed:
	default:
		return Violation{}, fmt.Errorf("%w: status", ErrInvalid)
	}
	if len([]rune(note)) > MaxNote {
		return Violation{}, fmt.Errorf("%w: note", ErrInvalid)
	}
	var at int64
	if status != StatusNew {
		at = s.now().UnixMilli()
	} else {
		by = ""
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE ai_violations SET status = ?, note = ?, reviewed_by = ?, reviewed_at = ? WHERE id = ?`,
		status, note, by, at, id)
	if err != nil {
		return Violation{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Violation{}, ErrNotFound
	}
	return s.Get(ctx, id)
}

func (s *Store) maybePrune(ctx context.Context) {
	now := s.now()
	s.mu.Lock()
	due := now.Sub(s.prunedAt) >= time.Hour
	if due {
		s.prunedAt = now
	}
	s.mu.Unlock()
	if due {
		_, _ = s.Prune(ctx, now)
	}
}

// Prune deletes violations older than Days that are not confirmed, with
// their pictures, and returns how many.
func (s *Store) Prune(ctx context.Context, now time.Time) (int, error) {
	before := now.Add(-Days * 24 * time.Hour).UnixMilli()
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM ai_violations WHERE at < ? AND status != 'confirmed'`, before)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM ai_violations WHERE at < ? AND status != 'confirmed'`, before); err != nil {
		return 0, err
	}
	if s.Dir != "" {
		for _, id := range ids {
			s.Folders.Remove(s.Dir, pictureName(id))
		}
	}
	return len(ids), nil
}

// OfObjects returns the violations of these objects, by object id.
func (s *Store) OfObjects(ctx context.Context, ids []int64) (map[int64][]Violation, error) {
	out := map[int64][]Violation{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+columns+` FROM ai_violations WHERE object_id IN (?`+
		strings.Repeat(`, ?`, len(ids)-1)+`) ORDER BY at`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out[v.ObjectID] = append(out[v.ObjectID], v)
	}
	return out, rows.Err()
}
