package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/backup"
	"github.com/vnvr-app/vnvr-desktop/core/internal/backup/remote"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ipc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/offsite"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// realCore is the real core (real go2rtc and recorder, a key file instead of
// the Keychain) on a data directory of the test.
type realCore struct {
	t    *testing.T
	dir  string
	cl   *rpc.Client
	done chan error
	stop context.CancelFunc
}

func startReal(t *testing.T, dir, go2rtc string) *realCore {
	t.Helper()
	log, err := os.OpenFile(filepath.Join(dir, "test.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	r := &realCore{t: t, dir: dir, done: make(chan error, 1), stop: cancel}
	c := config{DataDir: dir, Go2rtc: go2rtc, AI: "off", MediaDir: filepath.Join(dir, "media"), fileVault: true,
		// The test writes little; a nearly full disk must not stop it.
		diskFree: func(string) (uint64, uint64, error) { return 100 << 30, 200 << 30, nil }, ready: func() { close(ready) }}
	go func() {
		r.done <- run(ctx, c, slog.New(slog.NewTextHandler(log, nil)))
		log.Close()
	}()
	select {
	case <-ready:
	case err := <-r.done:
		t.Fatalf("run: %v", err)
	case <-time.After(30 * time.Second):
		t.Fatal("not ready")
	}
	tok, err := ipc.ReadToken(ipc.Config{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := ipc.Dial(ctx, ipc.Config{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	r.cl = rpc.NewClient(conn, nil)
	r.call(rpc.MethodHello, rpc.HelloParams{Proto: 1, Client: "test", Token: tok}, nil)
	return r
}

func (r *realCore) try(m string, p, res any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return r.cl.Call(ctx, m, p, res)
}

func (r *realCore) call(m string, p, res any) {
	r.t.Helper()
	if err := r.try(m, p, res); err != nil {
		r.t.Fatalf("%s: %v", m, err)
	}
}

func (r *realCore) end() error { r.stop(); r.cl.Close(); return <-r.done }

// until waits for n files of a kind on the storage.
func (r *realCore) until(kind string, n int) []offsite.File {
	r.t.Helper()
	var last string
	for end := time.Now().Add(70 * time.Second); time.Now().Before(end); time.Sleep(500 * time.Millisecond) {
		var l rpc.OffsiteFilesResult
		if err := r.try(rpc.MethodOffsiteFiles, rpc.OffsiteFilesParams{Kind: kind}, &l); err != nil {
			last = err.Error()
		} else if len(l.Files) >= n {
			return l.Files
		}
	}
	var i rpc.OffsiteInfo
	r.call(rpc.MethodOffsiteGet, nil, &i)
	r.t.Fatalf("no %d files of kind %s; %s; status %+v", n, kind, last, i.Status)
	return nil
}

// plays downloads a file through the app and has ffmpeg decode all of it.
func (r *realCore) plays(f offsite.File) {
	r.t.Helper()
	var o rpc.OffsiteOpenResult
	r.call(rpc.MethodOffsiteOpen, rpc.OffsiteIDParams{ID: f.ID}, &o)
	res, err := http.Get(o.URL)
	if err != nil {
		r.t.Fatal(err)
	}
	defer res.Body.Close()
	p := filepath.Join(r.t.TempDir(), "clip.mp4")
	w, _ := os.Create(p)
	n, err := io.Copy(w, res.Body)
	w.Close()
	if err != nil || res.StatusCode != 200 {
		r.t.Fatalf("%s: %v", res.Status, err)
	}
	out, err := exec.Command("ffmpeg", "-v", "error", "-i", p, "-f", "null", "-").CombinedOutput()
	if err != nil {
		r.t.Fatalf("ffmpeg: %v %s", err, out)
	}
	r.t.Logf("plays: %s (%d bytes, encrypted %v)", f.Path, n, f.Encrypted)
}

func (r *realCore) event(device string, from, to time.Time) {
	r.t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(r.dir, "core.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		r.t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO events (device_id, channel, kind, raw, start_ms, end_ms) VALUES (?, 1, 'person', 'test', ?, ?)`, device, from.UnixMilli(), to.UnixMilli()); err != nil {
		r.t.Fatal(err)
	}
}

// TestOffsiteReal runs the whole way on a real camera stream and real
// storages on this computer: record, send, lose the computer, restore on a
// new data directory, watch. It needs ffmpeg and
//
//	VNVR_TEST_GO2RTC=path VNVR_TEST_RTSP=rtsp://127.0.0.1:…/cam
//	VNVR_TEST_S3=addr,user,pass,bucket VNVR_TEST_WEBDAV=addr,user,pass
func TestOffsiteReal(t *testing.T) {
	g, cam := os.Getenv("VNVR_TEST_GO2RTC"), os.Getenv("VNVR_TEST_RTSP")
	s3, dav := strings.Split(os.Getenv("VNVR_TEST_S3"), ","), strings.Split(os.Getenv("VNVR_TEST_WEBDAV"), ",")
	if g == "" || cam == "" || len(s3) != 4 || len(dav) != 3 {
		t.Skip("needs go2rtc, a camera and storages")
	}
	tmp := func() string {
		d, err := os.MkdirTemp("", "vnvr") // short: the socket's path has a limit
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(d) })
		return d
	}
	connect := func(r *realCore) {
		r.call(rpc.MethodBackupConnect, rpc.BackupConnectParams{Kind: remote.S3, Params: remote.Params{URL: s3[0], User: s3[1], Password: s3[2], Bucket: s3[3]}}, nil)
		r.call(rpc.MethodBackupConnect, rpc.BackupConnectParams{Kind: remote.WebDAV, Params: remote.Params{URL: dav[0], User: dav[1], Password: dav[2]}}, nil)
	}
	const pass, filePass = "backup passphrase", "password of the files"

	a := startReal(t, tmp(), g)
	connect(a)
	var d rpc.DeviceResult
	a.call(rpc.MethodDevicesAdd, rpc.DevicesAddParams{Vendor: "rtsp", RTSPURL: cam, Name: "Cổng trước"}, &d)
	id := d.Device.ID
	recDir := filepath.Join(a.dir, "rec")
	if err := os.Mkdir(recDir, 0o700); err != nil {
		t.Fatal(err)
	}
	on := true
	a.call(rpc.MethodRecordingConfigSet, rpc.RecordingConfigSetParams{Enabled: &on, Dir: &recDir}, nil)

	c := offsite.DefaultConfig()
	c.Enabled, c.Drive, c.Everyday = true, remote.S3, true
	a.call(rpc.MethodOffsiteSet, rpc.OffsiteSetParams{Config: c}, nil)
	a.call(rpc.MethodRecordingSettingsSet, rpc.RecordingSettingsSetParams{DeviceID: id, Channel: 1, Enabled: true, Mode: "continuous"}, nil)
	// Long enough on disk for a clip of 3 seconds with what goes around it.
	began := time.Now()
	for long := time.Duration(0); long < 14*time.Second; time.Sleep(time.Second) {
		var l rpc.RecordingListResult
		a.call(rpc.MethodRecordingList, rpc.RecordingListParams{DeviceID: id, Channel: 1, From: began.Add(-time.Minute), To: time.Now()}, &l)
		if len(l.Files) > 0 {
			long = l.Files[0].End.Sub(l.Files[0].Start)
		}
		if time.Since(began) > 50*time.Second {
			b, _ := os.ReadFile(filepath.Join(a.dir, "test.log"))
			t.Fatalf("nothing is recorded: %+v\n%s", l, b[max(0, len(b)-3000):])
		}
	}
	now := time.Now()
	a.event(id, now.Add(-6*time.Second), now.Add(-3*time.Second))
	plain := a.until("clip", 1)[0]
	if plain.Encrypted {
		t.Fatal("encrypted without being asked")
	}
	a.plays(plain)
	// Recording off closes the file; it then goes up whole.
	a.call(rpc.MethodRecordingSettingsSet, rpc.RecordingSettingsSetParams{DeviceID: id, Channel: 1, Enabled: false}, nil)
	whole := a.until("recording", 1)[0]
	a.plays(whole)

	// Another storage, encrypted this time.
	c.Drive, c.Everyday, c.Encrypt = remote.WebDAV, false, true
	pw := filePass
	a.call(rpc.MethodOffsiteSet, rpc.OffsiteSetParams{Config: c, Password: &pw}, nil)
	// Later than the first clip reaches: what was sent is not sent twice.
	if whole.End.Sub(plain.End) < 20*time.Second {
		t.Fatalf("the recording is too short for a second clip: %v", whole.End.Sub(plain.End))
	}
	a.event(id, whole.End.Add(-12*time.Second), whole.End.Add(-10*time.Second))
	secret := a.until("clip", 1)[0]
	if !secret.Encrypted {
		t.Fatal("not encrypted")
	}
	a.plays(secret)

	bp := pass
	bc := backup.DefaultConfig()
	bc.Folder = tmp()
	a.call(rpc.MethodBackupSet, rpc.BackupSetParams{Config: bc, Passphrase: &bp}, nil)
	a.call(rpc.MethodBackupRun, nil, nil)
	saved, _ := filepath.Glob(filepath.Join(bc.Folder, "*.vnvrbak"))
	if len(saved) != 1 {
		t.Fatalf("backups: %v", saved)
	}
	if err := a.end(); err != nil {
		t.Fatal(err)
	}

	// The computer is gone. A new one is restored from the backup.
	b := startReal(t, tmp(), g)
	b.call(rpc.MethodBackupRestore, rpc.BackupFileParams{Path: saved[0], Passphrase: pass}, nil)
	if err := <-b.done; !errors.Is(err, errRestart) {
		t.Fatal(err)
	}
	b.cl.Close()
	b = startReal(t, b.dir, g)
	connect(b)
	var i rpc.OffsiteInfo
	b.call(rpc.MethodOffsiteGet, nil, &i)
	if i.Config.Drive != remote.WebDAV || !i.Config.Encrypt || !i.HasPassword {
		t.Fatalf("restored: %+v", i)
	}
	var sc rpc.OffsiteScanResult
	b.call(rpc.MethodOffsiteScan, nil, &sc)
	b.plays(b.until("clip", 1)[0])
	c = i.Config
	c.Drive, c.Encrypt = remote.S3, false
	b.call(rpc.MethodOffsiteSet, rpc.OffsiteSetParams{Config: c}, nil)
	b.call(rpc.MethodOffsiteScan, nil, &sc)
	b.plays(b.until("clip", 1)[0])
	b.plays(b.until("recording", 1)[0])
	if err := b.end(); err != nil {
		t.Fatal(err)
	}

	// No backup at all: only the storage and the password.
	n := startReal(t, tmp(), g)
	connect(n)
	c = offsite.DefaultConfig()
	c.Drive = remote.WebDAV
	n.call(rpc.MethodOffsiteSet, rpc.OffsiteSetParams{Config: c}, nil)
	n.call(rpc.MethodOffsiteScan, nil, &sc)
	f := n.until("", 1)[0]
	if !f.Locked || f.Mine {
		t.Fatalf("%+v", f)
	}
	if err := n.try(rpc.MethodOffsiteUnlock, rpc.OffsiteUnlockParams{Password: "not this one"}, nil); err == nil {
		t.Fatal("a wrong password opened the files")
	}
	n.call(rpc.MethodOffsiteUnlock, rpc.OffsiteUnlockParams{Password: filePass}, nil)
	f = n.until("", 1)[0]
	if f.Camera != "Cổng trước" {
		t.Fatalf("name after unlocking: %+v", f)
	}
	n.plays(f)
	if err := n.try(rpc.MethodOffsiteDelete, rpc.OffsiteDeleteParams{IDs: []int64{f.ID}}, nil); err == nil {
		t.Fatal("deleted a file of another computer")
	}
	if err := n.end(); err != nil {
		t.Fatal(err)
	}
}
