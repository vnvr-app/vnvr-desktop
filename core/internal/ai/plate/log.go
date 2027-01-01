package plate

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// The plate log: everything kept, of every camera, newest first, narrowed by
// filters. All of it is done in SQL: a busy road keeps hundreds of thousands
// of plates, and the page asks again every few seconds.

// LogQuery filters the log; zero fields do not.
type LogQuery struct {
	Text     string // part of the plate, or a pattern with ? and *
	Near     bool   // also plates close to Text (ModeFuzzy)
	Status   string // LogRead, LogUnread
	DeviceID string
	Channel  int // of DeviceID; 0: all
	Class    string
	From, To time.Time
	// FromTime and ToTime ("HH:MM") keep one part of each day, in Loc.
	FromTime, ToTime string
	List             string // ListYes, ListNo: in the vehicle list
	Group            string // of the vehicle list
	Offset, Limit    int
	Classes          Classes
	Loc              *time.Location // nil: time.Local
}

// Filters of LogQuery.
const (
	LogRead   = "read"
	LogUnread = "unread"
	ListYes   = "yes"
	ListNo    = "no"
)

const (
	// maxNear bounds the different plates a Near search takes.
	maxNear = 500
	// maxDays bounds the days a part of the day is looked for in.
	maxDays     = 370
	countsFresh = 5 * time.Second
)

// LogHit is one vehicle of the log. Listed: its plate, exactly as read, is in
// the vehicle list, under this name and group.
type LogHit struct {
	Hit
	Listed      bool   `json:"listed,omitempty"`
	VehicleName string `json:"vehicleName,omitempty"`
	Group       string `json:"group,omitempty"`
}

// Counts are of everything kept, whatever the filters.
type Counts struct {
	Total  int `json:"total"`
	Today  int `json:"today"`
	Read   int `json:"read"`
	Unread int `json:"unread"`
	Listed int `json:"listed"`
}

// LogPage is one page of the log; Total is how many match the filters.
type LogPage struct {
	Plates []LogHit `json:"plates"`
	Total  int      `json:"total"`
	Counts Counts   `json:"counts"`
}

func clockMinutes(s string) (int, bool) {
	t, err := time.Parse("15:04", s)
	return t.Hour()*60 + t.Minute(), err == nil
}

// Log returns a page of the log.
func (s *Store) Log(ctx context.Context, q LogQuery) (LogPage, error) {
	bad := func(what string) (LogPage, error) { return LogPage{}, fmt.Errorf("%w: %s", ErrInvalid, what) }
	if q.Limit == 0 {
		q.Limit = DefaultLimit
	}
	if q.Loc == nil {
		q.Loc = time.Local
	}
	switch {
	case q.Limit < 0 || q.Limit > MaxLimit || q.Offset < 0:
		return bad("limit/offset")
	case q.Channel < 0 || q.Channel > 0 && q.DeviceID == "":
		return bad("camera")
	case q.Class != "" && !VehicleClass(q.Class):
		return bad("class")
	case len(q.Text) > 64 || len(q.Group) > 400:
		return bad("text")
	case !q.From.IsZero() && !q.To.IsZero() && !q.To.After(q.From):
		return bad("from/to")
	}
	where := []string{"1"}
	var args []any
	and := func(cond string, a ...any) { where, args = append(where, cond), append(args, a...) }

	switch q.Status {
	case "":
	case LogRead:
		and(`p.text <> ''`)
	case LogUnread:
		and(`p.text = ''`)
	default:
		return bad("status")
	}
	switch q.List {
	case "":
	case ListYes:
		and(`p.text IN (SELECT plate FROM ai_vehicles)`)
	case ListNo:
		and(`p.text <> '' AND p.text NOT IN (SELECT plate FROM ai_vehicles)`)
	default:
		return bad("list")
	}
	if q.Group != "" {
		and(`p.text IN (SELECT plate FROM ai_vehicles WHERE grp = ?)`, q.Group)
	}
	if q.DeviceID != "" {
		and(`p.device_id = ?`, q.DeviceID)
		if q.Channel > 0 {
			and(`p.channel = ?`, q.Channel)
		}
	}
	if q.Class != "" {
		and(`p.class = ?`, q.Class)
	}
	if !q.From.IsZero() {
		and(`p.first >= ?`, q.From.UnixMilli())
	}
	if !q.To.IsZero() {
		and(`p.first < ?`, q.To.UnixMilli())
	}
	if q.FromTime != "" || q.ToTime != "" {
		cond, a, err := s.partOfDay(ctx, q)
		if err != nil {
			return LogPage{}, err
		}
		and(cond, a...)
	}
	if strings.TrimSpace(q.Text) != "" {
		cond, a, err := s.textCond(ctx, q)
		if err != nil {
			return LogPage{}, err
		}
		and(cond, a...)
	}

	page := LogPage{Plates: []LogHit{}}
	cond := strings.Join(where, " AND ")
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_plates p WHERE `+cond, args...).Scan(&page.Total); err != nil {
		return LogPage{}, err
	}
	if err := s.logRows(ctx, q, cond, args, &page); err != nil {
		return LogPage{}, err
	}
	var err error
	page.Counts, err = s.logCounts(ctx, q.Loc)
	return page, err
}

func (s *Store) logRows(ctx context.Context, q LogQuery, cond string, args []any, page *LogPage) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT p.id, COALESCE(p.object_id, 0), p.device_id, p.channel, p.class, p.first, p.last, p.text, p.score, p.confidence,
		p.images, p.color, v.id IS NOT NULL, COALESCE(v.name, ''), COALESCE(v.grp, '')
		FROM ai_plates p LEFT JOIN ai_vehicles v ON v.plate = p.text AND p.text <> ''
		WHERE `+cond+` ORDER BY p.first DESC, p.id DESC LIMIT ? OFFSET ?`, append(slices.Clone(args), q.Limit, q.Offset)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var images []int
	for rows.Next() {
		var h LogHit
		var first, last int64
		var pics int
		if err := rows.Scan(&h.ID, &h.ObjectID, &h.DeviceID, &h.Channel, &h.Class, &first, &last, &h.Plate, &h.Score, &h.Confidence,
			&pics, &h.Color, &h.Listed, &h.VehicleName, &h.Group); err != nil {
			return err
		}
		h.First, h.Last = time.UnixMilli(first).UTC(), time.UnixMilli(last).UTC()
		h.Display = Display(h.Plate, h.Class == "motorcycle")
		h.Match = Match{Mode: ModeAll}
		if k := q.Classes.Classify(h.Color, h.Plate); k != nil {
			h.ClassID, h.ClassName = k.ID, k.Name
		}
		page.Plates, images = append(page.Plates, h), append(images, pics)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close() // the database is free while the pictures are read
	for i := range page.Plates {
		s.readPics(&page.Plates[i].Hit, images[i])
	}
	return nil
}

// textCond selects the plates the text asks for.
func (s *Store) textCond(ctx context.Context, q LogQuery) (string, []any, error) {
	if strings.ContainsAny(q.Text, "?*") {
		g := normalizePattern(q.Text)
		if strings.Trim(g, "?*") == "" {
			return "", nil, fmt.Errorf("%w: pattern", ErrInvalid)
		}
		return `p.text GLOB ?`, []any{g}, nil
	}
	text := Normalize(q.Text)
	if text == "" {
		return "", nil, fmt.Errorf("%w: plate", ErrInvalid)
	}
	cond, args := `instr(p.text, ?) > 0`, []any{text}
	near := Query{Text: text, Mode: ModeFuzzy}
	if !q.Near || !near.Check() {
		return cond, args, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT text FROM ai_plates WHERE text <> '' AND length(text) BETWEEN ? AND ?`, len(text)-1, len(text)+1)
	if err != nil {
		return "", nil, err
	}
	defer rows.Close()
	var close []any
	for rows.Next() && len(close) < maxNear {
		var t string
		if err := rows.Scan(&t); err != nil {
			return "", nil, err
		}
		if _, ok := near.MatchText(t); ok {
			close = append(close, t)
		}
	}
	if err := rows.Err(); err != nil || len(close) == 0 {
		return cond, args, err
	}
	return `(` + cond + ` OR p.text IN (?` + strings.Repeat(`, ?`, len(close)-1) + `))`, append(args, close...), nil
}

// partOfDay selects one part of every day of the query. Days are taken one by
// one, so the clock changing for summer time moves nothing.
func (s *Store) partOfDay(ctx context.Context, q LogQuery) (string, []any, error) {
	from, to := 0, 24*60
	ok := true
	if q.FromTime != "" {
		from, ok = clockMinutes(q.FromTime)
	}
	if ok && q.ToTime != "" {
		to, ok = clockMinutes(q.ToTime)
		to++ // the minute named is included
	}
	if !ok {
		return "", nil, fmt.Errorf("%w: time of day", ErrInvalid)
	}
	if to <= from {
		to += 24 * 60
	}
	var oldest, newest int64
	if err := s.DB.QueryRowContext(ctx, `SELECT COALESCE((SELECT first FROM ai_plates ORDER BY first LIMIT 1), 0),
		COALESCE((SELECT first FROM ai_plates ORDER BY first DESC LIMIT 1), 0)`).Scan(&oldest, &newest); err != nil {
		return "", nil, err
	}
	start, end := time.UnixMilli(oldest), time.UnixMilli(newest)
	if q.From.After(start) {
		start = q.From
	}
	if !q.To.IsZero() && q.To.Before(end) {
		end = q.To
	}
	start, end = start.In(q.Loc), end.In(q.Loc)
	at := func(d time.Time, minutes int) int64 {
		return time.Date(d.Year(), d.Month(), d.Day(), 0, minutes, 0, 0, q.Loc).UnixMilli()
	}
	var conds []string
	var args []any
	// From the day before: its part may reach over midnight.
	for d, n := end, 0; !d.Before(start.AddDate(0, 0, -2)) && n < maxDays; d, n = d.AddDate(0, 0, -1), n+1 {
		conds = append(conds, `p.first BETWEEN ? AND ?`)
		args = append(args, at(d, from), at(d, to)-1)
	}
	if len(conds) == 0 {
		return `0`, nil, nil
	}
	return `(` + strings.Join(conds, ` OR `) + `)`, args, nil
}

func (s *Store) logCounts(ctx context.Context, loc *time.Location) (Counts, error) {
	now := s.now()
	s.mu.Lock()
	c, at := s.counts, s.countsAt
	s.mu.Unlock()
	if d := now.Sub(at); !at.IsZero() && d >= 0 && d < countsFresh {
		return c, nil
	}
	y, m, d := now.In(loc).Date()
	c = Counts{}
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(first >= ?), 0), COALESCE(SUM(text <> ''), 0),
		COALESCE(SUM(text <> '' AND text IN (SELECT plate FROM ai_vehicles)), 0) FROM ai_plates`,
		time.Date(y, m, d, 0, 0, 0, 0, loc).UnixMilli()).Scan(&c.Total, &c.Today, &c.Read, &c.Listed)
	if err != nil {
		return c, err
	}
	c.Unread = c.Total - c.Read
	s.mu.Lock()
	s.counts, s.countsAt = c, now
	s.mu.Unlock()
	return c, nil
}
