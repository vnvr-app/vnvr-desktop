package backup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/backup/remote"
)

type fakeDrive struct {
	files map[string][]byte
	fail  error
}

func (d *fakeDrive) Account(context.Context) (string, error) { return "an@example.com", nil }
func (d *fakeDrive) List(context.Context) ([]remote.File, error) {
	var out []remote.File
	for n, b := range d.files {
		out = append(out, remote.File{ID: "id-" + n, Name: n, Size: int64(len(b))})
	}
	return out, nil
}
func (d *fakeDrive) Upload(_ context.Context, name string, r io.ReaderAt, size int64) error {
	if d.fail != nil {
		return d.fail
	}
	b, err := io.ReadAll(io.NewSectionReader(r, 0, size))
	d.files[name] = b
	return err
}
func (d *fakeDrive) Download(_ context.Context, f remote.File, w io.Writer) error {
	_, err := io.Copy(w, bytes.NewReader(d.files[f.Name]))
	return err
}
func (d *fakeDrive) Delete(_ context.Context, f remote.File) error {
	delete(d.files, f.Name)
	return nil
}

func TestCloudOnly(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	pass := "đúng mật khẩu"
	d := &fakeDrive{files: map[string][]byte{"other.txt": []byte("x"), "vnvr-backup-other-pc-20200101-000000.vnvrbak": []byte("theirs")}}
	e.svc.Open = func(remote.Kind, remote.Saved) (remote.Target, error) { return d, nil }
	// Nowhere to go: refused.
	cfg := Config{Enabled: true, Schedule: "daily", Time: "02:30", Keep: 2}
	if _, err := e.svc.Set(ctx, cfg, &pass); err == nil {
		t.Fatal("enabled with no destination")
	}
	if err := e.svc.Connect(ctx, remote.WebDAV, remote.Params{URL: "https://x", Password: "p"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Set(ctx, cfg, &pass); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if _, err := e.svc.RunNow(ctx); err != nil {
			t.Fatal(err)
		}
		e.svc.Upload(ctx)
		e.now = e.now.Add(24 * time.Hour)
	}
	// Two of this installation's, the other computer's and the stranger file.
	if len(d.files) != 4 {
		t.Fatalf("drive holds %d files", len(d.files))
	}
	out := filepath.Join(e.data, "backups", "outbox")
	if n := len(List(out, "")); n != outboxKeep {
		t.Fatal("outbox", n)
	}
	// A failed upload is retried without making another backup.
	d.fail = errors.New("offline")
	res, err := e.svc.RunNow(ctx)
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Upload(ctx)
	c := cloudOf(e.svc, remote.WebDAV)
	if c.Failures != 1 || c.Pending != res.Path || c.Error != "offline" || !c.RetryAt.After(e.now) {
		t.Fatalf("state %+v", c)
	}
	d.fail = nil
	e.svc.Upload(ctx) // not due yet
	if cloudOf(e.svc, remote.WebDAV).Pending == "" {
		t.Fatal("retried early")
	}
	e.now = e.now.Add(time.Hour)
	e.svc.Upload(ctx)
	c = cloudOf(e.svc, remote.WebDAV)
	if c.Pending != "" || c.Error != "" || c.Failures != 0 {
		t.Fatalf("after retry %+v", c)
	}
	// A lost sign-in stops retrying and tells the user.
	d.fail = remote.ErrReconnect
	if _, err := e.svc.RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	e.svc.Upload(ctx)
	if _, bad := e.svc.DriveFailing(ctx); !bad || !cloudOf(e.svc, remote.WebDAV).Reconnect {
		t.Fatal("reconnect not reported")
	}
	d.fail = nil

	// Restore: the file comes back as it went.
	files, err := e.svc.RemoteFiles(ctx, remote.WebDAV)
	if err != nil || len(files) != 3 {
		t.Fatal(err, files)
	}
	var id string
	for n := range d.files {
		if name, _, _ := e.svc.remoteName(res.Path); n == name {
			id = "id-" + n
		}
	}
	p, err := e.svc.Fetch(ctx, remote.WebDAV, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(p, pass); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Fetch(ctx, remote.WebDAV, "id-other.txt"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("fetched a stranger", err)
	}

	// The connection is never inside a backup.
	if _, err := e.v.Get(remote.VaultKey(remote.WebDAV)); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Disconnect(ctx, remote.WebDAV); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.svc.Config(ctx); got.Enabled {
		t.Fatal("still enabled with nowhere to go")
	}
}

func cloudOf(s *Service, k remote.Kind) Cloud {
	for _, c := range s.Clouds(context.Background()) {
		if c.Kind == k {
			return c
		}
	}
	return Cloud{}
}

// A computer with the same name is not "this computer".
func TestSameNameIsNotOurs(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	pass := "đúng mật khẩu"
	twin := FilePrefix("Văn phòng Mac") + "20200101-000000" + Ext
	other := FilePrefix("Văn phòng Mac") + "0badc0de-20200101-000000" + Ext
	d := &fakeDrive{files: map[string][]byte{twin: []byte("a"), other: []byte("b")}}
	e.svc.Open = func(remote.Kind, remote.Saved) (remote.Target, error) { return d, nil }
	if err := e.svc.Connect(ctx, remote.WebDAV, remote.Params{URL: "https://x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Set(ctx, Config{Enabled: true, Schedule: "daily", Time: "02:30", Keep: 1}, &pass); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, err := e.svc.RunNow(ctx); err != nil {
			t.Fatal(err)
		}
		e.svc.Upload(ctx)
		e.now = e.now.Add(24 * time.Hour)
	}
	if d.files[twin] == nil || d.files[other] == nil || len(d.files) != 3 {
		t.Fatalf("%v", len(d.files))
	}
}

type cutDrive struct{ fakeDrive }

func (d *cutDrive) Upload(_ context.Context, name string, _ io.ReaderAt, _ int64) error {
	d.files[name] = []byte("half")
	return nil
}

func TestTruncatedUploadRemovesNothing(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	pass := "đúng mật khẩu"
	d := &cutDrive{fakeDrive{files: map[string][]byte{}}}
	e.svc.Open = func(remote.Kind, remote.Saved) (remote.Target, error) { return d, nil }
	if err := e.svc.Connect(ctx, remote.WebDAV, remote.Params{URL: "https://x"}); err != nil {
		t.Fatal(err)
	}
	_, prefix, _ := e.svc.remoteName("x")
	good := prefix + "20200101-000000" + Ext
	d.files[good] = []byte("good")
	if _, err := e.svc.Set(ctx, Config{Enabled: true, Schedule: "daily", Time: "02:30", Keep: 1}, &pass); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	e.svc.Upload(ctx)
	if d.files[good] == nil || cloudOf(e.svc, remote.WebDAV).Failures != 1 {
		t.Fatal("older copy removed after a cut upload")
	}
}

type slowDrive struct {
	fakeDrive
	started chan struct{}
}

func (d *slowDrive) Upload(ctx context.Context, _ string, _ io.ReaderAt, _ int64) error {
	close(d.started)
	<-ctx.Done()
	return ctx.Err()
}

func TestDisconnectStopsUpload(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	pass := "đúng mật khẩu"
	d := &slowDrive{fakeDrive{files: map[string][]byte{}}, make(chan struct{})}
	e.svc.Open = func(remote.Kind, remote.Saved) (remote.Target, error) { return d, nil }
	if err := e.svc.Connect(ctx, remote.WebDAV, remote.Params{URL: "https://x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Set(ctx, Config{Enabled: true, Schedule: "daily", Time: "02:30", Keep: 2}, &pass); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { e.svc.Upload(ctx); close(done) }()
	<-d.started
	if err := e.svc.Disconnect(ctx, remote.WebDAV); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("upload not stopped")
	}
	if c := cloudOf(e.svc, remote.WebDAV); c.Connected || c.Error != "" {
		t.Fatalf("%+v", c)
	}
}

func TestTurnOffWithFolderGone(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	pass := "đúng mật khẩu"
	dir := filepath.Join(t.TempDir(), "usb", "VNVR")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	c := Config{Enabled: true, Folder: dir, Schedule: "daily", Time: "02:30", Keep: 3}
	if _, err := e.svc.Set(ctx, c, &pass); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Dir(dir)); err != nil {
		t.Fatal(err)
	}
	c.Enabled = false
	if _, err := e.svc.Set(ctx, c, nil); err != nil {
		t.Fatal(err)
	}
}
