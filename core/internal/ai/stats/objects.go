package stats

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/color"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
)

// Listing objects (ai.objects.list): newest first,
// filtered by camera, time, class, colour, direction and confidence, each
// with its thumb.

// Page sizes of List.
const (
	DefaultLimit = 50
	MaxLimit     = 100
	maxFilter    = 16
)

// ObjectQuery asks for objects first seen between From and To.
type ObjectQuery struct {
	Channels []Channel
	From, To time.Time
	// Kinds ("person", "vehicle", "object") and Classes ("car",
	// "motorbike", ...) keep only these; empty: all.
	Kinds   []string
	Classes []string
	// Colors keeps objects whose Color (a vehicle's body, a person's upper
	// clothes) is one of these; Colors2 those whose Color2 (lower clothes)
	// is. Both set: both must match.
	Colors  []string
	Colors2 []string
	// ExactColor turns off the near colours of Colors: by default a
	// vehicle whose colour is often mistaken for a wanted one (white and
	// silver, color.Near) is kept too, with Near set.
	ExactColor bool
	// Dirs keeps these directions ("in", "out", "pass").
	Dirs []string
	// Confidence is the least confidence kept: "high", "medium" or "low"
	// (also keeps objects with no confidence); empty: all.
	Confidence string
	// Cursor continues a listing (ObjectPage.Next).
	Cursor string
	Limit  int
}

// ListedObject is one object of a page.
type ListedObject struct {
	ID         int64     `json:"id"`
	DeviceID   string    `json:"deviceId"`
	Channel    int       `json:"channel"`
	Kind       string    `json:"kind"`
	Class      string    `json:"class"`
	First      time.Time `json:"first"`
	Last       time.Time `json:"last"`
	Dir        string    `json:"dir"`
	Score      float32   `json:"score"`
	Color      string    `json:"color,omitempty"`
	Color2     string    `json:"color2,omitempty"`
	Confidence string    `json:"confidence,omitempty"`
	Thumb      []byte    `json:"thumb,omitempty"` // JPEG
	// Near: kept for a near colour of the search (white for silver, or
	// the other way round), not the colour asked for.
	Near bool `json:"near,omitempty"`
}

// ObjectPage is one page; Next continues it ("" at the end).
type ObjectPage struct {
	Objects []ListedObject `json:"objects"`
	Next    string         `json:"next,omitempty"`
}

// Check validates q and fills its defaults.
func (q *ObjectQuery) Check() error {
	cq := Query{Channels: q.Channels, From: q.From, To: q.To}
	if err := cq.Check(); err != nil {
		return err
	}
	if q.To.Sub(q.From) > (ObjectDays+1)*24*time.Hour {
		return fmt.Errorf("%w: from/to", ErrInvalid)
	}
	for _, l := range [][]string{q.Kinds, q.Classes, q.Colors, q.Colors2, q.Dirs} {
		if len(l) > maxFilter {
			return fmt.Errorf("%w: filter", ErrInvalid)
		}
	}
	for _, c := range append(append([]string{}, q.Colors...), q.Colors2...) {
		if !color.Valid(c) {
			return fmt.Errorf("%w: color %q", ErrInvalid, c)
		}
	}
	for _, d := range q.Dirs {
		if d != proto.DirIn && d != proto.DirOut && d != proto.DirPass {
			return fmt.Errorf("%w: dir", ErrInvalid)
		}
	}
	if q.Confidence != "" && color.Rank(q.Confidence) == 0 {
		return fmt.Errorf("%w: confidence", ErrInvalid)
	}
	if q.Cursor != "" {
		if _, _, err := parseCursor(q.Cursor); err != nil {
			return err
		}
	}
	switch {
	case q.Limit == 0:
		q.Limit = DefaultLimit
	case q.Limit < 0 || q.Limit > MaxLimit:
		return fmt.Errorf("%w: limit", ErrInvalid)
	}
	return nil
}

func parseCursor(c string) (int64, int64, error) {
	a, b, ok := strings.Cut(c, ".")
	t, err1 := strconv.ParseInt(a, 10, 64)
	id, err2 := strconv.ParseInt(b, 10, 64)
	if !ok || err1 != nil || err2 != nil {
		return 0, 0, fmt.Errorf("%w: cursor", ErrInvalid)
	}
	return t, id, nil
}

// nearColors are the near colours of q.Colors not already asked for.
func (q *ObjectQuery) nearColors() []string {
	if q.ExactColor {
		return nil
	}
	var out []string
	for _, c := range q.Colors {
		for _, n := range color.Near(color.Name(c)) {
			if !slices.Contains(q.Colors, string(n)) && !slices.Contains(out, string(n)) {
				out = append(out, string(n))
			}
		}
	}
	return out
}

// in appends "AND col IN (?, ...)" for a non-empty list.
func in(b *strings.Builder, args []any, col string, vals []string, norm func(string) string) []any {
	if len(vals) == 0 {
		return args
	}
	b.WriteString(` AND ` + col + ` IN (?` + strings.Repeat(`, ?`, len(vals)-1) + `)`)
	for _, v := range vals {
		if norm != nil {
			v = norm(v)
		}
		args = append(args, v)
	}
	return args
}

// List returns one page of objects, newest first.
func (s *Store) List(ctx context.Context, q ObjectQuery) (ObjectPage, error) {
	if err := q.Check(); err != nil {
		return ObjectPage{}, err
	}
	var b strings.Builder
	args := []any{q.From.UnixMilli(), q.To.UnixMilli()}
	b.WriteString(`SELECT id, device_id, channel, kind, class, first, last, dir, score, color, color2, confidence, thumb
		FROM ai_objects WHERE first >= ? AND first < ? AND (`)
	for i, c := range q.Channels {
		if i > 0 {
			b.WriteString(` OR `)
		}
		b.WriteString(`(device_id = ? AND channel = ?)`)
		args = append(args, c.DeviceID, c.Channel)
	}
	b.WriteString(`)`)
	args = in(&b, args, "kind", q.Kinds, nil)
	args = in(&b, args, "class", q.Classes, normClass)
	near := q.nearColors()
	if len(near) == 0 {
		args = in(&b, args, "color", q.Colors, nil)
	} else {
		b.WriteString(` AND (color IN (?` + strings.Repeat(`, ?`, len(q.Colors)-1) + `) OR (kind = 'vehicle' AND color IN (?` + strings.Repeat(`, ?`, len(near)-1) + `)))`)
		for _, c := range q.Colors {
			args = append(args, c)
		}
		for _, c := range near {
			args = append(args, c)
		}
	}
	args = in(&b, args, "color2", q.Colors2, nil)
	args = in(&b, args, "dir", q.Dirs, nil)
	switch q.Confidence {
	case color.High:
		b.WriteString(` AND confidence = 'high'`)
	case color.Medium:
		b.WriteString(` AND confidence IN ('high', 'medium')`)
	}
	if q.Cursor != "" {
		t, id, _ := parseCursor(q.Cursor)
		b.WriteString(` AND (first < ? OR (first = ? AND id < ?))`)
		args = append(args, t, t, id)
	}
	b.WriteString(` ORDER BY first DESC, id DESC LIMIT ?`)
	args = append(args, q.Limit+1)
	rows, err := s.DB.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return ObjectPage{}, err
	}
	defer rows.Close()
	page := ObjectPage{Objects: []ListedObject{}}
	var thumbs []bool
	for rows.Next() {
		var o ListedObject
		var first, last int64
		var thumb bool
		if err := rows.Scan(&o.ID, &o.DeviceID, &o.Channel, &o.Kind, &o.Class, &first, &last, &o.Dir, &o.Score,
			&o.Color, &o.Color2, &o.Confidence, &thumb); err != nil {
			return ObjectPage{}, err
		}
		o.First, o.Last = time.UnixMilli(first).UTC(), time.UnixMilli(last).UTC()
		o.Near = len(near) > 0 && !slices.Contains(q.Colors, o.Color)
		page.Objects = append(page.Objects, o)
		thumbs = append(thumbs, thumb)
	}
	if err := rows.Err(); err != nil {
		return ObjectPage{}, err
	}
	if len(page.Objects) > q.Limit {
		page.Objects, thumbs = page.Objects[:q.Limit], thumbs[:q.Limit]
		o := page.Objects[q.Limit-1]
		page.Next = fmt.Sprintf("%d.%d", o.First.UnixMilli(), o.ID)
	}
	for i := range page.Objects {
		if thumbs[i] {
			page.Objects[i].Thumb = s.readThumb(page.Objects[i].ID, page.Objects[i].First)
		}
	}
	return page, nil
}

// Thumbs live in ThumbDir/<UTC day>/<id>.jpg: a whole day is pruned at once.
func (s *Store) thumbPath(id int64, first time.Time) string {
	return filepath.Join(s.ThumbDir, first.UTC().Format("20060102"), fmt.Sprintf("%d.jpg", id))
}

func (s *Store) writeThumb(id int64, first time.Time, b []byte) error {
	p := s.thumbPath(id, first)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o600)
}

func (s *Store) readThumb(id int64, first time.Time) []byte {
	if s.ThumbDir == "" {
		return nil
	}
	b, err := os.ReadFile(s.thumbPath(id, first))
	if err != nil {
		return nil
	}
	return b
}

// pruneThumbs removes the day folders before the day of before.
func (s *Store) pruneThumbs(before time.Time) {
	if s.ThumbDir == "" {
		return
	}
	keep := before.UTC().Format("20060102")
	ents, err := os.ReadDir(s.ThumbDir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if n := e.Name(); e.IsDir() && len(n) == 8 && n < keep {
			if _, err := strconv.Atoi(n); err == nil {
				_ = os.RemoveAll(filepath.Join(s.ThumbDir, n))
			}
		}
	}
}
