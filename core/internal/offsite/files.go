package offsite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"filippo.io/age"

	"github.com/vnvr-app/vnvr-desktop/core/internal/backup/remote"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

var installFolder = regexp.MustCompile(`^(.+)-([0-9a-f]{8})$`)

// cutInstall splits a folder's name into the computer and its mark.
func cutInstall(folder string) (computer, install string, ok bool) {
	m := installFolder.FindStringSubmatch(folder)
	if m == nil {
		return folder, "", false
	}
	return m[1], m[2], true
}

var (
	plainName  = regexp.MustCompile(`^(\d\d-\d\d-\d\d) ([a-z+]+) (\d{1,6})s\.mp4$`)
	sealedName = regexp.MustCompile(`^(\d\d-\d\d-\d\d)-([A-Za-z0-9_-]+)\.mp4\.age$`)
)

// parse reads what a file is from its path.
func parse(p string) (f File, ok bool) {
	parts := strings.Split(p, "/")
	if len(parts) != 4 {
		return f, false
	}
	_, f.Install, ok = cutInstall(parts[0])
	if !ok {
		return f, false
	}
	f.Path, f.State = p, FileSent
	clock, secs := "", 1
	if m := plainName.FindStringSubmatch(parts[3]); m != nil {
		clock, f.Camera, f.Label = m[1], parts[1], strings.ReplaceAll(m[2], "+", ",")
		secs, _ = strconv.Atoi(m[3])
		if f.Kind = KindClip; f.Label == "recording" {
			f.Kind = KindRecording
		}
	} else if m := sealedName.FindStringSubmatch(parts[3]); m != nil && parts[1] == "encrypted" {
		clock, f.Kind, f.Encrypted = m[1], KindClip, true
	} else {
		return f, false
	}
	t, err := time.ParseInLocation("2006-01-02 15-04-05", parts[2]+" "+clock, time.Local)
	if err != nil {
		return f, false
	}
	f.Start, f.End = t, t.Add(seconds(secs))
	return f, true
}

// Scan reads what is on the storage: on a new computer the database does not
// know it. It returns how many files were new here.
func (s *Service) Scan(ctx context.Context) (int, error) {
	o, tgt, err := s.dest(s.Config(ctx))
	if err != nil {
		return 0, err
	}
	rows, err := s.o.DB.QueryContext(ctx, `SELECT path FROM offsite_files WHERE target = ? AND state = ?`, tgt, FileSent)
	if err != nil {
		return 0, err
	}
	known := map[string]bool{}
	for rows.Next() {
		var p string
		if rows.Scan(&p) == nil {
			known[p] = true
		}
	}
	rows.Close()
	var fresh []File
	seen := map[string]bool{}
	started := s.o.Now()
	ids := identities(s.keys())
	err = o.Walk(ctx, "", func(x remote.Object) error {
		seen[x.Path] = true
		if f, ok := parse(x.Path); ok && !known[x.Path] {
			f.RemoteID, f.Size, f.SentAt = x.ID, x.Size, x.Modified
			if f.Encrypted {
				named(&f, ids...)
			}
			fresh = append(fresh, f)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	tx, err := s.o.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	added := 0
	for _, f := range fresh {
		sent := int64(0)
		if !f.SentAt.IsZero() {
			sent = f.SentAt.UnixMilli()
		}
		r, err := tx.ExecContext(ctx, `INSERT INTO offsite_files (install, target, kind, device_id, channel, camera, label, start_ms, end_ms, state, path, remote_id, size, encrypted, sent_ms)
			SELECT ?1, ?2, ?3, '', 0, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13 WHERE NOT EXISTS (SELECT 1 FROM offsite_files WHERE target = ?2 AND path = ?9 AND state = ?8)`,
			f.Install, tgt, f.Kind, f.Camera, f.Label, f.Start.UnixMilli(), f.End.UnixMilli(), FileSent, f.Path, f.RemoteID, f.Size, f.Encrypted, sent)
		if err != nil {
			return 0, err
		}
		if n, _ := r.RowsAffected(); n > 0 {
			added++
		}
	}
	// What the person removed on the storage is no longer listed.
	for p := range known {
		if !seen[p] {
			if _, err := tx.ExecContext(ctx, `DELETE FROM offsite_files WHERE target = ? AND path = ? AND state = ? AND sent_ms < ?`, tgt, p, FileSent, started.UnixMilli()); err != nil {
				return 0, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	s.changed(true)
	return added, nil
}

// viewKeep is how many fetched files stay on this computer for viewing.
const viewKeep = 5

// Fetch downloads a file for viewing and returns its path here.
func (s *Service) Fetch(ctx context.Context, id int64) (string, File, error) {
	s.viewMu.Lock()
	defer s.viewMu.Unlock()
	f, err := s.file(ctx, id)
	if err != nil {
		return "", f, err
	}
	o, tgt, err := s.dest(s.Config(ctx))
	if err != nil {
		return "", f, err
	}
	dir := s.dir("view")
	// A restored database gives numbers this computer used for other files.
	final := filepath.Join(dir, fmt.Sprintf("%d-%s.mp4", id, mark(tgt, f.Path, f.RemoteID, f.Size)))
	if _, err := os.Stat(final); err == nil {
		now := time.Now()
		_ = os.Chtimes(final, now, now)
		return final, f, nil
	}
	var onTarget int
	if err := s.o.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM offsite_files WHERE id = ? AND target = ?`, id, tgt).Scan(&onTarget); err != nil || onTarget == 0 {
		return "", f, errors.Join(err, sql.ErrNoRows)
	}
	var keys []age.Identity
	if f.Encrypted {
		for _, k := range identities(s.keys()) {
			if id, err := age.ParseX25519Identity(k); err == nil {
				keys = append(keys, id)
			}
		}
		if len(keys) == 0 || !named(&File{Path: f.Path}, identities(s.keys())...) {
			return "", f, ErrLocked
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", f, err
	}
	if s.o.DiskFree != nil {
		if free, _, err := s.o.DiskFree(dir); err == nil && free < uint64(f.Size)+1<<30 {
			return "", f, errDiskFull
		}
	}
	s.trimViews(dir, viewKeep-1)
	out, err := os.OpenFile(final+".partial", os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0o600)
	if err != nil {
		return "", f, err
	}
	defer os.Remove(final + ".partial")
	defer out.Close()
	// A line that drops goes on where it was.
	x, at := remote.Object{ID: f.RemoteID, Path: f.Path, Size: f.Size}, int64(0)
	for tries := 0; at < f.Size; tries++ {
		r, err := o.Read(ctx, x, at)
		if err == nil {
			var n int64
			n, err = io.Copy(out, io.LimitReader(r, f.Size-at))
			r.Close()
			if at += n; n > 0 {
				tries = 0
			}
			if err == nil && at < f.Size {
				err = io.ErrUnexpectedEOF
			}
		}
		if err != nil && (tries >= 3 || !remote.Offline(err) || ctx.Err() != nil) {
			return "", f, err
		}
		if err != nil {
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
		}
	}
	if f.Encrypted {
		r, n, err := age.DecryptReaderAt(out, f.Size, keys...)
		if err != nil {
			return "", f, ErrLocked
		}
		plain, err := os.OpenFile(final+".plain", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return "", f, err
		}
		_, err = io.Copy(plain, io.NewSectionReader(r, 0, n))
		if cerr := plain.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(final + ".plain")
			return "", f, err
		}
		return final, f, os.Rename(final+".plain", final)
	}
	if err := out.Close(); err != nil {
		return "", f, err
	}
	return final, f, os.Rename(final+".partial", final)
}

func (s *Service) trimViews(dir string, keep int) {
	l, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type old struct {
		name string
		at   time.Time
	}
	var all []old
	for _, e := range l {
		if i, err := e.Info(); err == nil {
			all = append(all, old{e.Name(), i.ModTime()})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].at.After(all[j].at) })
	for i := keep; i < len(all); i++ {
		os.Remove(filepath.Join(dir, all[i].name))
	}
}

// Delete removes files of this installation from the storage. Files of
// other computers are refused.
func (s *Service) Delete(ctx context.Context, ids []int64) (int, error) {
	o, tgt, err := s.dest(s.Config(ctx))
	if err != nil {
		return 0, err
	}
	me, err := s.o.Install()
	if err != nil {
		return 0, err
	}
	var l []File
	for _, id := range ids {
		got, err := s.query(ctx, `WHERE id = ? AND target = ? AND state = ?`, id, tgt, FileSent)
		if err != nil {
			return 0, err
		}
		for _, f := range got {
			if f.Install != me {
				return 0, ErrNotOurs
			}
			l = append(l, f)
		}
	}
	defer s.changed(true)
	for i, f := range l {
		if err := s.remove(ctx, o, me, f); err != nil {
			return i, err
		}
	}
	return len(l), nil
}

// Estimate is what a setup would use, from what this computer recorded in
// the last week.
type Estimate struct {
	ClipsPerDay    int64 `json:"clipsPerDay"` // bytes
	EverydayPerDay int64 `json:"everydayPerDay"`
	// Total is what stays on the storage once the oldest are removed; 0
	// when nothing is ever removed.
	Total int64 `json:"total"`
	// Mbps is the upload speed needed to keep up, around the clock.
	Mbps float64 `json:"mbps"`
	// Guessed: too little was recorded to measure, so typical numbers are
	// used.
	Guessed bool `json:"guessed"`
	// Cameras is how many are sent, NotRecorded those this computer does
	// not record: nothing can be sent from them.
	Cameras int `json:"cameras"`
	// Removes counts the files on the storage that this setup would delete
	// at once.
	Removes     int           `json:"removes"`
	RemoveBytes int64         `json:"removeBytes"`
	Space       *remote.Space `json:"space,omitempty"`
}

// Typical numbers when nothing was measured: 4 Mbps, half an hour of events
// a day for each camera.
const (
	typicalBytes  = 500_000
	typicalEvents = 30 * time.Minute
)

// Estimate works out what c would use.
func (s *Service) Estimate(ctx context.Context, c Config) (Estimate, error) {
	c.Enabled = false
	if err := c.Check(); err != nil {
		return Estimate{}, err
	}
	var e Estimate
	names, err := s.o.Cameras(ctx)
	if err != nil {
		return e, err
	}
	now := s.o.Now()
	from := now.AddDate(0, 0, -7)
	recs, err := s.o.Store.ListRecordings(ctx, store.RecordingQuery{From: from, To: now})
	if err != nil {
		return e, err
	}
	type sum struct {
		bytes int64
		dur   time.Duration
		sent  int64
		first time.Time
	}
	by := map[Camera]*sum{}
	for _, r := range recs {
		k := Camera{r.DeviceID, r.Channel}
		x := by[k]
		if x == nil {
			x = &sum{first: r.Start}
			by[k] = x
		}
		x.bytes += r.Size
		x.dur += r.End.Sub(r.Start)
		if c.open(r.Start) {
			x.sent += r.Size
		}
	}
	events, err := s.o.Store.ListEvents(ctx, store.EventQuery{From: from, To: now})
	if err != nil {
		return e, err
	}
	hours := 1.0
	if c.Schedule != "" {
		hours = float64(strings.Count(c.Schedule, "c")) / 168
	}
	inEvents := map[Camera]time.Duration{}
	till := map[Camera]time.Time{}
	any := map[Camera]bool{}
	for i := len(events) - 1; i >= 0; i-- { // oldest first
		ev := events[i]
		k := Camera{ev.DeviceID, ev.Channel}
		any[k] = true
		if !has(c.Groups, groups[ev.Kind]) || !c.open(ev.Start) {
			continue
		}
		end := ev.End
		if end.IsZero() || end.Sub(ev.Start) > maxEvent {
			end = ev.Start.Add(min(maxEvent, max(now.Sub(ev.Start), 0)))
		}
		a, b := ev.Start.Add(-before), end.Add(after)
		if a.Before(till[k]) {
			a = till[k]
		}
		if b.After(a) {
			inEvents[k] += b.Sub(a)
			till[k] = b
		}
	}
	for k := range names {
		if !c.wants(k.DeviceID, k.Channel) {
			continue
		}
		e.Cameras++
		x := by[k]
		rate, days := float64(typicalBytes), 1.0
		if x != nil && x.dur > 10*time.Minute {
			rate = float64(x.bytes) / x.dur.Seconds()
			days = min(max(now.Sub(x.first).Hours()/24, 1), 7)
		} else {
			e.Guessed = true
			x = nil
		}
		if len(c.Groups) > 0 {
			d := time.Duration(float64(typicalEvents) * hours)
			if x != nil && any[k] {
				d = time.Duration(float64(inEvents[k]) / days)
			}
			e.ClipsPerDay += int64(rate * d.Seconds())
		}
		if c.Everyday {
			if x != nil {
				e.EverydayPerDay += int64(float64(x.sent) / days)
			} else {
				e.EverydayPerDay += int64(rate * 86400 * hours)
			}
		}
	}
	day := e.ClipsPerDay + e.EverydayPerDay
	e.Mbps = float64(day) * 8 / 86400 / 1e6
	if c.KeepDays > 0 {
		e.Total = day * int64(c.KeepDays)
	}
	if limit := int64(c.MaxGB) * 1_000_000_000; limit > 0 && (e.Total == 0 || e.Total > limit) {
		e.Total = limit
	}
	if o, tgt, err := s.dest(c); err == nil {
		if me, err := s.o.Install(); err == nil {
			l, err := s.expired(ctx, c, me, tgt)
			if err != nil {
				return e, err
			}
			for _, f := range l {
				e.Removes++
				e.RemoveBytes += f.Size
			}
		}
		sctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		if sp, err := o.Space(sctx); err == nil {
			e.Space = &sp
		}
	}
	return e, nil
}

func has(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}
