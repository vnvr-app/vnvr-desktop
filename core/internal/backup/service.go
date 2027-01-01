package backup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite" // reading the restored database's audit head

	"github.com/vnvr-app/vnvr-desktop/core/internal/backup/remote"
	"github.com/vnvr-app/vnvr-desktop/core/internal/offsite"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

// Settings and vault keys. backup.* settings are written only here.
const (
	KeyConfig        = "backup.config"
	KeyStatus        = "backup.status"
	VaultPassphrase  = "backup/passphrase"
	vaultRestorePass = "backup/restore-passphrase"
	vaultAuditHead   = "audit/head"
)

// Limits.
const (
	MinPassphrase = 8
	MaxKeep       = 90
	DefaultKeep   = 14
)

// Config is the user's backup setup.
type Config struct {
	Enabled  bool   `json:"enabled"`
	Folder   string `json:"folder"`
	Schedule string `json:"schedule"` // daily | weekly
	Time     string `json:"time"`     // HH:MM local
	Weekday  int    `json:"weekday"`  // 0 Sunday … 6, for weekly
	Keep     int    `json:"keep"`
	Pictures bool   `json:"pictures"`
}

// DefaultConfig is off, daily at 02:30, 14 kept, no pictures.
func DefaultConfig() Config {
	return Config{Schedule: "daily", Time: "02:30", Keep: DefaultKeep}
}

var hhmm = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// Check validates c.
func (c *Config) Check() error {
	if c.Schedule != "daily" && c.Schedule != "weekly" {
		return errors.New("schedule")
	}
	if !hhmm.MatchString(c.Time) || c.Weekday < 0 || c.Weekday > 6 {
		return errors.New("time")
	}
	if c.Keep < 1 || c.Keep > MaxKeep {
		return errors.New("keep")
	}
	if c.Folder != "" && (!filepath.IsAbs(c.Folder) || utf8.RuneCountInString(c.Folder) > 1024) {
		return errors.New("folder")
	}
	return nil
}

// Status of the scheduled backups, kept across restarts.
type Status struct {
	Running       bool      `json:"running"`
	LastAt        time.Time `json:"lastAt,omitzero"`
	LastOK        bool      `json:"lastOk"`
	LastError     string    `json:"lastError,omitempty"`
	LastPath      string    `json:"lastPath,omitempty"`
	LastSize      int64     `json:"lastSize,omitempty"`
	LastSuccessAt time.Time `json:"lastSuccessAt,omitzero"`
	NextAt        time.Time `json:"nextAt,omitzero"`
	Failures      int       `json:"failures,omitempty"`
}

// NextRun is the first scheduled time after t, in t's location.
func NextRun(c Config, t time.Time) time.Time {
	var h, m int
	fmt.Sscanf(c.Time, "%d:%d", &h, &m)
	n := time.Date(t.Year(), t.Month(), t.Day(), h, m, 0, 0, t.Location())
	for i := 0; i < 8 && (!n.After(t) || (c.Schedule == "weekly" && int(n.Weekday()) != c.Weekday)); i++ {
		n = n.AddDate(0, 0, 1)
	}
	return n
}

// Settings is the part of the store the service uses.
type Settings interface {
	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Service runs the schedule and keeps the setup.
type Service struct {
	Store    Settings
	Vault    vault.Vault
	Source   Source
	DataDir  string
	Logger   *slog.Logger
	Now      func() time.Time
	OnChange func(Status)
	// WorkFactor for tests (scrypt log2 N); 0 is age's default.
	WorkFactor int
	// StartDelay before the first scheduled check (a missed backup runs
	// soon after the computer starts). Default 2 minutes.
	StartDelay time.Duration

	// Open replaces remote.Open in tests.
	Open func(remote.Kind, remote.Saved) (remote.Target, error)
	// OnSignInFail hears of a drive sign-in that did not finish.
	OnSignInFail func(remote.Kind, error)

	mu      sync.Mutex
	running bool

	imu sync.Mutex // making the installation's mark

	cmu       sync.Mutex // the state of the drive connections
	uploading bool
	sending   remote.Kind
	signing   *remote.SignIn
	signKind  remote.Kind
	// gen changes when a connection is replaced or removed: work started on
	// the old one must not write anything back.
	gen     map[remote.Kind]int
	cancels map[remote.Kind]context.CancelFunc

	// OnSignedIn hears of a connection made on a sign-in page.
	OnSignedIn func(k remote.Kind, account string)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Config returns the setup and whether a passphrase is saved.
func (s *Service) Config(ctx context.Context) (Config, bool) {
	c := DefaultConfig()
	if v, err := s.Store.GetSetting(ctx, KeyConfig); err == nil {
		_ = json.Unmarshal([]byte(v), &c)
	}
	_, err := s.Vault.Get(VaultPassphrase)
	return c, err == nil
}

// Status returns the last known status.
func (s *Service) Status(ctx context.Context) Status {
	var st Status
	if v, err := s.Store.GetSetting(ctx, KeyStatus); err == nil {
		_ = json.Unmarshal([]byte(v), &st)
	}
	s.mu.Lock()
	st.Running = s.running
	s.mu.Unlock()
	return st
}

func (s *Service) saveStatus(ctx context.Context, st Status) {
	b, _ := json.Marshal(st)
	if err := s.Store.SetSetting(ctx, KeyStatus, string(b)); err != nil && s.Logger != nil {
		s.Logger.Warn("backup: save status", "err", err)
	}
	if s.OnChange != nil {
		s.OnChange(st)
	}
}

// ErrNoPassphrase: enabling needs a passphrase.
var ErrNoPassphrase = errors.New("no passphrase")

// Set saves the setup. passphrase nil keeps the saved one. A folder that
// does not exist yet is made when its parent exists (the suggested
// "VNVR Backups" inside a drive); it must take a file.
func (s *Service) Set(ctx context.Context, c Config, passphrase *string) (Config, error) {
	if err := c.Check(); err != nil {
		return c, err
	}
	if passphrase != nil && utf8.RuneCountInString(*passphrase) < MinPassphrase {
		return c, errors.New("passphrase")
	}
	old, has := s.Config(ctx)
	if c.Enabled && passphrase == nil && !has {
		return c, ErrNoPassphrase
	}
	// No folder is fine when a drive is connected.
	if c.Enabled && c.Folder == "" && !s.anyConnected() {
		return c, errors.New("folder")
	}
	if c.Folder != "" {
		c.Folder = filepath.Clean(c.Folder)
		// An unplugged drive must not stop anyone turning backups off.
		if c.Enabled || c.Folder != old.Folder {
			if err := Writable(c.Folder); err != nil {
				return c, err
			}
		}
	}
	if passphrase != nil {
		if err := s.Vault.Put(VaultPassphrase, []byte(*passphrase)); err != nil {
			return c, err
		}
	}
	b, _ := json.Marshal(c)
	if err := s.Store.SetSetting(ctx, KeyConfig, string(b)); err != nil {
		return c, err
	}
	st := s.Status(ctx)
	st.NextAt = time.Time{}
	if c.Enabled {
		st.NextAt = NextRun(c, s.now())
	}
	st.Running = false
	s.saveStatus(ctx, st)
	return c, nil
}

// Writable makes dir when its parent exists and checks a file can be
// written there.
func Writable(dir string) error {
	if fi, err := os.Stat(dir); err != nil {
		if pfi, perr := os.Stat(filepath.Dir(dir)); perr != nil || !pfi.IsDir() {
			return fmt.Errorf("%w: %s", ErrFolder, dir)
		}
		if err := os.Mkdir(dir, 0o755); err != nil {
			return fmt.Errorf("%w: %v", ErrFolder, err)
		}
	} else if !fi.IsDir() {
		return fmt.Errorf("%w: %s", ErrFolder, dir)
	}
	f, err := os.CreateTemp(dir, ".vnvr-write-test-*")
	if err != nil {
		return fmt.Errorf("%w: %v", ErrFolder, err)
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
}

// ErrBusy: a backup is already running.
var ErrBusy = errors.New("backup running")

// RunNow writes a backup with the saved setup.
func (s *Service) RunNow(ctx context.Context) (Result, error) {
	c, _ := s.Config(ctx)
	folder, keep := c.Folder, c.Keep
	if folder == "" {
		if !s.anyConnected() {
			return Result{}, fmt.Errorf("%w: no folder", ErrFolder)
		}
		folder, keep = filepath.Join(s.DataDir, "backups", "outbox"), outboxKeep
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return Result{}, err
		}
	}
	pass, err := s.Vault.Get(VaultPassphrase)
	if err != nil {
		return Result{}, ErrNoPassphrase
	}
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return Result{}, ErrBusy
	}
	s.running = true
	s.mu.Unlock()
	st := s.Status(ctx)
	if s.OnChange != nil {
		s.OnChange(st)
	}
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()
	if err := Writable(folder); err != nil {
		s.finish(ctx, c, Result{}, err)
		return Result{}, err
	}
	res, err := Run(ctx, s.Source, Options{Folder: folder, Passphrase: string(pass), Keep: keep, Pictures: c.Pictures, WorkFactor: s.WorkFactor}, s.now())
	s.finish(ctx, c, res, err)
	if err == nil {
		s.queue(ctx, res.Path)
	}
	return res, err
}

func (s *Service) finish(ctx context.Context, c Config, res Result, err error) {
	st := s.Status(ctx)
	now := s.now()
	st.Running = false
	st.LastAt = now
	st.LastOK = err == nil
	if err != nil {
		st.LastError = err.Error()
		st.Failures++
		st.NextAt = now.Add(time.Hour)
		if s.Logger != nil {
			s.Logger.Warn("backup failed", "err", err)
		}
	} else {
		st.LastError = ""
		st.Failures = 0
		st.LastPath, st.LastSize, st.LastSuccessAt = res.Path, res.Size, now
		st.NextAt = NextRun(c, now)
	}
	if !c.Enabled {
		st.NextAt = time.Time{}
	}
	s.mu.Lock()
	s.running = false
	s.mu.Unlock()
	s.saveStatus(ctx, st)
}

// Loop runs scheduled backups until ctx ends.
func (s *Service) Loop(ctx context.Context) {
	d := s.StartDelay
	if d == 0 {
		d = 2 * time.Minute
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(d):
	}
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		c, has := s.Config(ctx)
		st := s.Status(ctx)
		if c.Enabled && has && !st.Running && !st.NextAt.IsZero() && !s.now().Before(st.NextAt) {
			_, _ = s.RunNow(ctx)
		}
		// In its own goroutine: a slow line must not delay the next backup.
		go s.Upload(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ---- Restore ----

func restoreDir(dataDir string) string { return filepath.Join(dataDir, "restore") }

// Pending is a restore staged for the next start.
type Pending struct {
	Manifest Manifest  `json:"manifest"`
	From     string    `json:"from"`
	Safety   string    `json:"safety,omitempty"`
	At       time.Time `json:"at"`
}

// Stage checks a backup and stages it to replace the data at the next
// start of the core, after a backup of the current data (kept in
// <data>/backups, with the same passphrase).
func (s *Service) Stage(ctx context.Context, path, passphrase string, schema int) (Pending, error) {
	m, err := Inspect(path, passphrase)
	if err != nil {
		return Pending{}, err
	}
	if m.Schema > schema {
		return Pending{}, ErrNewer
	}
	if _, err := Verify(path, passphrase); err != nil {
		return Pending{}, err
	}
	safetyDir := filepath.Join(s.DataDir, "backups")
	if err := os.MkdirAll(safetyDir, 0o700); err != nil {
		return Pending{}, err
	}
	safe, err := Run(ctx, s.Source, Options{Folder: safetyDir, Passphrase: passphrase, Keep: 3, Prefix: "vnvr-before-restore-", WorkFactor: s.WorkFactor}, s.now())
	if err != nil {
		return Pending{}, fmt.Errorf("backup of the current data: %w", err)
	}
	dir := restoreDir(s.DataDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Pending{}, err
	}
	if err := copyFile(path, filepath.Join(dir, "pending"+Ext)); err != nil {
		return Pending{}, err
	}
	if err := s.Vault.Put(vaultRestorePass, []byte(passphrase)); err != nil {
		os.Remove(filepath.Join(dir, "pending"+Ext))
		return Pending{}, err
	}
	p := Pending{Manifest: m, From: path, Safety: safe.Path, At: s.now().UTC()}
	b, _ := json.Marshal(p)
	if err := os.WriteFile(filepath.Join(dir, "pending.json"), b, 0o600); err != nil {
		return Pending{}, err
	}
	return p, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	out.Close()
	return os.Rename(tmp, dst)
}

// Applied is the outcome of a staged restore, for the audit log and the UI.
type Applied struct {
	Manifest Manifest  `json:"manifest"`
	At       time.Time `json:"at"`
	Previous string    `json:"previous"` // the folder the replaced data was moved to
	Pictures int       `json:"pictures"`
	Error    string    `json:"error,omitempty"`
}

// ApplyPending replaces the database with a staged backup. It runs before
// the store opens. On any error the current data stays as it was. It
// returns nil when nothing was staged.
func ApplyPending(dataDir, dbName, eventDir string, v vault.Vault, now time.Time) *Applied {
	dir := restoreDir(dataDir)
	pending := filepath.Join(dir, "pending"+Ext)
	if _, err := os.Stat(pending); err != nil {
		return nil
	}
	a := &Applied{At: now.UTC()}
	fail := func(err error) *Applied {
		a.Error = err.Error()
		os.Rename(pending, filepath.Join(dir, "failed-"+now.Format("20060102-150405")+Ext))
		os.Remove(filepath.Join(dir, "restored.db"))
		os.Remove(filepath.Join(dir, "restored.site"))
		_ = v.Delete(vaultRestorePass)
		writeJSON(filepath.Join(dir, "applied.json"), a)
		return a
	}
	pass, err := v.Get(vaultRestorePass)
	if err != nil {
		return fail(errors.New("the passphrase of the staged restore is missing"))
	}
	x, err := Extract(pending, string(pass), filepath.Join(dir, "restored.db"), eventDir)
	if err != nil {
		return fail(err)
	}
	a.Manifest, a.Pictures = x.Manifest, x.Pictures
	head, err := auditHead(x.DBPath)
	if err != nil {
		return fail(fmt.Errorf("restored database: %w", err))
	}
	if err := dropConsents(x.DBPath); err != nil {
		return fail(fmt.Errorf("restored database: %w", err))
	}
	prev := filepath.Join(dir, "before-"+now.Format("20060102-150405"))
	if err := os.MkdirAll(prev, 0o700); err != nil {
		return fail(err)
	}
	db := filepath.Join(dataDir, dbName)
	for _, sfx := range []string{"", "-wal", "-shm"} {
		if err := os.Rename(db+sfx, filepath.Join(prev, dbName+sfx)); err != nil && !errors.Is(err, os.ErrNotExist) {
			// Put back what moved, keep the current data.
			for _, s2 := range []string{"", "-wal", "-shm"} {
				os.Rename(filepath.Join(prev, dbName+s2), db+s2)
			}
			return fail(err)
		}
	}
	if err := os.Rename(x.DBPath, db); err != nil {
		for _, s2 := range []string{"", "-wal", "-shm"} {
			os.Rename(filepath.Join(prev, dbName+s2), db+s2)
		}
		return fail(err)
	}
	a.Previous = prev
	siteOK := applySite(dataDir, prev, x, v)
	for k, val := range x.Secrets {
		// The site key only ever changes together with its book.
		if k == SiteVaultKey {
			continue
		}
		if k == offsite.VaultKeys {
			// The keys of this computer open what it has sent already.
			if cur, err := v.Get(k); err == nil {
				val = offsite.MergeKeys(cur, val)
			}
		}
		_ = v.Put(k, val)
	}
	if !siteOK {
		a.Error = "the installer's records were not restored; the current ones were kept"
	}
	// The audit log's anchor follows the restored log.
	if head == "" {
		_ = v.Delete(vaultAuditHead)
	} else {
		_ = v.Put(vaultAuditHead, []byte(head))
	}
	_ = v.Delete(vaultRestorePass)
	os.Remove(pending)
	os.Remove(filepath.Join(dir, "pending.json"))
	writeJSON(filepath.Join(dir, "applied.json"), a)
	return a
}

// applySite puts the backup's site book and its key in place, moving the
// current book to prev. A backup without a book leaves the current one. It
// reports false when a book that should have been restored was not.
func applySite(dataDir, prev string, x Extracted, v vault.Vault) bool {
	if x.SitePath == "" {
		return true
	}
	defer os.Remove(x.SitePath)
	key := x.Secrets[SiteVaultKey]
	if key == nil {
		return false
	}
	name := filepath.Join(dataDir, filepath.FromSlash(SiteFile))
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return false
	}
	// The previous copy goes too: the restored key cannot read it.
	var moved []string
	undo := func() {
		for _, sfx := range moved {
			os.Rename(filepath.Join(prev, filepath.Base(name)+sfx), name+sfx)
		}
	}
	for _, sfx := range []string{".bak", ""} {
		err := os.Rename(name+sfx, filepath.Join(prev, filepath.Base(name)+sfx))
		if err == nil {
			moved = append(moved, sfx)
		} else if !errors.Is(err, os.ErrNotExist) {
			undo()
			return false
		}
	}
	if err := os.Rename(x.SitePath, name); err != nil {
		undo()
		return false
	}
	if err := v.Put(SiteVaultKey, key); err != nil {
		os.Remove(name)
		undo()
		return false
	}
	return true
}

// TakeApplied returns and removes the record of the last restore.
func TakeApplied(dataDir string) *Applied {
	p := filepath.Join(restoreDir(dataDir), "applied.json")
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	os.Remove(p)
	var a Applied
	if json.Unmarshal(b, &a) != nil {
		return nil
	}
	return &a
}

// HasPending says whether a restore waits for the next start.
func HasPending(dataDir string) (Pending, bool) {
	b, err := os.ReadFile(filepath.Join(restoreDir(dataDir), "pending.json"))
	if err != nil {
		return Pending{}, false
	}
	var p Pending
	return p, json.Unmarshal(b, &p) == nil
}

func writeJSON(path string, v any) {
	b, _ := json.Marshal(v)
	_ = os.WriteFile(path, b, 0o600)
}

// consents are the settings a backup does not bring back: the Python code
// somebody agreed to, and the keys of other programs, some of them taken back
// since. Both are given again on the computer they are for.
var consents = []string{"flows.python", "mcp.config"}

func dropConsents(path string) error {
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		return err
	}
	defer db.Close()
	for _, k := range consents {
		if _, err := db.Exec(`DELETE FROM settings WHERE key = ?`, k); err != nil {
			return err
		}
	}
	// Nothing may stay behind in a file beside the one that is moved.
	_, err = db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	return err
}

// auditHead reads "<id> <hash>" of the newest audit entry of a database.
func auditHead(path string) (string, error) {
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro")
	if err != nil {
		return "", err
	}
	defer db.Close()
	var id int64
	var hash string
	err = db.QueryRow(`SELECT id, hash FROM audit_log ORDER BY id DESC LIMIT 1`).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d %s", id, hash), nil
}
