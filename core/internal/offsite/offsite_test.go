package offsite

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/backup/remote"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

// shelf is a storage in memory that resumes uploads in steps of 4000 bytes
// and fails as told.
type shelf struct {
	mu     sync.Mutex
	files  map[string][]byte
	parts  map[string][]byte
	sent   int64
	fail   error // every call
	dropAt int64 // the line drops after this many bytes of a file, once
	short  bool  // keeps only half of a file, as a broken server
	puts   []string
}

func (o *shelf) Put(ctx context.Context, p string, r io.ReaderAt, size int64, state string, keep func(string)) (remote.Object, error) {
	o.mu.Lock()
	fail, drop := o.fail, o.dropAt
	o.puts = append(o.puts, p)
	got := o.parts[state]
	o.mu.Unlock()
	if fail != nil {
		return remote.Object{}, fail
	}
	if state == "" || got == nil {
		state, got = fmt.Sprintf("session-%d", time.Now().UnixNano()), []byte{}
		keep(state)
	}
	for int64(len(got)) < size {
		if drop > 0 && int64(len(got)) >= drop {
			o.mu.Lock()
			o.dropAt = 0
			o.mu.Unlock()
			return remote.Object{}, io.ErrUnexpectedEOF
		}
		b := make([]byte, min(4000, size-int64(len(got))))
		if _, err := r.ReadAt(b, int64(len(got))); err != nil {
			return remote.Object{}, err
		}
		got = append(got, b...)
		o.mu.Lock()
		o.sent += int64(len(b))
		o.parts[state] = got
		o.mu.Unlock()
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.short {
		got = got[:len(got)/2]
	}
	o.files[p] = got
	return remote.Object{ID: "id:" + p, Path: p, Size: size}, nil
}

func (o *shelf) Stat(_ context.Context, x remote.Object) (remote.Object, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	b, ok := o.files[x.Path]
	if !ok {
		return x, remote.ErrMissing
	}
	return remote.Object{ID: "id:" + x.Path, Path: x.Path, Size: int64(len(b))}, nil
}

func (o *shelf) Walk(_ context.Context, dir string, fn func(remote.Object) error) error {
	o.mu.Lock()
	all := maps.Clone(o.files)
	o.mu.Unlock()
	for _, p := range slices.Sorted(maps.Keys(all)) {
		if dir == "" || strings.HasPrefix(p, dir+"/") {
			if err := fn(remote.Object{ID: "id:" + p, Path: p, Size: int64(len(all[p])), Modified: time.Now()}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (o *shelf) Read(_ context.Context, x remote.Object, off int64) (io.ReadCloser, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	b, ok := o.files[x.Path]
	if !ok {
		return nil, remote.ErrMissing
	}
	return io.NopCloser(bytes.NewReader(b[off:])), nil
}

func (o *shelf) Remove(_ context.Context, x remote.Object) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.files, x.Path)
	return nil
}

func (o *shelf) Space(context.Context) (remote.Space, error) {
	return remote.Space{Used: 1, Total: 10}, nil
}

func (o *shelf) list() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Sorted(maps.Keys(o.files))
}

func (o *shelf) set(f func()) { o.mu.Lock(); f(); o.mu.Unlock() }

type env struct {
	t       *testing.T
	dir     string
	db      *store.SQLite
	v       vault.Vault
	o       *shelf
	s       *Service
	install string
	clock   time.Time
	cmu     sync.Mutex
	cams    map[Camera]string
	stop    func()
	account string
	openErr error
	watched bool
}

func (e *env) now() time.Time { e.cmu.Lock(); defer e.cmu.Unlock(); return e.clock }
func (e *env) add(d time.Duration) {
	e.cmu.Lock()
	e.clock = e.clock.Add(d)
	e.cmu.Unlock()
}

var t0 = time.Date(2026, 12, 31, 14, 0, 0, 0, time.Local)

func newEnv(t *testing.T, dir string, o *shelf, install string) *env {
	t.Helper()
	db, err := store.OpenSQLite(context.Background(), filepath.Join(dir, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, dir: dir, db: db, v: newVault(t), o: o, install: install, clock: t0, account: "a@example.com",
		cams: map[Camera]string{{"d1", 1}: "Cửa trước", {"d1", 2}: "Sân/sau"}}
	e.start()
	t.Cleanup(func() { e.stop(); db.Close() })
	return e
}

// start runs the service as the program does; again after stop is a restart.
func (e *env) start() {
	e.s = New(Options{Store: e.db, DB: e.db.DB(), Vault: e.v, Machine: "May nhà", DataDir: e.dir, Now: e.now, WorkFactor: 10,
		Open: func(remote.Kind) (remote.Objects, string, error) {
			e.cmu.Lock()
			defer e.cmu.Unlock()
			return e.o, e.account, e.openErr
		},
		Install: func() (string, error) { return e.install, nil },
		Watched: func() bool { e.cmu.Lock(); defer e.cmu.Unlock(); return e.watched },
		Cameras: func(context.Context) (map[Camera]string, error) { return e.cams, nil }})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.s.Run(ctx); close(done) }()
	e.stop = sync.OnceFunc(func() { cancel(); <-done })
}

func (e *env) config(change func(*Config)) Config {
	c := DefaultConfig()
	c.Enabled, c.Drive, c.LimitMbps = true, remote.S3, 0
	if change != nil {
		change(&c)
	}
	return c
}

func (e *env) set(change func(*Config), password string) {
	e.t.Helper()
	var p *string
	if password != "" {
		p = &password
	}
	if _, err := e.s.Set(context.Background(), e.config(change), p); err != nil {
		e.t.Fatal(err)
	}
}

// record puts a 3 second recording that began at from.
func (e *env) record(ch int, from time.Time) store.Recording {
	e.t.Helper()
	b, err := os.ReadFile("../recorder/testdata/frag.mp4")
	if err != nil {
		e.t.Fatal(err)
	}
	p := filepath.Join(e.dir, fmt.Sprintf("%d-%d.mp4", ch, from.UnixMilli()))
	if err := os.WriteFile(p, b, 0o600); err != nil {
		e.t.Fatal(err)
	}
	r := store.Recording{DeviceID: "d1", Channel: ch, Stream: "main", Path: p, Start: from, End: from.Add(3 * time.Second), Size: int64(len(b)), Trigger: "continuous"}
	if r.ID, err = e.db.AddRecording(context.Background(), r); err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *env) event(ch int, kind model.EventKind, from, to time.Time) {
	e.t.Helper()
	if _, err := e.db.PutEvent(context.Background(), model.Event{DeviceID: "d1", Channel: ch, Kind: kind, Start: from, End: to}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) device() {
	e.t.Helper()
	if err := e.db.PutDevice(context.Background(), model.Device{ID: "d1", Name: "Nhà", Host: "192.0.2.1", Port: 80}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) plan() {
	e.t.Helper()
	if err := e.s.Plan(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) status() Status { return e.s.Status(context.Background()) }

func (e *env) until(what string, ok func(Status) bool) Status {
	e.t.Helper()
	for i := 0; i < 500; i++ {
		if st := e.status(); ok(st) {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.t.Fatalf("%s: %+v, on the storage: %v", what, e.status(), e.o.list())
	return Status{}
}

func newVault(t *testing.T) vault.Vault {
	t.Helper()
	v, err := vault.NewFileVault(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func newShelf() *shelf { return &shelf{files: map[string][]byte{}, parts: map[string][]byte{}} }

// oneClip records an event a minute after the start and lets it settle.
func (e *env) oneClip(at time.Time) {
	e.record(1, at)
	e.event(1, model.EventPerson, at.Add(time.Second), at.Add(2*time.Second))
}

func TestClipIsSentAndPlainFilesOpenAnywhere(t *testing.T) {
	t.Parallel()
	e := newEnv(t, t.TempDir(), newShelf(), "1a2b3c4d")
	e.device()
	// Before sending was turned on: never sent.
	e.oneClip(t0.Add(-10 * time.Minute))
	e.set(nil, "")
	e.oneClip(t0.Add(time.Minute))
	e.event(1, model.EventMotion, t0.Add(2*time.Minute), t0.Add(3*time.Minute)) // not a chosen kind
	e.event(2, model.EventViolation, t0.Add(time.Minute), t0.Add(61*time.Second))
	e.add(5 * time.Minute)
	e.plan()
	e.until("sent", func(st Status) bool { return st.Sent == 1 && len(st.Sending) == 0 })
	want := "May nhà-1a2b3c4d/Cửa trước/2026-12-31/14-00-56 person 16s.mp4"
	if l := e.o.list(); len(l) != 1 || l[0] != want {
		t.Fatalf("on the storage: %q", l)
	}
	b := e.o.files[want]
	if string(b[4:8]) != "ftyp" || !bytes.Contains(b[:4096], []byte("moov")) || bytes.Contains(b, []byte("moof")) {
		t.Fatal("not an ordinary MP4")
	}
	// Camera 2 is not recorded here: said, not retried for ever.
	e.until("missing", func(st Status) bool {
		e.add(time.Second)
		e.s.newWork()
		return st.Missing == 1 && st.Waiting == 0
	})
	// Planning again sends nothing twice.
	e.add(time.Hour)
	e.plan()
	time.Sleep(50 * time.Millisecond)
	if st := e.status(); st.Waiting != 0 || st.Sent != 1 || st.State != StateIdle {
		t.Fatalf("%+v", st)
	}
	p, _, err := e.s.Fetch(context.Background(), e.files()[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); !bytes.Equal(got, b) {
		t.Fatal("fetched file differs")
	}
}

func (e *env) files() []File {
	e.t.Helper()
	l, err := e.s.Files(context.Background(), Query{})
	if err != nil {
		e.t.Fatal(err)
	}
	return l
}

func TestLineDropsThenGoesOn(t *testing.T) {
	t.Parallel()
	e := newEnv(t, t.TempDir(), newShelf(), "1a2b3c4d")
	e.device()
	e.set(nil, "")
	e.o.dropAt = 4000
	e.oneClip(t0.Add(time.Minute))
	e.add(5 * time.Minute)
	e.plan()
	st := e.until("dropped", func(st Status) bool { return st.State == StateRetry })
	if st.RetryAt.IsZero() || st.Waiting != 1 || st.Failed != 0 {
		t.Fatalf("%+v", st)
	}
	// The computer restarts in the middle.
	e.stop()
	sent := e.o.sent
	e.add(time.Minute)
	e.start()
	e.until("sent", func(st Status) bool { return st.Sent == 1 })
	size := int64(len(e.o.files[e.o.list()[0]]))
	if e.o.sent != size || sent != 4000 {
		t.Fatalf("sent %d then %d bytes of a file of %d", sent, e.o.sent-sent, size)
	}
	if b, err := e.v.Get(vaultResume); err != nil || string(b) != "{}" {
		t.Fatalf("upload state left behind: %s %v", b, err)
	}
}

func TestStorageFullAndSignInExpired(t *testing.T) {
	t.Parallel()
	e := newEnv(t, t.TempDir(), newShelf(), "1a2b3c4d")
	e.device()
	e.set(nil, "")
	e.o.fail = remote.ErrFull
	e.oneClip(t0.Add(time.Minute))
	e.add(5 * time.Minute)
	e.plan()
	st := e.until("full", func(st Status) bool { return st.State == StateFull })
	if st.Waiting != 1 || st.Space == nil {
		t.Fatalf("%+v", st)
	}
	if s, _ := e.s.Trouble(context.Background()); s != StateFull {
		t.Fatal("not told:", s)
	}
	// Later the token is revoked.
	e.o.set(func() { e.o.fail = remote.ErrReconnect })
	if err := e.s.Retry(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.until("expired", func(st Status) bool { return st.State == StateReconnect })
	n := len(e.o.puts)
	e.add(24 * time.Hour)
	e.s.newWork()
	time.Sleep(50 * time.Millisecond)
	if len(e.o.puts) != n {
		t.Fatal("kept trying with a revoked sign-in")
	}
	// Signing in again is enough.
	e.o.set(func() { e.o.fail = nil })
	e.s.Reconnected()
	e.until("sent", func(st Status) bool { return st.Sent == 1 && st.Waiting == 0 })
}

func TestBrokenCopyIsNotCounted(t *testing.T) {
	t.Parallel()
	e := newEnv(t, t.TempDir(), newShelf(), "1a2b3c4d")
	e.device()
	e.set(func(c *Config) { c.MaxGB = 1 }, "")
	e.o.short = true
	e.oneClip(t0.Add(time.Minute))
	e.add(5 * time.Minute)
	e.plan()
	for n := range maxTries {
		e.until("refused", func(st Status) bool {
			e.o.mu.Lock()
			defer e.o.mu.Unlock()
			return len(e.o.puts) == n+1 && (st.State == StateRetry || st.Failed == 1) && len(st.Sending) == 0
		})
		e.add(2 * time.Hour)
		e.s.newWork()
	}
	st := e.until("failed", func(st Status) bool { return st.Failed == 1 })
	if st.Sent != 0 || st.FailedMsg == "" {
		t.Fatalf("%+v", st)
	}
	e.o.set(func() { e.o.short = false })
	_ = e.s.Retry(context.Background())
	e.until("sent", func(st Status) bool { return st.Sent == 1 && st.Failed == 0 })
}

func TestCleanupTouchesOnlyItsOwnFiles(t *testing.T) {
	t.Parallel()
	o := newShelf()
	const other = "May nhà-ffffffff/Cửa trước/2020-01-01/10-00-00 person 10s.mp4"
	const users = "anh-cua-toi.jpg"
	o.files[other], o.files[users] = []byte("x"), []byte("y")
	e := newEnv(t, t.TempDir(), o, "1a2b3c4d")
	e.device()
	e.set(func(c *Config) { c.KeepDays = 7 }, "")
	if n, err := e.s.Scan(context.Background()); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	e.oneClip(t0.Add(time.Minute))
	e.add(5 * time.Minute)
	e.plan()
	e.until("first", func(st Status) bool { return st.Sent == 1 })
	first := e.files()[0]
	// Ten days pass without a new file: the last one is not removed.
	e.add(10 * 24 * time.Hour)
	if err := e.s.cleanup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(o.list()) != 3 {
		t.Fatal("the only copy was removed:", o.list())
	}
	// A new file that arrives broken removes nothing either.
	o.set(func() { o.short = true })
	e.oneClip(e.now())
	e.add(5 * time.Minute)
	e.plan()
	e.until("broken", func(st Status) bool { return st.State == StateRetry })
	if _, ok := o.files[first.Path]; !ok {
		t.Fatal("removed before the new file was there")
	}
	o.set(func() { o.short = false })
	_ = e.s.Retry(context.Background())
	e.until("second", func(st Status) bool { return st.Sent == 1 && st.Waiting == 0 })
	l := o.list()
	if len(l) != 3 || slices.Contains(l, first.Path) || !slices.Contains(l, other) || !slices.Contains(l, users) {
		t.Fatalf("%q", l)
	}
	for _, f := range e.files() {
		if !f.Mine {
			if _, err := e.s.Delete(context.Background(), []int64{f.ID}); !errors.Is(err, ErrNotOurs) {
				t.Fatal("another computer's file:", err)
			}
		}
	}
	if _, ok := o.files[other]; !ok {
		t.Fatal("another computer's file was deleted")
	}
}

func TestSizeLimitRemovesTheOldest(t *testing.T) {
	t.Parallel()
	e := newEnv(t, t.TempDir(), newShelf(), "1a2b3c4d")
	e.device()
	e.set(func(c *Config) { c.KeepDays = 0 }, "")
	for i := range 4 {
		e.oneClip(t0.Add(time.Duration(i) * 5 * time.Minute))
	}
	e.add(30 * time.Minute)
	e.plan()
	e.until("sent", func(st Status) bool { return st.Sent == 4 })
	if _, err := e.db.DB().Exec(`UPDATE offsite_files SET size = 400000000`); err != nil {
		t.Fatal(err)
	}
	c := e.config(func(c *Config) { c.KeepDays, c.MaxGB = 0, 1 })
	est, err := e.s.Estimate(context.Background(), c)
	if err != nil || est.Removes != 2 || est.RemoveBytes != 800_000_000 {
		t.Fatalf("the person is told wrong: %+v %v", est, err)
	}
	oldest := e.o.list()[:2]
	e.set(func(c *Config) { c.KeepDays, c.MaxGB = 0, 1 }, "")
	e.until("trimmed", func(st Status) bool { return st.Sent == 2 })
	for _, p := range oldest {
		if slices.Contains(e.o.list(), p) {
			t.Fatal("kept the oldest")
		}
	}
}

func TestEncryptedFilesOpenOnANewComputer(t *testing.T) {
	t.Parallel()
	o := newShelf()
	e := newEnv(t, t.TempDir(), o, "1a2b3c4d")
	e.device()
	if _, err := e.s.Set(context.Background(), e.config(func(c *Config) { c.Encrypt = true }), nil); !errors.Is(err, ErrNoPassword) {
		t.Fatal("encrypted without a password:", err)
	}
	e.set(func(c *Config) { c.Encrypt = true }, "mat khau dai")
	o.dropAt = 4000
	e.oneClip(t0.Add(time.Minute))
	e.add(5 * time.Minute)
	e.plan()
	e.until("dropped", func(st Status) bool { return st.State == StateRetry })
	e.add(time.Minute)
	e.s.newWork()
	e.until("sent", func(st Status) bool { return st.Sent == 1 })
	for p, b := range o.files {
		if bytes.Contains(b, []byte("ftyp")) || strings.Contains(p, "Cửa") {
			t.Fatal("readable:", p)
		}
	}
	if l, _ := os.ReadDir(e.s.dir("staging")); len(l) != 0 {
		t.Fatal("left on this computer:", l)
	}

	// A new computer: nothing but the connection and the password.
	n := newEnv(t, t.TempDir(), o, "99999999")
	n.set(nil, "")
	if c, err := n.s.Scan(context.Background()); err != nil || c != 1 {
		t.Fatal(c, err)
	}
	f := n.files()[0]
	if !f.Locked || f.Mine || f.Camera != "" || f.Computer != "May nhà" {
		t.Fatalf("%+v", f)
	}
	if _, _, err := n.s.Fetch(context.Background(), f.ID); !errors.Is(err, ErrLocked) {
		t.Fatal(err)
	}
	if _, err := n.s.Unlock(context.Background(), "sai mat khau"); !errors.Is(err, ErrPassword) {
		t.Fatal(err)
	}
	if c, err := n.s.Unlock(context.Background(), "mat khau dai"); err != nil || c != 1 {
		t.Fatal(c, err)
	}
	f = n.files()[0]
	if f.Locked || f.Camera != "Cửa trước" || f.Label != "person" || f.End.Sub(f.Start) != 16*time.Second {
		t.Fatalf("%+v", f)
	}
	p, _, err := n.s.Fetch(context.Background(), f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); !bytes.HasPrefix(b[4:], []byte("ftyp")) {
		t.Fatal("not the video")
	}
}

func TestRestoredComputer(t *testing.T) {
	t.Parallel()
	o := newShelf()
	e := newEnv(t, t.TempDir(), o, "1a2b3c4d")
	e.device()
	e.set(func(c *Config) { c.Encrypt = true }, "mat khau dai")
	e.oneClip(t0.Add(time.Minute))
	e.add(5 * time.Minute)
	e.plan()
	e.until("sent", func(st Status) bool { return st.Sent == 1 })
	// The configuration backup has the database and the keys, not the
	// installation's mark nor the connection.
	e.stop()
	keys, _ := e.v.Get(VaultKeys)
	e.install, e.v = "99999999", newVault(t)
	_ = e.v.Put(VaultKeys, keys)
	e.openErr = remote.ErrReconnect
	e.start()
	if st := e.status(); st.State != StateReconnect {
		t.Fatalf("%+v", st)
	}
	e.cmu.Lock()
	e.openErr = nil
	e.cmu.Unlock()
	e.s.Reconnected()
	f := e.files()[0]
	if f.Mine || f.Locked {
		t.Fatalf("%+v", f)
	}
	if _, _, err := e.s.Fetch(context.Background(), f.ID); err != nil {
		t.Fatal(err)
	}
	// It goes on encrypting with the same password, in its own folder.
	e.oneClip(e.now())
	e.add(5 * time.Minute)
	e.plan()
	e.until("sent", func(st Status) bool { return st.Sent == 1 })
	if !slices.Contains(o.list(), "May nhà-99999999/"+keyName(e.s.keys()[""].Identity)) {
		t.Fatalf("%q", o.list())
	}
}

func TestEverydayRecordings(t *testing.T) {
	t.Parallel()
	e := newEnv(t, t.TempDir(), newShelf(), "1a2b3c4d")
	e.device()
	e.set(func(c *Config) {
		c.Groups, c.Everyday = nil, true
		c.Cameras = []Camera{{"d1", 2}}
		// Mondays to Sundays, 14:00 to 15:00.
		c.Schedule = strings.Repeat(strings.Repeat("-", 14)+"c"+strings.Repeat("-", 9), 7)
	}, "")
	e.record(1, t0.Add(time.Minute)) // not chosen
	e.record(2, t0.Add(time.Minute))
	e.record(2, t0.Add(61*time.Minute)) // outside the hours
	e.add(time.Minute + 20*time.Second)
	e.plan()
	if st := e.status(); st.Waiting+st.Sent != 0 {
		t.Fatal("a file still being written was queued")
	}
	e.add(2 * time.Hour)
	e.plan()
	e.until("sent", func(st Status) bool { return st.Sent == 1 && st.Waiting == 0 })
	if l := e.o.list(); l[0] != "May nhà-1a2b3c4d/Sân-sau/2026-12-31/14-01-00 recording 3s.mp4" {
		t.Fatalf("%q", l)
	}
}

func TestPartsOfALongEvent(t *testing.T) {
	t.Parallel()
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	show := func(l []window) string {
		var out []string
		for _, w := range l {
			out = append(out, fmt.Sprintf("%d-%d", int(w.from.Sub(t0).Seconds()), int(w.to.Sub(t0).Seconds())))
		}
		return strings.Join(out, " ")
	}
	ev := func(from, to int) model.Event {
		e := model.Event{Kind: model.EventPerson, Start: at(from)}
		if to > 0 {
			e.End = at(to)
		}
		return e
	}
	// Going on: the first minute leaves as soon as it is recorded.
	w := windows([]model.Event{ev(100, 0)}, at(200))
	if got := show(w[0].parts(time.Time{}, at(200))); got != "95-155" {
		t.Error(got)
	}
	w = windows([]model.Event{ev(100, 190)}, at(300))
	if got := show(w[0].parts(at(155), at(300))); got != "155-200" {
		t.Error(got)
	}
	// Close together: one clip. Apart: two.
	if got := show(windows([]model.Event{ev(100, 110), ev(125, 130), ev(200, 205)}, at(900))); got != "95-140 195-215" {
		t.Error(got)
	}
	// An event that never ends is not followed for ever.
	w = windows([]model.Event{ev(0, 0)}, at(7200))
	if w[0].open || w[0].to != at(1810) {
		t.Errorf("%+v", w[0])
	}
}

func TestSpeedGivesWayToViewers(t *testing.T) {
	watched := false
	l := limiter{slow: func() bool { return watched }}
	took := func() time.Duration {
		l.next = time.Time{}
		from := time.Now()
		for range 4 {
			if err := l.wait(context.Background(), 16<<10, 1_250_000); err != nil {
				t.Fatal(err)
			}
		}
		return time.Since(from)
	}
	free := took()
	watched = true
	if busy := took(); free < 30*time.Millisecond || busy < 3*free {
		t.Fatalf("%v alone, %v with a viewer", free, busy)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if l.wait(ctx, 1, 1000) == nil {
		t.Fatal("waits after the end")
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]Config{
		"nothing chosen": {Enabled: true, Drive: remote.S3},
		"no storage":     {Enabled: true, Everyday: true},
		"no hours":       {Enabled: true, Drive: remote.S3, Everyday: true, Schedule: strings.Repeat("-", 168)},
		"bad hours":      {Schedule: "ccc"},
		"bad group":      {Groups: []string{"x"}},
		"bad storage":    {Drive: "ftp"},
	} {
		if c.Check() == nil {
			t.Error(name, "accepted")
		}
	}
	if c := DefaultConfig(); c.Check() != nil || c.Enabled || c.Encrypt {
		t.Error("defaults")
	}
}

// fetched is the content of f, as viewed.
func (e *env) fetched(f File) []byte {
	e.t.Helper()
	p, _, err := e.s.Fetch(context.Background(), f.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		e.t.Fatal(err)
	}
	return b
}

// What was viewed of a deleted file is not shown for the next one.
func TestNumbersAreNotUsedAgain(t *testing.T) {
	t.Parallel()
	e := newEnv(t, t.TempDir(), newShelf(), "1a2b3c4d")
	e.device()
	e.set(nil, "")
	e.oneClip(t0.Add(time.Minute))
	e.add(5 * time.Minute)
	e.plan()
	e.until("sent", func(st Status) bool { return st.Sent == 1 })
	first := e.files()[0]
	e.fetched(first)
	if _, err := e.s.Delete(context.Background(), []int64{first.ID}); err != nil {
		t.Fatal(err)
	}
	if l, _ := os.ReadDir(e.s.dir("view")); len(l) != 0 {
		t.Fatal("still here:", l)
	}
	e.oneClip(e.now())
	e.add(5 * time.Minute)
	e.plan()
	e.until("second", func(st Status) bool { return st.Sent == 1 })
	second := e.files()[0]
	if second.ID == first.ID {
		t.Fatal("the number was used again")
	}
	// A restored database does give it again, for another file.
	e.fetched(second)
	e.o.files["May nhà-1a2b3c4d/other"] = []byte("another video")
	if _, err := e.db.DB().Exec(`UPDATE offsite_files SET path = 'May nhà-1a2b3c4d/other', size = 13 WHERE id = ?`, second.ID); err != nil {
		t.Fatal(err)
	}
	if b := e.fetched(second); string(b) != "another video" {
		t.Fatal("showed the earlier file")
	}
}

// A computer restored with the key of another one still opens what it sent
// before, and so does a new computer with either password.
func TestRestoreKeepsTheKeysOfThisComputer(t *testing.T) {
	t.Parallel()
	o := newShelf()
	old := newEnv(t, t.TempDir(), o, "aaaaaaaa")
	old.set(func(c *Config) { c.Encrypt = true }, "mat khau cu")
	restored, err := old.v.Get(VaultKeys)
	if err != nil {
		t.Fatal(err)
	}

	e := newEnv(t, t.TempDir(), o, "1a2b3c4d")
	e.device()
	e.set(func(c *Config) { c.Encrypt = true }, "mat khau moi")
	e.oneClip(t0.Add(time.Minute))
	e.add(5 * time.Minute)
	e.plan()
	e.until("sent", func(st Status) bool { return st.Sent == 1 })
	e.stop()
	current, _ := e.v.Get(VaultKeys)
	_ = e.v.Put(VaultKeys, MergeKeys(current, restored))
	e.start()
	e.oneClip(e.now())
	e.add(5 * time.Minute)
	e.plan()
	e.until("second", func(st Status) bool { return st.Sent == 2 })
	for _, f := range e.files() {
		if f.Locked || !bytes.HasPrefix(e.fetched(f)[4:], []byte("ftyp")) {
			t.Fatalf("lost: %+v", f)
		}
	}
	n := newEnv(t, t.TempDir(), o, "99999999")
	n.set(nil, "")
	if c, err := n.s.Scan(context.Background()); err != nil || c != 2 {
		t.Fatal(c, err)
	}
	for _, pass := range []string{"mat khau moi", "mat khau cu"} {
		if c, err := n.s.Unlock(context.Background(), pass); err != nil || c != 1 {
			t.Fatal(pass, c, err)
		}
	}
	for _, f := range n.files() {
		if f.Locked || !bytes.HasPrefix(n.fetched(f)[4:], []byte("ftyp")) {
			t.Fatalf("not opened: %+v", f)
		}
	}
	if string(MergeKeys([]byte("broken"), restored)) != string(restored) || string(MergeKeys(current, []byte("broken"))) != string(current) {
		t.Fatal("damaged keys")
	}
}

// Somebody cleared the storage: the key goes there again with the next file.
func TestKeyIsPutBack(t *testing.T) {
	t.Parallel()
	o := newShelf()
	e := newEnv(t, t.TempDir(), o, "1a2b3c4d")
	e.device()
	e.set(func(c *Config) { c.Encrypt = true }, "mat khau dai")
	e.oneClip(t0.Add(time.Minute))
	e.add(5 * time.Minute)
	e.plan()
	e.until("sent", func(st Status) bool { return st.Sent == 1 })
	o.set(func() { clear(o.files) })
	e.add(2 * keyCheck)
	e.oneClip(e.now())
	e.add(5 * time.Minute)
	e.plan()
	e.until("second", func(st Status) bool { return st.Sent == 2 })
	if k := "May nhà-1a2b3c4d/" + keyName(e.s.keys()[""].Identity); !slices.Contains(o.list(), k) {
		t.Fatalf("%q", o.list())
	}
}

// A recording that cannot be read is given up; the ones after it go.
func TestUnreadableRecordingHoldsNothingUp(t *testing.T) {
	t.Parallel()
	e := newEnv(t, t.TempDir(), newShelf(), "1a2b3c4d")
	e.device()
	e.set(func(c *Config) { c.Groups, c.Everyday = nil, true }, "")
	bad := e.record(1, t0.Add(time.Minute))
	// A folder opens and cannot be read, for every user and system.
	if err := os.Remove(bad.Path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(bad.Path, 0o700); err != nil {
		t.Fatal(err)
	}
	e.record(1, t0.Add(2*time.Minute))
	e.add(time.Hour)
	e.plan()
	st := e.until("the next one", func(st Status) bool { return st.Sent == 1 })
	if st.State == StateRetry {
		t.Fatalf("blamed on the line: %+v", st)
	}
	e.until("given up", func(st Status) bool {
		e.add(time.Hour)
		e.s.newWork()
		return st.Failed+st.Missing == 1 && st.Waiting == 0
	})
}

// The database cannot be written after an upload: the file is not sent again.
func TestSentIsWrittenDownLater(t *testing.T) {
	t.Parallel()
	e := newEnv(t, t.TempDir(), newShelf(), "1a2b3c4d")
	e.device()
	e.set(nil, "")
	if _, err := e.db.DB().Exec(`CREATE TRIGGER full BEFORE UPDATE ON offsite_files BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	e.oneClip(t0.Add(time.Minute))
	e.add(5 * time.Minute)
	e.plan()
	e.until("blocked", func(st Status) bool { return st.State == StateRetry })
	for range 5 {
		e.add(time.Hour)
		e.s.newWork()
		time.Sleep(20 * time.Millisecond)
	}
	if n := len(e.o.list()); n != 1 || len(e.o.puts) != 1 {
		t.Fatalf("sent %d times", len(e.o.puts))
	}
	if _, err := e.db.DB().Exec(`DROP TRIGGER full`); err != nil {
		t.Fatal(err)
	}
	e.until("written down", func(st Status) bool {
		e.add(time.Hour)
		e.s.newWork()
		return st.Sent == 1
	})
	if len(e.o.puts) != 1 {
		t.Fatalf("sent %d times", len(e.o.puts))
	}
}
