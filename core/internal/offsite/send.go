package offsite

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"

	"filippo.io/age"

	"github.com/vnvr-app/vnvr-desktop/core/internal/backup/remote"
	"github.com/vnvr-app/vnvr-desktop/core/internal/clipfile"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

const (
	// maxTries is how often one file may be refused before it is given up
	// (until the person asks to try again). Failures of the line do not
	// count.
	maxTries = 6
	// keepFree of this computer's disk is never used for encrypting.
	keepFree = 5 << 30
)

// stallAfter without a byte sent the upload is started again. A variable for
// tests.
var stallAfter = 6 * time.Minute

var (
	errStalled  = errors.New("the upload stopped moving")
	errDiskFull = errors.New("not enough free space on this computer to encrypt")
	errBadCopy  = errors.New("the uploaded file is missing or incomplete")
)

// localError is a file of this computer that cannot be read or written. It
// says nothing about the line or the storage: the next file may go.
type localError struct{ error }

func (e localError) Unwrap() error { return e.error }

// sentFile is on the storage.
type sentFile struct {
	File
	target string
}

func seconds(n int) time.Duration { return time.Duration(n) * time.Second }

// lane sends the files of one kind, one at a time. Clips have a lane of
// their own, so that an hour of recordings never holds up an alert.
func (s *Service) lane(ctx context.Context, kind string) {
	adopted := ""
	for ctx.Err() == nil {
		s.mu.Lock()
		work, wctx, until, state := s.work, s.wctx, s.block.until, s.block.state
		s.mu.Unlock()
		wait := time.Minute
		switch c := s.Config(ctx); {
		case !c.Enabled, c.Encrypt && !s.HasPassword():
			wait = time.Hour
		case state != "" && until.IsZero():
			wait = time.Hour
		case state != "" && s.o.Now().Before(until):
			wait = min(until.Sub(s.o.Now()), time.Hour)
		default:
			o, tgt, err := s.dest(c)
			if err != nil {
				wait = time.Hour // until a connection is made
				break
			}
			s.mu.Lock()
			done, again := s.unsaved[kind]
			s.mu.Unlock()
			if again {
				if !s.saveSent(context.WithoutCancel(ctx), done) {
					continue // blocked for a while
				}
			}
			me, err := s.o.Install()
			if err == nil && adopted != tgt {
				if err = s.adopt(ctx, me, tgt); err == nil {
					adopted = tgt
				}
			}
			var f *File
			if err == nil {
				f, err = s.next(ctx, me, tgt, kind)
			}
			if err != nil {
				s.log.Warn("offsite: queue", "err", err)
				break
			}
			if f != nil {
				stop := context.AfterFunc(ctx, s.cancelWork)
				s.sendOne(wctx, c, o, me, tgt, *f)
				stop()
				continue
			}
		}
		select {
		case <-ctx.Done():
		case <-work:
		case <-time.After(wait):
		}
	}
}

func (s *Service) cancelWork() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancel()
}

// sendOne sends a file and writes down how it went.
func (s *Service) sendOne(ctx context.Context, c Config, o remote.Objects, me, tgt string, f File) {
	err := s.send(ctx, c, o, me, tgt, &f)
	s.mu.Lock()
	delete(s.sending, f.Kind)
	s.mu.Unlock()
	bg := context.WithoutCancel(ctx)
	if err == nil && !s.saveSent(bg, sentFile{f, tgt}) {
		return
	}
	if ctx.Err() != nil {
		return // the setup changed, or the program ends: the file waits
	}
	now := s.o.Now()
	if err == nil {
		s.setBlock(func(b *blocked) { *b = blocked{} })
		if err := s.cleanup(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("offsite: remove old files", "err", err)
		}
		s.readSpace(ctx, o, false)
		s.changed(true)
		return
	}
	if errors.Is(err, clipfile.ErrEmpty) || errors.Is(err, clipfile.ErrFormat) || errors.Is(err, os.ErrNotExist) {
		// The recorder may be a little behind, or its network folder away.
		state, retry := FileWaiting, now.Add(time.Minute<<min(3*f.Tries, 9))
		if f.Tries >= 3 || f.Tries >= 1 && !errors.Is(err, os.ErrNotExist) {
			state, retry = FileMissing, time.Time{}
		}
		s.log.Info("offsite: no video to send", "kind", f.Kind, "try", f.Tries+1, "start", f.Start, "err", err)
		if state == FileMissing {
			s.clearResume(f.ID)
		}
		s.failed(bg, f, state, "", retry)
		s.changed(true)
		return
	}
	s.log.Warn("offsite: upload", "kind", f.Kind, "err", err)
	msg := err.Error()
	var busy *remote.BusyError
	var local localError
	switch {
	case errors.As(err, &local):
		s.refuse(bg, f, msg, now)
	case errors.Is(err, remote.ErrReconnect):
		s.setBlock(func(b *blocked) { *b = blocked{state: StateReconnect, err: msg} })
	case errors.Is(err, remote.ErrLogin):
		// A server that lost its user list for a while answers the same.
		s.setBlock(func(b *blocked) { *b = blocked{state: StateReconnect, err: msg, until: now.Add(time.Hour)} })
	case errors.Is(err, remote.ErrFull):
		// Old files past their time may be all that is needed.
		if cerr := s.cleanup(ctx); cerr != nil && ctx.Err() == nil {
			s.log.Warn("offsite: remove old files", "err", cerr)
		}
		s.readSpace(ctx, o, true)
		s.setBlock(func(b *blocked) { *b = blocked{state: StateFull, err: msg, until: now.Add(30 * time.Minute)} })
	case errors.As(err, &busy):
		s.setBlock(func(b *blocked) { b.again(now, max(busy.After, 30*time.Second), msg) })
	case remote.Offline(err), errors.Is(err, errStalled), errors.Is(err, errDiskFull):
		s.setBlock(func(b *blocked) { b.again(now, 0, msg) })
	default:
		s.refuse(bg, f, msg, now)
		s.setBlock(func(b *blocked) { b.again(now, 0, msg) })
	}
	s.changed(true)
}

// refuse counts a try of f, and gives it up after the last one.
func (s *Service) refuse(ctx context.Context, f File, msg string, now time.Time) {
	state, retry := FileWaiting, now.Add(time.Minute<<min(f.Tries, 6))
	if f.Tries+1 >= maxTries {
		state, retry = FileFailed, time.Time{}
		s.clearResume(f.ID)
	}
	s.failed(ctx, f, state, msg, retry)
}

// failed writes down a failure. When even that fails, everything waits: the
// same file would come up again at once.
func (s *Service) failed(ctx context.Context, f File, state, msg string, retry time.Time) {
	if err := s.markFailed(ctx, f, state, msg, retry); err != nil {
		s.log.Warn("offsite: save", "err", err)
		s.setBlock(func(b *blocked) { b.again(s.o.Now(), 0, err.Error()) })
	}
}

// saveSent writes down that a file is on the storage. Until that works
// nothing more is sent: the file would go again and again.
func (s *Service) saveSent(ctx context.Context, f sentFile) bool {
	err := s.markSent(ctx, f.File, f.target)
	s.mu.Lock()
	if err == nil {
		delete(s.unsaved, f.Kind)
	} else {
		s.unsaved[f.Kind] = f
	}
	s.mu.Unlock()
	if err != nil {
		s.log.Warn("offsite: save", "err", err)
		s.setBlock(func(b *blocked) { b.again(s.o.Now(), 0, err.Error()) })
		s.changed(true)
	}
	return err == nil
}

func (s *Service) setBlock(change func(*blocked)) {
	s.mu.Lock()
	change(&s.block)
	s.mu.Unlock()
}

// again waits longer after every failure in a row, up to 15 minutes.
func (b *blocked) again(now time.Time, atLeast time.Duration, msg string) {
	b.times++
	wait := min(10*time.Second<<min(b.times-1, 10), 15*time.Minute)
	b.state, b.err, b.until = StateRetry, msg, now.Add(max(wait, atLeast))
}

// resume is an upload that may go on.
type resume struct {
	Target string `json:"target"`
	Path   string `json:"path"`
	Mark   string `json:"mark"` // of the file, and of the key it is encrypted to
	Size   int64  `json:"size"`
	State  string `json:"state"`
}

func (s *Service) resumes() map[string]resume {
	m := map[string]resume{}
	if b, err := s.o.Vault.Get(vaultResume); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func (s *Service) setResume(id int64, r *resume) {
	s.resumeMu.Lock()
	defer s.resumeMu.Unlock()
	m := s.resumes()
	k := strconv.FormatInt(id, 10)
	if _, ok := m[k]; !ok && r == nil {
		return
	}
	delete(m, k)
	if r != nil {
		m[k] = *r
	}
	b, _ := json.Marshal(m)
	if err := s.o.Vault.Put(vaultResume, b); err != nil {
		s.log.Warn("offsite: save upload state", "err", err)
	}
}

func (s *Service) clearResume(id int64) {
	s.setResume(id, nil)
	removeOf(s.dir("staging"), id, "")
}

// mark tells files apart that got the same number, as after a restore.
func mark(of ...any) string {
	h := sha256.Sum256(fmt.Append(nil, of...))
	return hex.EncodeToString(h[:6])
}

func (f *File) mark(key string) string {
	return mark(f.Install, "|", f.DeviceID, "|", f.Channel, "|", f.Kind, "|", f.Start.UnixMilli(), "|", key)
}

// removeOf deletes the files in dir that belong to the file number id, but
// not the one named keep.
func removeOf(dir string, id int64, keep string) {
	l, _ := os.ReadDir(dir)
	for _, e := range l {
		if n, _, ok := strings.Cut(e.Name(), "-"); ok && n == strconv.FormatInt(id, 10) && e.Name() != keep {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// sweep removes what belongs to files that no longer wait.
func (s *Service) sweep(ctx context.Context) {
	l, err := s.query(ctx, `WHERE state = ?`, FileWaiting)
	if err != nil {
		return
	}
	waits := map[string]bool{}
	for _, f := range l {
		waits[strconv.FormatInt(f.ID, 10)] = true
	}
	files, _ := os.ReadDir(s.dir("staging"))
	for _, e := range files {
		if n, _, _ := strings.Cut(e.Name(), "-"); !waits[n] {
			os.Remove(filepath.Join(s.dir("staging"), e.Name()))
		}
	}
	for k := range s.resumes() {
		if id, err := strconv.ParseInt(k, 10, 64); err == nil && !waits[k] {
			s.setResume(id, nil)
		}
	}
}

// safeName keeps what every storage accepts in a name.
func safeName(name, or string) string {
	var b strings.Builder
	n := 0
	for _, r := range name {
		if n++; n > 60 {
			break
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || strings.ContainsRune(" -_()+,.", r) {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	if out := strings.Trim(b.String(), " .-"); out != "" {
		return out
	}
	return or
}

// Folder is where this installation's files go. The mark at its end keeps
// two computers with the same name apart.
func (s *Service) folder(me string) string { return safeName(s.o.Machine, "computer") + "-" + me }

func (s *Service) pathOf(ctx context.Context, f File, me string, identity string) string {
	t := f.Start.Local()
	day, clock := t.Format("2006-01-02"), t.Format("15-04-05")
	secs := max(int(f.End.Sub(f.Start).Round(time.Second)/time.Second), 1)
	if identity != "" {
		return fmt.Sprintf("%s/encrypted/%s/%s-%s.mp4.age", s.folder(me), day, clock, sealTag(identity, tag{f.Camera, f.Kind, f.Label, secs}))
	}
	cam := safeName(f.Camera, "camera")
	if names, err := s.o.Cameras(ctx); err == nil {
		for c, n := range names {
			if (c.DeviceID != f.DeviceID || c.Channel != f.Channel) && strings.EqualFold(safeName(n, "camera"), cam) {
				id := f.DeviceID
				cam += " " + safeName(id[:min(len(id), 6)], "") + "-" + strconv.Itoa(f.Channel)
				break
			}
		}
	}
	if cam == "encrypted" {
		cam = "camera encrypted"
	}
	return fmt.Sprintf("%s/%s/%s/%s %s %ds.mp4", s.folder(me), cam, day, clock, strings.ReplaceAll(f.Label, ",", "+"), secs)
}

// source opens the video of f as an MP4 file.
func (s *Service) source(ctx context.Context, f File) (*clipfile.File, error) {
	recs, err := s.o.Store.ListRecordings(ctx, store.RecordingQuery{DeviceID: f.DeviceID, Channel: f.Channel, From: f.Start, To: f.End})
	if err != nil {
		return nil, err
	}
	var src []clipfile.Source
	for _, r := range recs {
		if f.Kind == KindRecording && r.Start.UnixMilli() != f.Start.UnixMilli() {
			continue
		}
		src = append(src, clipfile.Source{Path: r.Path, Start: r.Start})
	}
	if f.Kind == KindRecording {
		return clipfile.Open(src, time.Time{}, time.Time{})
	}
	return clipfile.Open(src, f.Start, f.End)
}

func (s *Service) send(ctx context.Context, c Config, o remote.Objects, me, tgt string, f *File) error {
	clip, err := s.source(ctx, *f)
	if err != nil {
		return localError{err}
	}
	defer clip.Close()
	var body io.ReaderAt = clip
	size := clip.Size()
	identity, same := "", f.mark("")
	// Windows does not delete an open file.
	done := func() { s.clearResume(f.ID) }
	if c.Encrypt {
		id, err := s.shareKey(ctx, o, tgt, s.folder(me))
		if err != nil {
			return err
		}
		identity = id.String()
		same = f.mark(identity)
		enc, n, err := s.stage(f.ID, same, clip, id)
		if errors.Is(err, syscall.ENOSPC) {
			err = errDiskFull
		}
		if err != nil && !errors.Is(err, errDiskFull) {
			err = localError{err}
		}
		if err != nil {
			return err
		}
		defer enc.Close()
		done = func() { enc.Close(); s.clearResume(f.ID) }
		body, size = enc, n
	}
	// The name is kept with the upload: an encrypted one is never made twice
	// the same.
	r, ok := s.resumes()[strconv.FormatInt(f.ID, 10)]
	if ok && r.Target == tgt && r.Mark == same {
		f.Path = r.Path
		if r.Size != size {
			r.State = ""
		}
	} else {
		f.Path, r.State = s.pathOf(ctx, *f, me, identity), ""
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	m := &meter{r: body, ctx: ctx, s: s, kind: f.Kind, rate: &s.rate, limit: int64(c.LimitMbps) * 125_000}
	m.timer = time.AfterFunc(stallAfter, func() { cancel(errStalled) })
	defer m.timer.Stop()
	s.mu.Lock()
	s.sending[f.Kind] = &Progress{ID: f.ID, Camera: f.Camera, Kind: f.Kind, Start: f.Start, Size: size}
	s.mu.Unlock()
	s.changed(false)
	got, err := o.Put(ctx, f.Path, m, size, r.State, func(state string) {
		s.setResume(f.ID, &resume{Target: tgt, Path: f.Path, Mark: same, Size: size, State: state})
	})
	if err == nil {
		// Only what the storage itself says counts.
		var there remote.Object
		if there, err = o.Stat(ctx, got); err == nil && there.Size != size {
			err = errBadCopy
		}
		if errors.Is(err, remote.ErrMissing) {
			err = errBadCopy
		}
		if errors.Is(err, errBadCopy) {
			done()
		}
	}
	if err != nil {
		if errors.Is(context.Cause(ctx), errStalled) {
			return errStalled
		}
		// What the upload makes of it may look like a broken line.
		if bad := m.failed(); bad != nil {
			return localError{bad}
		}
		return err
	}
	f.RemoteID, f.Size, f.Encrypted = got.ID, size, c.Encrypt
	done()
	return nil
}

// stage writes the encrypted file on this computer first: encrypting twice
// gives different bytes, and an upload that stopped could not go on.
func (s *Service) stage(id int64, same string, clip *clipfile.File, to *age.X25519Identity) (*os.File, int64, error) {
	name := fmt.Sprintf("%d-%s-%d.age", id, same, clip.Size())
	p := filepath.Join(s.dir("staging"), name)
	removeOf(s.dir("staging"), id, name)
	if f, err := os.Open(p); err == nil {
		if st, err := f.Stat(); err == nil && st.Size() > clip.Size() {
			return f, st.Size(), nil
		}
		f.Close()
	}
	if err := os.MkdirAll(s.dir("staging"), 0o700); err != nil {
		return nil, 0, err
	}
	if s.o.DiskFree != nil {
		if free, _, err := s.o.DiskFree(s.o.DataDir); err == nil && free < uint64(clip.Size())+keepFree {
			return nil, 0, errDiskFull
		}
	}
	f, err := os.OpenFile(p+".partial", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, 0, err
	}
	w, err := age.Encrypt(f, to.Recipient())
	if err == nil {
		if _, err = io.Copy(w, io.NewSectionReader(clip, 0, clip.Size())); err == nil {
			err = w.Close()
		}
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(p+".partial", p)
	}
	if err != nil {
		os.Remove(p + ".partial")
		return nil, 0, err
	}
	if f, err = os.Open(p); err != nil {
		return nil, 0, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, st.Size(), nil
}

// meter is a file being read for an upload: it keeps to the speed limit,
// counts, and notices when nothing moves.
type meter struct {
	r     io.ReaderAt
	ctx   context.Context
	s     *Service
	kind  string
	rate  *limiter
	limit int64
	timer *time.Timer
	bad   atomic.Pointer[error] // the file could not be read
}

func (m *meter) failed() error {
	if e := m.bad.Load(); e != nil {
		return *e
	}
	return nil
}

func (m *meter) ReadAt(p []byte, off int64) (int, error) {
	done := 0
	for done < len(p) {
		// Small steps, so that the speed is even and changes at once.
		n := min(len(p)-done, 16<<10)
		if err := m.rate.wait(m.ctx, n, m.limit); err != nil {
			return done, err
		}
		got, err := m.r.ReadAt(p[done:done+n], off+int64(done))
		done += got
		m.timer.Reset(stallAfter)
		m.s.mu.Lock()
		if x := m.s.sending[m.kind]; x != nil {
			x.Done = off + int64(done)
		}
		m.s.mu.Unlock()
		if err != nil && !(errors.Is(err, io.EOF) && done == len(p)) {
			m.bad.Store(&err)
			return done, err
		}
	}
	m.s.changed(false)
	return done, nil
}

// limiter shares one speed limit between the lanes.
type limiter struct {
	slow func() bool
	mu   sync.Mutex
	next time.Time
}

// Speeds while somebody is viewing from outside.
const (
	slowest      = 62_500  // bytes a second: 0.5 Mbps
	slowFromFull = 250_000 // 2 Mbps when no limit was set
)

func (l *limiter) wait(ctx context.Context, n int, limit int64) error {
	if l.slow != nil && l.slow() {
		if limit == 0 {
			limit = slowFromFull
		} else {
			limit = max(limit/4, slowest)
		}
	}
	if limit == 0 {
		return ctx.Err()
	}
	l.mu.Lock()
	now := time.Now()
	if l.next.Before(now) {
		l.next = now
	}
	at := l.next
	l.next = l.next.Add(time.Duration(int64(n) * int64(time.Second) / limit))
	l.mu.Unlock()
	if d := at.Sub(now); d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	return ctx.Err()
}

// readSpace asks how full the storage is, seldom.
func (s *Service) readSpace(ctx context.Context, o remote.Objects, now bool) {
	s.mu.Lock()
	fresh := time.Since(s.spaceAt) < 30*time.Minute && !now
	if !fresh {
		s.spaceAt = time.Now()
	}
	s.mu.Unlock()
	if fresh {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	sp, err := o.Space(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.space = nil; err == nil {
		s.space = &sp
	}
}

// expired lists the files that are past their time under c, oldest first:
// only those this installation sent to this storage. The newest one sent
// always stays, so nothing goes before something newer is known to be there.
func (s *Service) expired(ctx context.Context, c Config, me, tgt string) ([]File, error) {
	if c.KeepDays == 0 && c.MaxGB == 0 {
		return nil, nil
	}
	rows, err := s.o.DB.QueryContext(ctx, `SELECT COUNT(*), COALESCE(SUM(size), 0) FROM offsite_files WHERE state = ? AND install = ? AND target = ?`, FileSent, me, tgt)
	if err != nil {
		return nil, err
	}
	var count int
	var total int64
	if rows.Next() {
		err = rows.Scan(&count, &total)
	}
	rows.Close()
	if err != nil {
		return nil, err
	}
	var out []File
	limit := int64(c.MaxGB) * 1_000_000_000
	old := s.o.Now().AddDate(0, 0, -c.KeepDays)
	var afterMS, afterID int64
	for {
		l, err := s.query(ctx, `WHERE state = ? AND install = ? AND target = ? AND (start_ms, id) > (?, ?) ORDER BY start_ms, id LIMIT 500`, FileSent, me, tgt, afterMS, afterID)
		if err != nil {
			return nil, err
		}
		for _, f := range l {
			if count <= 1 || !(c.KeepDays > 0 && f.End.Before(old) || limit > 0 && total > limit) {
				return out, nil
			}
			out = append(out, f)
			total -= f.Size
			count--
			afterMS, afterID = f.Start.UnixMilli(), f.ID
		}
		if len(l) < 500 {
			return out, nil
		}
	}
}

// cleanup removes expired files from the storage.
func (s *Service) cleanup(ctx context.Context) error {
	s.cleanMu.Lock()
	defer s.cleanMu.Unlock()
	c := s.Config(ctx)
	if !c.Enabled {
		return nil
	}
	o, tgt, err := s.dest(c)
	if err != nil {
		return err
	}
	me, err := s.o.Install()
	if err != nil {
		return err
	}
	_, _ = s.o.DB.ExecContext(ctx, `DELETE FROM offsite_files WHERE state = ? AND start_ms < ?`, FileMissing, s.o.Now().AddDate(0, 0, -30).UnixMilli())
	l, err := s.expired(ctx, c, me, tgt)
	if err != nil {
		return err
	}
	for _, f := range l {
		if err := s.remove(ctx, o, me, f); err != nil {
			return err
		}
	}
	return nil
}

// remove deletes one file of this installation from the storage.
func (s *Service) remove(ctx context.Context, o remote.Objects, me string, f File) error {
	top, _, _ := strings.Cut(f.Path, "/")
	if _, in, ok := cutInstall(top); f.Install != me || !ok || in != me {
		return ErrNotOurs
	}
	if err := o.Remove(ctx, remote.Object{ID: f.RemoteID, Path: f.Path, Size: f.Size}); err != nil && !errors.Is(err, remote.ErrMissing) {
		return err
	}
	return s.forget(ctx, f.ID)
}
