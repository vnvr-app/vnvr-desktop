// Package stats keeps the objects vnvr-ai reports (one per person or vehicle
// that went past a camera) and the hourly counts the overview shows. The tables are created by store
// migration 12.
package stats

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/picdir"
)

// ErrInvalid wraps every query error.
var ErrInvalid = errors.New("invalid stats query")

// Limits of a query.
const (
	MaxChannels = 64
	MaxRange    = 400 * 24 * time.Hour
	// ObjectDays is how long objects are kept (30 days);
	// CountDays how long the hourly counts are.
	ObjectDays = 30
	CountDays  = 400
)

// Buckets of a query.
const (
	BucketHour = "hour"
	BucketDay  = "day"
)

// Object is one person or vehicle that went past a channel.
type Object struct {
	DeviceID  string
	Channel   int
	Kind      string // "person", "vehicle", "object"
	Class     string // "person", "car", "motorbike", ...
	First     time.Time
	Last      time.Time
	Dir       string // proto.DirIn, DirOut, DirPass
	Score     float32
	Crossings []proto.Crossing
	Source    string // "live" (default)
	// Color and Color2 (a person's lower clothes) are package ai/color
	// names, Confidence "high", "medium" or "low"; empty when not known.
	// Thumb is a small JPEG of the object, kept in Store.ThumbDir.
	Color, Color2, Confidence string
	Thumb                     []byte
	// NotCounted keeps the object (for search) out of the counts: counting
	// is switched off.
	NotCounted bool
}

// FromMessage turns a sidecar "object" line into an Object.
func FromMessage(deviceID string, channel int, m proto.Message) Object {
	return Object{DeviceID: deviceID, Channel: channel, Kind: m.Kind, Class: m.Class, First: m.Start, Last: m.End,
		Dir: m.Dir, Score: m.Score, Crossings: m.Crossings,
		Color: m.Color, Color2: m.Color2, Confidence: m.Confidence, Thumb: m.JPEG}
}

// Channel names one camera.
type Channel struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
}

// Query asks for counts between From and To (hours that start in it).
type Query struct {
	Channels []Channel
	From, To time.Time
	// Bucket is BucketHour or BucketDay (default hour).
	Bucket string
	// UTCOffsetMin places day buckets on the viewer's midnight (420 for
	// Vietnam). Hour buckets ignore it.
	UTCOffsetMin int
	// Classes keeps only these classes ("motorcycle" = "motorbike"); empty:
	// all.
	Classes []string
}

// Counts are the objects of one class in one direction each.
type Counts struct {
	In   int `json:"in"`
	Out  int `json:"out"`
	Pass int `json:"pass"`
}

// Total is in + out + pass.
func (c Counts) Total() int { return c.In + c.Out + c.Pass }

func (c *Counts) add(dir string, n int) {
	switch dir {
	case proto.DirIn:
		c.In += n
	case proto.DirOut:
		c.Out += n
	default:
		c.Pass += n
	}
}

// Point is one bucket of one class.
type Point struct {
	T     time.Time `json:"t"` // the bucket's start
	Class string    `json:"class"`
	Counts
}

// Result answers a Query. Series is sorted by time, then class; buckets with
// nothing are left out.
type Result struct {
	Series []Point           `json:"series"`
	Totals map[string]Counts `json:"totals"` // by class
	// Adjust is what was corrected by hand between From and To, by group
	// (GroupVehicle, GroupPerson). Series and Totals do not include it.
	Adjust map[string]Counts `json:"adjust,omitempty"`
}

// Store reads and writes the tables. Safe for concurrent use.
type Store struct {
	DB *sql.DB
	// Now is the clock (tests); nil: time.Now.
	Now func() time.Time
	// ThumbDir keeps the objects' thumbs, one folder per UTC day; empty:
	// thumbs are not kept.
	ThumbDir string
	// Folders says where else pictures are kept (nil: nowhere).
	Folders *picdir.Folders

	mu       sync.Mutex
	prunedAt time.Time
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// normClass maps the two names of a motorbike to one.
func normClass(c string) string {
	if c == "motorcycle" {
		return "motorbike"
	}
	return c
}

// countedAt is the hour an object counts in: when it crossed its last line,
// or when it was first seen.
func countedAt(o Object) time.Time {
	t := o.First
	for _, c := range o.Crossings {
		if c.Dir == o.Dir && !c.At.IsZero() {
			t = c.At
		}
	}
	return t
}

// Record stores one object, its crossings and its count, and now and then
// prunes old rows. It returns the object's id.
func (s *Store) Record(ctx context.Context, o Object) (int64, error) {
	if o.DeviceID == "" || o.Channel < 1 || o.Class == "" {
		return 0, fmt.Errorf("%w: object", ErrInvalid)
	}
	switch o.Dir {
	case proto.DirIn, proto.DirOut, proto.DirPass:
	default:
		o.Dir = proto.DirPass
	}
	if o.Source == "" {
		o.Source = "live"
	}
	if o.Last.Before(o.First) {
		o.Last = o.First
	}
	class := normClass(o.Class)
	thumb := len(o.Thumb) > 0 && s.ThumbDir != ""
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO ai_objects (device_id, channel, kind, class, first, last, dir, score,
		color, color2, confidence, thumb, source) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		o.DeviceID, o.Channel, o.Kind, class, o.First.UnixMilli(), o.Last.UnixMilli(), o.Dir, o.Score,
		o.Color, o.Color2, o.Confidence, thumb, o.Source)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if o.NotCounted {
		o.Crossings = nil
	}
	for _, c := range o.Crossings {
		if _, err := tx.ExecContext(ctx, `INSERT INTO ai_crossings (object_id, line_id, dir, at) VALUES (?, ?, ?, ?)`,
			id, c.Line, c.Dir, c.At.UnixMilli()); err != nil {
			return 0, err
		}
	}
	hour := countedAt(o).Truncate(time.Hour).Unix()
	if !o.NotCounted {
		if _, err := tx.ExecContext(ctx, `INSERT INTO ai_counts (device_id, channel, hour_utc, class, dir, n) VALUES (?, ?, ?, ?, ?, 1)
			ON CONFLICT (device_id, channel, hour_utc, class, dir) DO UPDATE SET n = n + 1`,
			o.DeviceID, o.Channel, hour, class, o.Dir); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if thumb {
		if err := s.writeThumb(id, o.First, o.Thumb); err != nil {
			_, _ = s.DB.ExecContext(ctx, `UPDATE ai_objects SET thumb = 0 WHERE id = ?`, id)
		}
	}
	s.maybePrune(ctx)
	return id, nil
}

// maybePrune runs Prune at most once an hour.
func (s *Store) maybePrune(ctx context.Context) {
	now := s.now()
	s.mu.Lock()
	due := now.Sub(s.prunedAt) >= time.Hour
	if due {
		s.prunedAt = now
	}
	s.mu.Unlock()
	if due {
		_ = s.Prune(ctx, now)
	}
}

// Prune deletes objects older than ObjectDays and counts older than
// CountDays before now.
func (s *Store) Prune(ctx context.Context, now time.Time) error {
	objBefore := now.Add(-ObjectDays * 24 * time.Hour).UnixMilli()
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM ai_objects WHERE first < ?`, objBefore); err != nil {
		return err
	}
	s.pruneThumbs(now.Add(-ObjectDays * 24 * time.Hour))
	cntBefore := now.Add(-CountDays * 24 * time.Hour).Unix()
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM ai_counts WHERE hour_utc < ?`, cntBefore); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM ai_count_adjust WHERE at < ?`, cntBefore)
	return err
}

// Check validates q and fills its defaults.
func (q *Query) Check() error {
	if len(q.Channels) == 0 || len(q.Channels) > MaxChannels {
		return fmt.Errorf("%w: 1 to %d channels", ErrInvalid, MaxChannels)
	}
	for _, c := range q.Channels {
		if c.DeviceID == "" || c.Channel < 1 {
			return fmt.Errorf("%w: channel", ErrInvalid)
		}
	}
	if q.From.IsZero() || !q.To.After(q.From) || q.To.Sub(q.From) > MaxRange {
		return fmt.Errorf("%w: from/to", ErrInvalid)
	}
	switch q.Bucket {
	case "":
		q.Bucket = BucketHour
	case BucketHour, BucketDay:
	default:
		return fmt.Errorf("%w: bucket", ErrInvalid)
	}
	if q.UTCOffsetMin < -14*60 || q.UTCOffsetMin > 14*60 {
		return fmt.Errorf("%w: utcOffsetMin", ErrInvalid)
	}
	if len(q.Classes) > 32 {
		return fmt.Errorf("%w: classes", ErrInvalid)
	}
	return nil
}

// Stats adds up the counts of q.
func (s *Store) Stats(ctx context.Context, q Query) (Result, error) {
	if err := q.Check(); err != nil {
		return Result{}, err
	}
	var b strings.Builder
	args := []any{}
	b.WriteString(`SELECT hour_utc, class, dir, SUM(n) FROM ai_counts WHERE hour_utc >= ? AND hour_utc < ? AND (`)
	args = append(args, q.From.Truncate(time.Hour).Unix(), q.To.Unix())
	for i, c := range q.Channels {
		if i > 0 {
			b.WriteString(` OR `)
		}
		b.WriteString(`(device_id = ? AND channel = ?)`)
		args = append(args, c.DeviceID, c.Channel)
	}
	b.WriteString(`)`)
	if len(q.Classes) > 0 {
		b.WriteString(` AND class IN (?` + strings.Repeat(`, ?`, len(q.Classes)-1) + `)`)
		for _, c := range q.Classes {
			args = append(args, normClass(c))
		}
	}
	b.WriteString(` GROUP BY hour_utc, class, dir`)
	rows, err := s.DB.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return Result{}, err
	}
	defer rows.Close()
	type key struct {
		t     int64
		class string
	}
	buckets := map[key]*Counts{}
	res := Result{Series: []Point{}, Totals: map[string]Counts{}}
	off := int64(q.UTCOffsetMin) * 60
	for rows.Next() {
		var hour int64
		var class, dir string
		var n int
		if err := rows.Scan(&hour, &class, &dir, &n); err != nil {
			return Result{}, err
		}
		t := hour
		if q.Bucket == BucketDay {
			t = floorDiv(hour+off, 86400)*86400 - off
		}
		k := key{t, class}
		c := buckets[k]
		if c == nil {
			c = &Counts{}
			buckets[k] = c
		}
		c.add(dir, n)
		tot := res.Totals[class]
		tot.add(dir, n)
		res.Totals[class] = tot
	}
	if err := rows.Err(); err != nil {
		return Result{}, err
	}
	for k, c := range buckets {
		res.Series = append(res.Series, Point{T: time.Unix(k.t, 0).UTC(), Class: k.class, Counts: *c})
	}
	rows.Close()
	if res.Adjust, err = s.adjustments(ctx, q.Channels, q.From.Truncate(time.Hour), q.To, q.Classes); err != nil {
		return Result{}, err
	}
	sort.Slice(res.Series, func(i, j int) bool {
		a, b := res.Series[i], res.Series[j]
		if !a.T.Equal(b.T) {
			return a.T.Before(b.T)
		}
		return a.Class < b.Class
	})
	return res, nil
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}
