package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

type env struct {
	dir, data, events, drive string
	st                       *store.SQLite
	v                        vault.Vault
	svc                      *Service
	now                      time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{dir: t.TempDir(), now: time.Date(2026, 12, 21, 2, 30, 0, 0, time.Local)}
	e.data = filepath.Join(e.dir, "data")
	e.events = filepath.Join(e.data, "events")
	e.drive = filepath.Join(e.dir, "My Drive")
	for _, d := range []string{e.data, e.events, e.drive} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	var err error
	if e.st, err = store.OpenSQLite(context.Background(), filepath.Join(e.data, "core.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.st.Close() })
	if e.v, err = vault.OpenFileVault(vault.Options{Dir: filepath.Join(e.data, "vault")}); err != nil {
		t.Fatal(err)
	}
	e.v.Put("device/d1", []byte("camera-password"))
	e.st.SetSetting(context.Background(), "ui.theme", "dark")
	os.MkdirAll(filepath.Join(e.events, "2026", "12"), 0o700)
	os.WriteFile(filepath.Join(e.events, "2026", "12", "e1.jpg"), []byte("jpeg"), 0o600)
	e.svc = &Service{
		Store: e.st, Vault: e.v, DataDir: e.data, WorkFactor: 10, Now: func() time.Time { return e.now },
		Source: Source{DB: e.st.DB(), Schema: store.LatestSchema(), Version: "0.1.0", Machine: "Văn phòng Mac", TempDir: filepath.Join(e.data, "tmp"), EventDir: e.events,
			Secrets: func(context.Context) (map[string][]byte, error) {
				b, err := e.v.Get("device/d1")
				if err != nil {
					return nil, nil
				}
				return map[string][]byte{"device/d1": b}, nil
			}},
	}
	return e
}

func TestRunVerifyRotate(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	pass := "đúng mật khẩu"
	if _, err := e.svc.Set(ctx, Config{Enabled: true, Folder: filepath.Join(e.drive, Subfolder), Schedule: "daily", Time: "02:30", Keep: 2, Pictures: true}, &pass); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for i := 0; i < 3; i++ {
		res, err := e.svc.RunNow(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(filepath.Base(res.Path), "vnvr-backup-v-n-ph-ng-mac-") && !strings.HasPrefix(filepath.Base(res.Path), "vnvr-backup-") {
			t.Fatalf("name %s", res.Path)
		}
		if res.Manifest.Secrets != 1 || res.Manifest.Files != 1 || !res.Manifest.Pictures {
			t.Fatalf("manifest %+v", res.Manifest)
		}
		paths = append(paths, res.Path)
		e.now = e.now.Add(24 * time.Hour)
	}
	left := List(filepath.Join(e.drive, Subfolder), FilePrefix("Văn phòng Mac"))
	if len(left) != 2 || left[0].Path != paths[2] || left[1].Path != paths[1] {
		t.Fatalf("rotation: %+v", left)
	}
	if _, err := os.Stat(paths[0]); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("oldest kept")
	}
	if _, err := Inspect(paths[2], "sai mật khẩu"); !errors.Is(err, ErrPassphrase) {
		t.Fatalf("wrong passphrase: %v", err)
	}
	m, err := Verify(paths[2], pass)
	if err != nil || m.Machine != "Văn phòng Mac" || m.Schema != store.LatestSchema() {
		t.Fatalf("verify: %v %+v", err, m)
	}
	// Nothing but whole backups in the drive folder.
	es, _ := os.ReadDir(filepath.Join(e.drive, Subfolder))
	for _, x := range es {
		if !strings.HasSuffix(x.Name(), Ext) {
			t.Fatalf("left behind: %s", x.Name())
		}
	}
	st := e.svc.Status(ctx)
	if !st.LastOK || st.Failures != 0 || st.NextAt.IsZero() || st.LastPath != paths[2] {
		t.Fatalf("status %+v", st)
	}
	// A broken file is not a backup.
	os.WriteFile(filepath.Join(e.dir, "x"+Ext), []byte("nope"), 0o600)
	if _, err := Inspect(filepath.Join(e.dir, "x"+Ext), pass); !errors.Is(err, ErrNotBackup) {
		t.Fatalf("junk: %v", err)
	}
}

func TestSetRules(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if _, err := e.svc.Set(ctx, Config{Enabled: true, Folder: e.drive, Schedule: "daily", Time: "02:30", Keep: 14}, nil); !errors.Is(err, ErrNoPassphrase) {
		t.Fatalf("no passphrase: %v", err)
	}
	short := "1234567"
	if _, err := e.svc.Set(ctx, Config{Folder: e.drive, Schedule: "daily", Time: "02:30", Keep: 14}, &short); err == nil {
		t.Fatal("short passphrase accepted")
	}
	for _, c := range []Config{
		{Schedule: "hourly", Time: "02:30", Keep: 14},
		{Schedule: "daily", Time: "24:00", Keep: 14},
		{Schedule: "daily", Time: "02:30", Keep: 0},
		{Schedule: "daily", Time: "02:30", Keep: 14, Folder: "relative/path"},
		{Schedule: "daily", Time: "02:30", Keep: 14, Folder: filepath.Join(e.dir, "no", "such", "place")},
	} {
		if _, err := e.svc.Set(ctx, c, nil); err == nil {
			t.Fatalf("accepted %+v", c)
		}
	}
}

func TestNextRun(t *testing.T) {
	at := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC) // a Monday
	if got := NextRun(Config{Schedule: "daily", Time: "02:30"}, at); !got.Equal(time.Date(2026, 12, 22, 2, 30, 0, 0, time.UTC)) {
		t.Fatal(got)
	}
	if got := NextRun(Config{Schedule: "daily", Time: "23:00"}, at); !got.Equal(time.Date(2026, 12, 21, 23, 0, 0, 0, time.UTC)) {
		t.Fatal(got)
	}
	if got := NextRun(Config{Schedule: "weekly", Time: "02:30", Weekday: 0}, at); !got.Equal(time.Date(2026, 12, 27, 2, 30, 0, 0, time.UTC)) {
		t.Fatal(got)
	}
	if got := NextRun(Config{Schedule: "weekly", Time: "11:00", Weekday: 1}, at); !got.Equal(time.Date(2026, 12, 21, 11, 0, 0, 0, time.UTC)) {
		t.Fatal(got)
	}
}

func TestStageAndApply(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	pass := "mật khẩu sao lưu"
	if _, err := e.svc.Set(ctx, Config{Folder: e.drive, Schedule: "daily", Time: "02:30", Keep: 5, Pictures: true}, &pass); err != nil {
		t.Fatal(err)
	}
	for _, k := range consents {
		if err := e.st.SetSetting(ctx, k, "given"); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.st.PutDevice(ctx, model.Device{ID: "quiet", EventsOff: true}); err != nil {
		t.Fatal(err)
	}
	res, err := e.svc.RunNow(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// After the backup: data changes, the picture and the secret go.
	e.st.SetSetting(ctx, "ui.theme", "light")
	e.st.SetDeviceEventsOff(ctx, "quiet", false)
	e.v.Put("device/d1", []byte("changed"))
	os.Remove(filepath.Join(e.events, "2026", "12", "e1.jpg"))

	if _, err := e.svc.Stage(ctx, res.Path, "sai"+pass, store.LatestSchema()); !errors.Is(err, ErrPassphrase) {
		t.Fatalf("stage wrong passphrase: %v", err)
	}
	if _, err := e.svc.Stage(ctx, res.Path, pass, store.LatestSchema()-1); !errors.Is(err, ErrNewer) {
		t.Fatalf("stage newer: %v", err)
	}
	p, err := e.svc.Stage(ctx, res.Path, pass, store.LatestSchema())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := HasPending(e.data); !ok || p.Safety == "" {
		t.Fatalf("pending %+v", p)
	}
	if _, err := os.Stat(p.Safety); err != nil {
		t.Fatal("no safety backup", err)
	}
	e.st.Close()

	a := ApplyPending(e.data, "core.db", e.events, e.v, e.now)
	if a == nil || a.Error != "" || a.Pictures != 1 {
		t.Fatalf("apply: %+v", a)
	}
	st, err := store.OpenSQLite(ctx, filepath.Join(e.data, "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if v, _ := st.GetSetting(ctx, "ui.theme"); v != "dark" {
		t.Fatalf("restored setting %q", v)
	}
	if d, err := st.GetDevice(ctx, "quiet"); err != nil || !d.EventsOff {
		t.Fatalf("device events switch not restored: %+v %v", d, err)
	}
	for _, k := range consents {
		if v, _ := st.GetSetting(ctx, k); v != "" {
			t.Errorf("the backup brought back %s", k)
		}
	}
	if b, _ := e.v.Get("device/d1"); string(b) != "camera-password" {
		t.Fatalf("restored secret %q", b)
	}
	if _, err := os.Stat(filepath.Join(e.events, "2026", "12", "e1.jpg")); err != nil {
		t.Fatal("picture not restored")
	}
	if _, err := os.Stat(filepath.Join(a.Previous, "core.db")); err != nil {
		t.Fatal("previous data not kept")
	}
	if _, ok := HasPending(e.data); ok {
		t.Fatal("still pending")
	}
	if got := TakeApplied(e.data); got == nil || got.Manifest.Machine != "Văn phòng Mac" {
		t.Fatalf("applied record %+v", got)
	}
	if ApplyPending(e.data, "core.db", e.events, e.v, e.now) != nil {
		t.Fatal("applied twice")
	}
}

func TestApplyFailureKeepsData(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.data, "restore")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "pending"+Ext), []byte("broken"), 0o600)
	e.v.Put(vaultRestorePass, []byte("whatever1"))
	e.st.Close()
	a := ApplyPending(e.data, "core.db", e.events, e.v, e.now)
	if a == nil || a.Error == "" {
		t.Fatalf("want failure: %+v", a)
	}
	if _, err := os.Stat(filepath.Join(e.data, "core.db")); err != nil {
		t.Fatal("current data gone")
	}
	if _, err := e.v.Get(vaultRestorePass); err == nil {
		t.Fatal("restore passphrase left in the vault")
	}
}

func TestLocations(t *testing.T) {
	home := t.TempDir()
	mk := func(p ...string) string {
		d := filepath.Join(append([]string{home}, p...)...)
		os.MkdirAll(d, 0o700)
		return d
	}
	mk("Library", "CloudStorage", "GoogleDrive-an@example.com", "My Drive")
	mk("Library", "CloudStorage", "OneDrive-Personal")
	drop := mk("Dropbox (Cá nhân)")
	mk(".dropbox")
	os.WriteFile(filepath.Join(home, ".dropbox", "info.json"), []byte(`{"personal":{"path":`+quote(drop)+`}}`), 0o600)
	mk("Library", "Mobile Documents", "com~apple~CloudDocs")
	ls := locationsIn("darwin", home, func(string) string { return "" })
	kinds := []string{}
	for _, l := range ls {
		kinds = append(kinds, l.Kind+":"+l.Name)
		if filepath.Base(l.Path) != Subfolder {
			t.Fatalf("path %s", l.Path)
		}
	}
	want := "google-drive:Google Drive (an@example.com) onedrive:OneDrive (Personal) dropbox:Dropbox icloud:iCloud Drive"
	if strings.Join(kinds, " ") != want {
		t.Fatalf("got %q", strings.Join(kinds, " "))
	}
	if KindOf(filepath.Join(drop, Subfolder), ls) != "dropbox" || KindOf("/Volumes/NAS", ls) != "" {
		t.Fatal("kind of")
	}
}

func quote(s string) string { return `"` + strings.ReplaceAll(s, `\`, `\\`) + `"` }

func TestOpenRefusesCostlyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.vnvrbak")
	b64 := strings.Repeat("A", 43)
	head := "age-encryption.org/v1\n-> scrypt " + strings.Repeat("A", 22) + " 22\n" + b64 + "\n--- " + b64 + "\n"
	if err := os.WriteFile(path, []byte(head+strings.Repeat("x", 64)), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := open(path, "a passphrase")
	if !errors.Is(err, ErrNotBackup) || !strings.Contains(err.Error(), "work factor") {
		t.Fatal(err)
	}
}
