// Package pictures measures and clears the pictures VNVR keeps by itself:
// events, passing people and vehicles, plates, violations, searches of
// recordings and recognised people. Every other package writes and reads its
// own pictures; this one knows where all of them are.
//
// Clearing removes pictures only. The records they belong to (events, plates
// read, counts, visits) stay, marked as having no picture, so nothing points
// at a file that is gone. The pictures people are recognised by (ai_faces)
// are not in here at all.
package pictures

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/picdir"
)

// Kind is one sort of picture.
type Kind string

const (
	Events     Kind = "events"     // of events, from recorders and from AI
	Objects    Kind = "objects"    // people and vehicles that went past
	Plates     Kind = "plates"     // plates and their vehicles, also shown in the vehicle log
	Violations Kind = "violations" // rule violations
	Scan       Kind = "scan"       // found by searching recordings
	People     Kind = "people"     // recognised people, inside the database
)

// Kinds are all of them, in the order they are shown.
var Kinds = []Kind{Events, Objects, Plates, Violations, Scan, People}

// Ages are the ages (days) a measurement adds up, 0 being every picture.
var Ages = []int{0, 1, 3, 7, 14}

// ErrInvalid: an unknown kind, or no time.
var ErrInvalid = errors.New("invalid pictures request")

// Total is a number of pictures and their bytes.
type Total struct {
	Count int64 `json:"count"`
	Bytes int64 `json:"bytes"`
}

func (t *Total) add(bytes int64) { t.Count++; t.Bytes += bytes }

// Age is what is older than Days and may be cleared.
type Age struct {
	Days int `json:"days"`
	Total
}

// Usage is what one kind takes.
type Usage struct {
	Kind Kind `json:"kind"`
	Total
	// Kept is the part clearing leaves alone: confirmed violations, and
	// faces that wait for the user's answer.
	Kept Total `json:"kept"`
	Ages []Age `json:"ages"`
}

// Result is what a clearing did. Failed pictures could not be deleted; they
// are still measured, and clearing again tries them again.
type Result struct {
	Total
	Failed int64 `json:"failed"`
}

// Store finds the pictures. An empty folder has none.
type Store struct {
	DB *sql.DB
	// EventDir and the others are the folders the kinds are kept in.
	EventDir, ObjectDir, PlateDir, ViolationDir, ScanDir string
	// Folders says where else they are kept (nil: nowhere). A folder that
	// does not answer is left out: its pictures are neither measured nor
	// cleared.
	Folders *picdir.Folders
}

// Valid reports whether k is a kind.
func Valid(k Kind) bool {
	for _, x := range Kinds {
		if x == k {
			return true
		}
	}
	return false
}

func (s *Store) dir(k Kind) string {
	switch k {
	case Events:
		return s.EventDir
	case Objects:
		return s.ObjectDir
	case Plates:
		return s.PlateDir
	case Violations:
		return s.ViolationDir
	case Scan:
		return s.ScanDir
	}
	return ""
}

// file is one picture on disk. Its age is that of the file: the moment the
// picture was taken, or found when a recording was searched.
type file struct {
	path  string
	id    int64
	plate bool // the plate's own picture, not its vehicle's
	size  int64
	at    time.Time
}

// parse reads the record a file belongs to from its name: <id>.jpg, and for
// plates <id>-p.jpg and <id>-v.jpg. Anything else is not a picture of ours.
func parse(k Kind, name string) (id int64, plate, ok bool) {
	base, ok := strings.CutSuffix(name, ".jpg")
	if !ok {
		return 0, false, false
	}
	if k == Plates {
		var v bool
		if base, plate = strings.CutSuffix(base, "-p"); !plate {
			if base, v = strings.CutSuffix(base, "-v"); !v {
				return 0, false, false
			}
		}
	}
	id, err := strconv.ParseInt(base, 10, 64)
	return id, plate, err == nil && id > 0
}

// walk calls f for every picture file of k.
func (s *Store) walk(ctx context.Context, k Kind, f func(file) error) error {
	for _, root := range s.Folders.All(s.dir(k)) {
		if err := walk(ctx, root, k, f); err != nil {
			return err
		}
	}
	return nil
}

func walk(ctx context.Context, root string, k Kind, f func(file) error) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || !d.Type().IsRegular() {
			return nil // gone meanwhile, or not ours
		}
		id, plate, ok := parse(k, d.Name())
		if !ok {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		return f(file{path: p, id: id, plate: plate, size: fi.Size(), at: fi.ModTime()})
	})
}

// Measure adds up every kind. Ages count back from now, and leave out what
// was made after it.
func (s *Store) Measure(ctx context.Context, now time.Time) ([]Usage, error) {
	out := make([]Usage, 0, len(Kinds))
	for _, k := range Kinds {
		u := Usage{Kind: k}
		for _, d := range Ages {
			u.Ages = append(u.Ages, Age{Days: d})
		}
		add := func(size int64, at time.Time, kept bool) {
			u.Total.add(size)
			if kept {
				u.Kept.add(size)
				return
			}
			for i, a := range u.Ages {
				if at.Before(Before(now, a.Days)) {
					u.Ages[i].Total.add(size)
				}
			}
		}
		var err error
		if k == People {
			err = s.measurePeople(ctx, add)
		} else {
			var confirmed map[int64]bool
			if k == Violations {
				if confirmed, err = s.confirmed(ctx, nil); err != nil {
					return nil, err
				}
			}
			err = s.walk(ctx, k, func(f file) error {
				add(f.size, f.at, confirmed[f.id])
				return nil
			})
		}
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}

// Before is the moment pictures must be older than to be more than days old.
func Before(now time.Time, days int) time.Time {
	return now.Add(-time.Duration(days) * 24 * time.Hour)
}

// waiting is the status of a sighting the user has not answered yet
// (people.Review): the answer needs the face.
const waiting = "review"

func (s *Store) measurePeople(ctx context.Context, add func(int64, time.Time, bool)) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT LENGTH(picture), at, status = ? FROM ai_person_seen WHERE picture IS NOT NULL`, waiting)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var size, at int64
		var kept bool
		if err := rows.Scan(&size, &at, &kept); err != nil {
			return err
		}
		add(size, time.UnixMilli(at), kept)
	}
	return rows.Err()
}

// confirmed returns the violations the user confirmed: evidence. ids limits
// it to some; nil means all.
func (s *Store) confirmed(ctx context.Context, ids []int64) (map[int64]bool, error) {
	q, args := `SELECT id FROM ai_violations WHERE status = 'confirmed'`, []any(nil)
	if ids != nil {
		q += ` AND ` + in(len(ids))
		args = anys(ids)
	}
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func in(n int) string { return `id IN (?` + strings.Repeat(`, ?`, n-1) + `)` }

func anys(ids []int64) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}

// batch is how many pictures are cleared between two looks at the database,
// which everything else shares.
const batch = 200

// Clear deletes the pictures of kinds made before the given time. progress
// (optional) is told of each batch. What was done is returned with the error.
func (s *Store) Clear(ctx context.Context, kinds []Kind, before time.Time, progress func(Result)) (Result, error) {
	var res Result
	if len(kinds) == 0 || before.IsZero() {
		return res, ErrInvalid
	}
	for _, k := range kinds {
		if !Valid(k) {
			return res, ErrInvalid
		}
	}
	tell := func() {
		if progress != nil {
			progress(res)
		}
	}
	for _, k := range kinds {
		if k == People {
			if err := s.clearPeople(ctx, before, &res, tell); err != nil {
				return res, err
			}
			continue
		}
		var list []file
		flush := func() error {
			if len(list) == 0 {
				return nil
			}
			err := s.remove(ctx, k, list, &res)
			list = list[:0]
			tell()
			return err
		}
		err := s.walk(ctx, k, func(f file) error {
			if !f.at.Before(before) {
				return nil
			}
			if list = append(list, f); len(list) >= batch {
				return flush()
			}
			return nil
		})
		if err == nil {
			err = flush()
		}
		if err != nil {
			return res, err
		}
		s.removeEmptyDays(k, time.Now())
	}
	return res, nil
}

// remove takes the pictures off their records first and deletes the files
// after: stopped in between, a file is left over, never a record that
// promises a picture.
func (s *Store) remove(ctx context.Context, k Kind, list []file, res *Result) error {
	if k == Violations {
		ids := make([]int64, len(list))
		for i, f := range list {
			ids[i] = f.id
		}
		keep, err := s.confirmed(ctx, ids)
		if err != nil {
			return err
		}
		rest := list[:0]
		for _, f := range list {
			if !keep[f.id] {
				rest = append(rest, f)
			}
		}
		if list = rest; len(list) == 0 {
			return nil
		}
	}
	var ids, plates []int64
	for _, f := range list {
		if f.plate {
			plates = append(plates, f.id)
		} else {
			ids = append(ids, f.id)
		}
	}
	if len(ids) > 0 {
		var q string
		switch k {
		case Events:
			q = `UPDATE events SET snapshot = 0 WHERE `
		case Objects:
			q = `UPDATE ai_objects SET thumb = 0 WHERE `
		case Plates:
			q = `UPDATE ai_plates SET images = images & ~2 WHERE `
		case Violations:
			q = `UPDATE ai_violations SET pictures = pictures & ~1 WHERE `
		case Scan:
			q = `UPDATE ai_appearances SET picture = 0 WHERE `
		}
		if _, err := s.DB.ExecContext(ctx, q+in(len(ids)), anys(ids)...); err != nil {
			return err
		}
	}
	if len(plates) > 0 {
		if _, err := s.DB.ExecContext(ctx, `UPDATE ai_plates SET images = images & ~1 WHERE `+in(len(plates)), anys(plates)...); err != nil {
			return err
		}
	}
	for _, f := range list {
		switch err := os.Remove(f.path); {
		case err == nil:
			res.add(f.size)
		case !errors.Is(err, fs.ErrNotExist):
			res.Failed++
		}
	}
	return nil
}

func (s *Store) clearPeople(ctx context.Context, before time.Time, res *Result, tell func()) error {
	const which = `picture IS NOT NULL AND status != ? AND at < ?`
	for {
		var ids []int64
		var bytes int64
		rows, err := s.DB.QueryContext(ctx, `SELECT id, LENGTH(picture) FROM ai_person_seen WHERE `+which+` LIMIT ?`, waiting, before.UnixMilli(), batch)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id, size int64
			if err = rows.Scan(&id, &size); err != nil {
				break
			}
			ids, bytes = append(ids, id), bytes+size
		}
		rows.Close()
		if err == nil {
			err = rows.Err()
		}
		if err != nil || len(ids) == 0 {
			return err
		}
		if _, err := s.DB.ExecContext(ctx, `UPDATE ai_person_seen SET picture = NULL WHERE `+in(len(ids)), anys(ids)...); err != nil {
			return err
		}
		res.Count += int64(len(ids))
		res.Bytes += bytes
		tell()
	}
}

// removeEmptyDays drops the day folders (20060102 or 2006-01-02) nothing is
// left in. The last days stay: a picture may be on its way into them.
func (s *Store) removeEmptyDays(k Kind, now time.Time) {
	if k != Objects && k != Plates {
		return
	}
	for _, root := range s.Folders.All(s.dir(k)) {
		removeEmptyDays(root, now)
	}
}

func removeEmptyDays(root string, now time.Time) {
	days, _ := os.ReadDir(root)
	cut := now.UTC().Add(-48 * time.Hour).Format("20060102")
	for _, d := range days {
		day := strings.ReplaceAll(d.Name(), "-", "")
		if _, err := time.Parse("20060102", day); err != nil || !d.IsDir() || day >= cut {
			continue
		}
		_ = os.Remove(filepath.Join(root, d.Name())) // refused unless empty
	}
}
