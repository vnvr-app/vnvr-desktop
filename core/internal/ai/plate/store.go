package plate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/color"
	"github.com/vnvr-app/vnvr-desktop/core/internal/picdir"
)

// Plates of finished vehicle tracks are kept in ai_plates (store migration
// 14), one row per track that was looked at, read or not: the unreadable
// rows are what lets a search say "this camera could not read plates"
// instead of nothing. The plate crop and the vehicle picture are files in
// Store.Dir, one folder per UTC day.

// ErrInvalid wraps every query error.
var ErrInvalid = errors.New("invalid plate query")

// Limits.
const (
	MaxChannels  = 64
	MaxRange     = 31 * 24 * time.Hour
	DefaultLimit = 50
	MaxLimit     = 200
	// MaxScan bounds the rows a fuzzy search compares (a busy street
	// camera reads some 10 000 plates a day).
	MaxScan = 300_000
	// KeepDays is how long plates and their pictures are kept (ai-search
	// 30 days, like objects).
	KeepDays = 30
)

// Record is one track's plate.
type Record struct {
	ObjectID    int64 // ai_objects row (0: none)
	DeviceID    string
	Channel     int
	Class       string // "car", "motorcycle", "bus", "truck"
	First, Last time.Time
	Text        string // normalised; "" when unreadable
	Alts        []Alt
	Score       float64
	Confidence  string
	Looks       int
	Color       string // background colour (colour.go); "" unknown
	PlateJPEG   []byte
	VehicleJPEG []byte
	Source      string // "live" (default)
}

// Store keeps plates. Safe for concurrent use.
type Store struct {
	DB *sql.DB
	// Dir keeps the pictures; empty: none are kept.
	Dir string
	// Folders says where else pictures are kept (nil: nowhere).
	Folders *picdir.Folders
	// Now is the clock (tests); nil: time.Now.
	Now func() time.Time

	mu       sync.Mutex
	prunedAt time.Time
	counts   Counts // of the log, as of countsAt
	countsAt time.Time
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Picture bits of ai_plates.images.
const (
	picPlate   = 1
	picVehicle = 2
)

// Add stores one record and returns its id.
func (s *Store) Add(ctx context.Context, r Record) (int64, error) {
	if r.DeviceID == "" || r.Channel < 1 || r.First.IsZero() {
		return 0, fmt.Errorf("%w: record", ErrInvalid)
	}
	switch r.Confidence {
	case High, Medium, Low, Unreadable:
	default:
		return 0, fmt.Errorf("%w: confidence", ErrInvalid)
	}
	r.Text = Normalize(r.Text)
	if r.Text == "" {
		r.Confidence = Unreadable
	}
	if r.Source == "" {
		r.Source = "live"
	}
	if r.Last.Before(r.First) {
		r.Last = r.First
	}
	alts, _ := json.Marshal(r.Alts)
	if len(r.Alts) == 0 {
		alts = []byte("[]")
	}
	var obj any
	if r.ObjectID > 0 {
		obj = r.ObjectID
	}
	if r.Color != "" && !validColor(r.Color) {
		return 0, fmt.Errorf("%w: color", ErrInvalid)
	}
	// Only a plate from a recording is kept from the day it was found.
	var added int64
	if r.Source == "scan" {
		added = s.now().UnixMilli()
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO ai_plates (object_id, device_id, channel, class, first, last, text, alts,
		score, confidence, looks, source, color, added) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		obj, r.DeviceID, r.Channel, r.Class, r.First.UnixMilli(), r.Last.UnixMilli(), r.Text, string(alts),
		r.Score, r.Confidence, r.Looks, r.Source, r.Color, added)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	var pics int
	if s.Dir != "" {
		if len(r.PlateJPEG) > 0 && s.writePic(id, r.First, "p", r.PlateJPEG) == nil {
			pics |= picPlate
		}
		if len(r.VehicleJPEG) > 0 && s.writePic(id, r.First, "v", r.VehicleJPEG) == nil {
			pics |= picVehicle
		}
	}
	if pics != 0 {
		if _, err := s.DB.ExecContext(ctx, `UPDATE ai_plates SET images = ? WHERE id = ?`, pics, id); err != nil {
			return id, err
		}
	}
	s.maybePrune(ctx)
	return id, nil
}

func picRel(id int64, at time.Time, kind string) string {
	return filepath.Join(at.UTC().Format("2006-01-02"), strconv.FormatInt(id, 10)+"-"+kind+".jpg")
}

func (s *Store) writePic(id int64, at time.Time, kind string, b []byte) error {
	return s.Folders.Write(s.Dir, picRel(id, at, kind), b)
}

func (s *Store) readPic(id int64, at time.Time, kind string) []byte {
	b, _ := s.Folders.Read(s.Dir, picRel(id, at, kind))
	return b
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
		_ = s.Prune(ctx, now)
	}
}

// VehicleClass reports whether objects of this class carry a plate. Each one
// is kept with its picture, read or not, to be checked by eye.
func VehicleClass(class string) bool {
	switch class {
	case "car", "motorcycle", "bus", "truck":
		return true
	}
	return false
}

// MaxUnread bounds the vehicles without a readable plate a search returns.
const MaxUnread = 100

// Seen reports whether this vehicle is stored already: read live, or by an
// earlier scan of the same time. Readable plates match on their text within
// 5 s; an unreadable one matches a vehicle of its class within 2 s.
func (s *Store) Seen(ctx context.Context, r Record) (bool, error) {
	text, within, match, arg := Normalize(r.Text), 5*time.Second, "text", ""
	arg = text
	if text == "" {
		within, match, arg = 2*time.Second, "class", r.Class
	}
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_plates WHERE device_id = ? AND channel = ? AND `+match+` = ? AND first BETWEEN ? AND ?`,
		r.DeviceID, r.Channel, arg, r.First.Add(-within).UnixMilli(), r.First.Add(within).UnixMilli()).Scan(&n)
	return n > 0, err
}

// Prune deletes plates both seen and stored more than KeepDays before now,
// their pictures, and the day folders left without a plate.
func (s *Store) Prune(ctx context.Context, now time.Time) error {
	before := now.Add(-KeepDays * 24 * time.Hour)
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM ai_plates WHERE first < ? AND added < ?`, before.UnixMilli(), before.UnixMilli()); err != nil {
		return err
	}
	if s.Dir == "" {
		return nil
	}
	cut := before.UTC().Format("2006-01-02")
	for _, name := range s.Folders.Days(s.Dir) {
		day, err := time.Parse("2006-01-02", name)
		if err != nil || name >= cut {
			continue
		}
		var n int
		if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_plates WHERE first >= ? AND first < ?`,
			day.UnixMilli(), day.Add(24*time.Hour).UnixMilli()).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			s.Folders.Remove(s.Dir, name)
		}
	}
	return nil
}

// Channel names one camera.
type Channel struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
}

// SearchQuery asks for plates first seen between From and To.
type SearchQuery struct {
	Channels []Channel
	From, To time.Time
	Query    Query
	// Confidence is the least confidence kept ("high", "medium", "low");
	// empty: all read plates.
	Confidence string
	// Classes are the user's plate classes (classes.go): each hit gets its
	// class. ClassIDs keeps only plates of these classes ("none": plates
	// in no class); Colors only these background colours.
	Classes  Classes
	ClassIDs []string
	Colors   []string
	Limit    int
}

// validColor reports whether c is a stored plate colour.
func validColor(c string) bool {
	return c == string(color.Unknown) || slices.Contains(PlateColors, color.Name(c))
}

// ClassNone selects the plates that are in no class.
const ClassNone = "none"

func rank(c string) int {
	switch c {
	case High:
		return 3
	case Medium:
		return 2
	case Low:
		return 1
	}
	return 0
}

// Check validates q and fills its defaults.
func (q *SearchQuery) Check() error {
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
	if !q.Query.Check() {
		return fmt.Errorf("%w: plate", ErrInvalid)
	}
	if q.Confidence != "" && rank(q.Confidence) == 0 {
		return fmt.Errorf("%w: confidence", ErrInvalid)
	}
	if len(q.ClassIDs) > MaxClasses+1 || len(q.Colors) > len(PlateColors)+1 {
		return fmt.Errorf("%w: classes or colours", ErrInvalid)
	}
	for _, c := range q.Colors {
		if !validColor(c) {
			return fmt.Errorf("%w: color %q", ErrInvalid, c)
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

// Hit is one plate that matched.
type Hit struct {
	ID         int64     `json:"id"`
	ObjectID   int64     `json:"objectId,omitempty"`
	DeviceID   string    `json:"deviceId"`
	Channel    int       `json:"channel"`
	Class      string    `json:"class"`
	First      time.Time `json:"first"`
	Last       time.Time `json:"last"`
	Plate      string    `json:"plate"`   // normalised
	Display    string    `json:"display"` // "30E-235.10"
	Score      float64   `json:"score"`
	Confidence string    `json:"confidence"`
	Alts       []Alt     `json:"alts,omitempty"`
	Match      Match     `json:"match"`
	// Color is the plate's background colour ("" unknown); ClassID and
	// ClassName its class under the user's plate classes, if any.
	Color     string `json:"color,omitempty"`
	ClassID   string `json:"classId,omitempty"`
	ClassName string `json:"className,omitempty"`
	PlateJPEG []byte `json:"plateJpeg,omitempty"`
	Vehicle   []byte `json:"vehicleJpeg,omitempty"`
}

// Camera readability.
const (
	ReadGood    = "good"    // most vehicles' plates read with high confidence
	ReadPartial = "partial" // some read
	ReadNone    = "none"    // vehicles looked at, plates not readable
	ReadUnknown = "unknown" // too few vehicles to tell
)

// MinLooksToJudge is how many vehicles a camera needs before its
// readability is judged.
const MinLooksToJudge = 10

// Camera is how well one channel read plates in the searched range.
type Camera struct {
	DeviceID    string `json:"deviceId"`
	Channel     int    `json:"channel"`
	Vehicles    int    `json:"vehicles"`    // tracks looked at
	Read        int    `json:"read"`        // with a plate read
	High        int    `json:"high"`        // read with high confidence
	Readability string `json:"readability"` // ReadGood, ReadPartial, ReadNone, ReadUnknown
}

// Readability judges a camera from its counts. Thresholds are a first
// guess, to be tuned on the test set.
func Readability(vehicles, read, high int) string {
	switch {
	case vehicles < MinLooksToJudge:
		return ReadUnknown
	case float64(high)/float64(vehicles) >= 0.5:
		return ReadGood
	case float64(read)/float64(vehicles) >= 0.2:
		return ReadPartial
	}
	return ReadNone
}

// SearchResult answers a search: the best matches first (distance, then
// confidence, then newest), and every channel's readability.
type SearchResult struct {
	// Unread are vehicles of the time whose plate could not be read, newest
	// first (at most MaxUnread of UnreadTotal).
	Unread      []Hit    `json:"unread"`
	UnreadTotal int      `json:"unreadTotal"`
	Results     []Hit    `json:"results"`
	Cameras     []Camera `json:"cameras"`
	Truncated   bool     `json:"truncated,omitempty"` // more rows than MaxScan in range
}

// Search finds plates matching q.
func (s *Store) Search(ctx context.Context, q SearchQuery) (SearchResult, error) {
	if err := q.Check(); err != nil {
		return SearchResult{}, err
	}
	var b strings.Builder
	args := []any{q.From.UnixMilli(), q.To.UnixMilli()}
	b.WriteString(`SELECT id, COALESCE(object_id, 0), device_id, channel, class, first, last, text, alts, score, confidence, images, color
		FROM ai_plates WHERE first >= ? AND first < ? AND (`)
	for i, c := range q.Channels {
		if i > 0 {
			b.WriteString(` OR `)
		}
		b.WriteString(`(device_id = ? AND channel = ?)`)
		args = append(args, c.DeviceID, c.Channel)
	}
	b.WriteString(`) ORDER BY first DESC LIMIT ?`)
	args = append(args, MaxScan+1)
	rows, err := s.DB.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return SearchResult{}, err
	}
	defer rows.Close()
	type camKey struct {
		d string
		c int
	}
	cams := map[camKey]*Camera{}
	for _, c := range q.Channels {
		cams[camKey{c.DeviceID, c.Channel}] = &Camera{DeviceID: c.DeviceID, Channel: c.Channel}
	}
	var res SearchResult
	var hits, unread []Hit
	var images, unreadImages []int
	n := 0
	minRank := rank(q.Confidence)
	if minRank == 0 {
		minRank = 1
	}
	for rows.Next() {
		n++
		if n > MaxScan {
			res.Truncated = true
			break
		}
		var h Hit
		var first, last int64
		var alts string
		var pics int
		if err := rows.Scan(&h.ID, &h.ObjectID, &h.DeviceID, &h.Channel, &h.Class, &first, &last, &h.Plate, &alts,
			&h.Score, &h.Confidence, &pics, &h.Color); err != nil {
			return SearchResult{}, err
		}
		if c := cams[camKey{h.DeviceID, h.Channel}]; c != nil {
			c.Vehicles++
			if h.Plate != "" {
				c.Read++
			}
			if h.Confidence == High {
				c.High++
			}
		}
		_ = json.Unmarshal([]byte(alts), &h.Alts)
		var altTexts []string
		for _, a := range h.Alts {
			altTexts = append(altTexts, a.Text)
		}
		// keep adds a vehicle whose plate was not read to the list to check
		// by eye: no text can rule it out. Colour and plate type still do.
		keep := func() {
			if h.Plate != "" {
				return
			}
			if len(q.Colors) > 0 && !slices.Contains(q.Colors, h.Color) {
				return
			}
			u := h
			if k := q.Classes.Classify(u.Color, ""); k != nil {
				u.ClassID, u.ClassName = k.ID, k.Name
			}
			if len(q.ClassIDs) > 0 {
				id := u.ClassID
				if id == "" {
					id = ClassNone
				}
				if !slices.Contains(q.ClassIDs, id) {
					return
				}
			}
			res.UnreadTotal++
			if len(unread) < MaxUnread {
				u.First, u.Last = time.UnixMilli(first).UTC(), time.UnixMilli(last).UTC()
				unread, unreadImages = append(unread, u), append(unreadImages, pics)
			}
		}
		// An unreadable plate is never a result by its voted text, but its
		// guesses are, as low confidence, when the search is fuzzy.
		if h.Plate == "" && q.Query.Mode != ModeFuzzy {
			keep()
			continue
		}
		m, ok := q.Query.MatchPlate(h.Plate, altTexts)
		if !ok || rank(h.Confidence) < minRank && !(h.Confidence == Unreadable && q.Confidence == "") {
			keep()
			continue
		}
		if len(q.Colors) > 0 && !slices.Contains(q.Colors, h.Color) {
			continue
		}
		if k := q.Classes.Classify(h.Color, h.Plate); k != nil {
			h.ClassID, h.ClassName = k.ID, k.Name
		}
		if len(q.ClassIDs) > 0 {
			id := h.ClassID
			if id == "" {
				id = ClassNone
			}
			if !slices.Contains(q.ClassIDs, id) {
				continue
			}
		}
		h.First, h.Last = time.UnixMilli(first).UTC(), time.UnixMilli(last).UTC()
		h.Display = Display(h.Plate, h.Class == "motorcycle")
		h.Match = m
		hits = append(hits, h)
		images = append(images, pics)
	}
	if err := rows.Err(); err != nil {
		return SearchResult{}, err
	}
	idx := make([]int, len(hits))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		x, y := hits[idx[a]], hits[idx[b]]
		if x.Match.Distance != y.Match.Distance {
			return x.Match.Distance < y.Match.Distance
		}
		if rank(x.Confidence) != rank(y.Confidence) {
			return rank(x.Confidence) > rank(y.Confidence)
		}
		return x.First.After(y.First)
	})
	if len(idx) > q.Limit {
		idx = idx[:q.Limit]
	}
	for _, i := range idx {
		h := hits[i]
		s.readPics(&h, images[i])
		res.Results = append(res.Results, h)
	}
	res.Unread = []Hit{}
	for i, h := range unread {
		s.readPics(&h, unreadImages[i])
		res.Unread = append(res.Unread, h)
	}
	if res.Results == nil {
		res.Results = []Hit{}
	}
	for _, c := range q.Channels {
		cam := cams[camKey{c.DeviceID, c.Channel}]
		cam.Readability = Readability(cam.Vehicles, cam.Read, cam.High)
		res.Cameras = append(res.Cameras, *cam)
	}
	return res, nil
}

// RecentQuery asks for the vehicles stored last, whatever camera saw them.
type RecentQuery struct {
	// Before continues a list: only records older than this id (0: from the
	// newest).
	Before int64
	// ReadOnly leaves out vehicles whose plate could not be read.
	ReadOnly bool
	Classes  Classes
	Limit    int // 1..MaxLimit; 0: DefaultLimit
}

// Recent returns the vehicles read live, newest first, and whether older
// ones follow. Plates found in recordings are left out: they passed long ago.
func (s *Store) Recent(ctx context.Context, q RecentQuery) (hits []Hit, more bool, err error) {
	switch {
	case q.Limit == 0:
		q.Limit = DefaultLimit
	case q.Limit < 0 || q.Limit > MaxLimit || q.Before < 0:
		return nil, false, fmt.Errorf("%w: limit/before", ErrInvalid)
	}
	if q.Before == 0 {
		q.Before = math.MaxInt64
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, COALESCE(object_id, 0), device_id, channel, class, first, last, text, score, confidence, images, color
		FROM ai_plates WHERE id < ? AND source = 'live' AND (text <> '' OR NOT ?) ORDER BY id DESC LIMIT ?`, q.Before, q.ReadOnly, q.Limit+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	hits = []Hit{}
	for rows.Next() {
		if len(hits) == q.Limit {
			more = true
			break
		}
		var h Hit
		var first, last int64
		var pics int
		if err := rows.Scan(&h.ID, &h.ObjectID, &h.DeviceID, &h.Channel, &h.Class, &first, &last, &h.Plate,
			&h.Score, &h.Confidence, &pics, &h.Color); err != nil {
			return nil, false, err
		}
		h.First, h.Last = time.UnixMilli(first).UTC(), time.UnixMilli(last).UTC()
		h.Display = Display(h.Plate, h.Class == "motorcycle")
		h.Match = Match{Mode: ModeAll}
		if k := q.Classes.Classify(h.Color, h.Plate); k != nil {
			h.ClassID, h.ClassName = k.ID, k.Name
		}
		s.readPics(&h, pics)
		hits = append(hits, h)
	}
	return hits, more, rows.Err()
}

// readPics loads a record's pictures; one that was cleared is left out.
func (s *Store) readPics(h *Hit, pics int) {
	if s.Dir == "" {
		return
	}
	if pics&picPlate != 0 {
		h.PlateJPEG = s.readPic(h.ID, h.First, "p")
	}
	if pics&picVehicle != 0 {
		h.Vehicle = s.readPic(h.ID, h.First, "v")
	}
}

// Pictures returns the plate and vehicle pictures of one record (nil when
// none is kept or it was pruned).
func (s *Store) Pictures(ctx context.Context, id int64) (plateJPEG, vehicleJPEG []byte) {
	if s.Dir == "" || id <= 0 {
		return nil, nil
	}
	var first int64
	var images int
	if err := s.DB.QueryRowContext(ctx, `SELECT first, images FROM ai_plates WHERE id = ?`, id).Scan(&first, &images); err != nil {
		return nil, nil
	}
	at := time.UnixMilli(first)
	if images&picPlate != 0 {
		plateJPEG = s.readPic(id, at, "p")
	}
	if images&picVehicle != 0 {
		vehicleJPEG = s.readPic(id, at, "v")
	}
	return plateJPEG, vehicleJPEG
}

// OfObjects returns the plate records of these objects, by object id.
func (s *Store) OfObjects(ctx context.Context, ids []int64, classes Classes) (map[int64]Hit, error) {
	out := map[int64]Hit{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, object_id, device_id, channel, class, first, last, text, score, confidence, images, color
		FROM ai_plates WHERE object_id IN (?`+strings.Repeat(`, ?`, len(ids)-1)+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h Hit
		var first, last int64
		var pics int
		if err := rows.Scan(&h.ID, &h.ObjectID, &h.DeviceID, &h.Channel, &h.Class, &first, &last, &h.Plate,
			&h.Score, &h.Confidence, &pics, &h.Color); err != nil {
			return nil, err
		}
		h.First, h.Last = time.UnixMilli(first).UTC(), time.UnixMilli(last).UTC()
		h.Display = Display(h.Plate, h.Class == "motorcycle")
		h.Match = Match{Mode: ModeAll}
		if k := classes.Classify(h.Color, h.Plate); k != nil {
			h.ClassID, h.ClassName = k.ID, k.Name
		}
		s.readPics(&h, pics)
		out[h.ObjectID] = h
	}
	return out, rows.Err()
}
