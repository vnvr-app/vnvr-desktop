package devtools

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// fake is a device that logs in with one password at one address.
type fake struct {
	mu       sync.Mutex
	vendor   model.Vendor
	host     string
	password string
	mac      string
	probeErr error // returned by every probe when set
	takePW   bool  // ChangePassword changes the password it accepts
	moveTo   string
}

func (f *fake) Vendor() model.Vendor { return f.vendor }
func (f *fake) Probe(_ context.Context, t drivers.Target) (*model.DeviceInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.probeErr != nil {
		return nil, f.probeErr
	}
	if t.Host != f.host {
		return nil, drivers.ErrUnreachable
	}
	if t.Creds.Password != f.password {
		return nil, drivers.ErrAuth
	}
	return &model.DeviceInfo{Vendor: f.vendor, Model: "M"}, nil
}
func (f *fake) Channels(context.Context, drivers.Target) ([]model.Channel, error) { return nil, nil }
func (f *fake) LiveSource(drivers.Target, int, model.StreamKind) (string, error)  { return "", nil }
func (f *fake) Snapshot(context.Context, drivers.Target, int) ([]byte, error)     { return nil, nil }
func (f *fake) ChangePassword(_ context.Context, _ drivers.Target, pw string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.takePW {
		f.password = pw
	}
	return nil
}
func (f *fake) Network(_ context.Context, _ drivers.Target) (drivers.NetConfig, error) {
	return drivers.NetConfig{Address: f.host, Mask: "255.255.255.0", MAC: f.mac}, nil
}
func (f *fake) SetNetwork(_ context.Context, _ drivers.Target, n drivers.NetConfig) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.moveTo != "" {
		f.host = f.moveTo
		return drivers.ErrUnreachable // the connection drops as it moves
	}
	return nil
}

var fast = Timing{Probe: time.Second, Every: 5 * time.Millisecond}

func target(host, pw string) drivers.Target {
	return drivers.Target{Host: host, Creds: model.Credentials{Username: "admin", Password: pw}}
}

func TestChangePassword(t *testing.T) {
	ctx := context.Background()
	f := &fake{host: "10.0.0.2", password: "Old-pass1", takePW: true}
	if err := ChangePassword(ctx, f, target("10.0.0.2", "Old-pass1"), "short", fast); err == nil {
		t.Fatal("short password accepted")
	} else if inv := (*Invalid)(nil); !errors.As(err, &inv) {
		t.Fatalf("want Invalid, got %v", err)
	}
	if err := ChangePassword(ctx, f, target("10.0.0.2", "Old-pass1"), "Old-pass1", fast); err == nil {
		t.Fatal("same password accepted")
	}
	if err := ChangePassword(ctx, f, target("10.0.0.2", "Old-pass1"), "New-pass2", fast); err != nil {
		t.Fatalf("change: %v", err)
	}
	g := &fake{host: "10.0.0.2", password: "Old-pass1"} // answers, keeps the old password
	if err := ChangePassword(ctx, g, target("10.0.0.2", "Old-pass1"), "New-pass2", fast); !errors.Is(err, ErrNotAccepted) {
		t.Fatalf("want ErrNotAccepted, got %v", err)
	}
}

func TestPasswordProblem(t *testing.T) {
	for pw, bad := range map[string]bool{
		"abcdefgh": true, "abcdefg1": false, "Admin-123": true, "ab cdefg1": true,
		"Ổn-định123": true, "abcdefghijklmnopqrstuvwxyz1234567": true,
	} {
		if got := PasswordProblem(pw, "admin") != ""; got != bad {
			t.Errorf("%q: problem=%v, want %v", pw, got, bad)
		}
	}
}

func TestReadNetworkMAC(t *testing.T) {
	f := &fake{host: "192.168.1.64", mac: "AA:BB:CC:00:11:22"}
	tg := target("192.168.1.64", "")
	if _, err := ReadNetwork(context.Background(), f, tg, "aa-bb-cc-00-11-22", fast); err != nil {
		t.Fatalf("same MAC refused: %v", err)
	}
	if _, err := ReadNetwork(context.Background(), f, tg, "aabbcc001133", fast); !errors.Is(err, ErrOtherDevice) {
		t.Fatalf("want ErrOtherDevice, got %v", err)
	}
	if _, err := ReadNetwork(context.Background(), f, tg, "", fast); err != nil {
		t.Fatalf("no MAC: %v", err)
	}
}

func TestApplyAndFollow(t *testing.T) {
	ctx := context.Background()
	f := &fake{host: "192.168.1.64", password: "p", moveTo: "192.168.1.20"}
	tg := target("192.168.1.64", "p")
	if err := ApplyNetwork(ctx, f, tg, drivers.NetConfig{Address: "192.168.1.20"}, fast); err != nil {
		t.Fatalf("a device that drops while moving is not an error: %v", err)
	}
	r, err := Follow(ctx, FollowSpec{FromHost: "192.168.1.64", Host: "192.168.1.20",
		Answers: Answers(f, tg, time.Second), Every: fast.Every, Timeout: time.Second})
	if err != nil || r.State != StateBack || r.Host != "192.168.1.20" {
		t.Fatalf("back: %+v %v", r, err)
	}
}

func TestFollowUnchangedAndLost(t *testing.T) {
	ctx := context.Background()
	f := &fake{host: "192.168.1.64", password: "p"}
	tg := target("192.168.1.64", "p")
	r, _ := Follow(ctx, FollowSpec{FromHost: "192.168.1.64", Host: "192.168.1.20",
		Answers: Answers(f, tg, time.Second), Every: 5 * time.Millisecond, Timeout: 60 * time.Millisecond})
	if r.State != StateUnchanged || r.Host != "192.168.1.64" {
		t.Fatalf("unchanged: %+v", r)
	}
	f.host = "10.9.9.9"
	r, _ = Follow(ctx, FollowSpec{FromHost: "192.168.1.64", Host: "192.168.1.20",
		Answers: Answers(f, tg, time.Second), Every: 5 * time.Millisecond, Timeout: 40 * time.Millisecond})
	if r.State != StateLost || r.Host != "192.168.1.20" {
		t.Fatalf("lost keeps the new address: %+v", r)
	}
	r, _ = Follow(ctx, FollowSpec{FromHost: "192.168.1.64", Reboot: true, Host: "192.168.1.64",
		Answers: Answers(f, tg, time.Second), Every: 5 * time.Millisecond, Timeout: 40 * time.Millisecond})
	if r.State != StateLost || r.Host != "192.168.1.64" {
		t.Fatalf("lost after restart keeps the old address: %+v", r)
	}
}

func TestFollowRebootGrace(t *testing.T) {
	// The device never goes down: during the grace period an answer is not
	// "back"; after it, it is.
	f := &fake{host: "192.168.1.64", password: "p"}
	start := time.Now()
	r, _ := Follow(context.Background(), FollowSpec{FromHost: "192.168.1.64", Host: "192.168.1.64", Reboot: true,
		Answers: Answers(f, target("", "p"), time.Second), Every: 5 * time.Millisecond, Timeout: 200 * time.Millisecond})
	if r.State != StateBack || time.Since(start) < 50*time.Millisecond {
		t.Fatalf("grace: %+v after %v", r, time.Since(start))
	}
}

func TestFollowDHCPFind(t *testing.T) {
	f := &fake{host: "192.168.1.77", password: "p"}
	r, _ := Follow(context.Background(), FollowSpec{FromHost: "192.168.1.64",
		Find:    func(context.Context) string { return "192.168.1.77" },
		Answers: Answers(f, target("", "p"), time.Second), Every: 5 * time.Millisecond, Timeout: time.Second})
	if r.State != StateBack || r.Host != "192.168.1.77" {
		t.Fatalf("dhcp: %+v", r)
	}
}

func TestFollowContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Follow(ctx, FollowSpec{Host: "x", Answers: func(context.Context, string, int) bool { return false }}); err == nil {
		t.Fatal("want ctx error")
	}
}

func TestDetect(t *testing.T) {
	ctx := context.Background()
	hik := &fake{vendor: model.VendorHikvision, probeErr: drivers.ErrUnsupported}
	dah := &fake{vendor: model.VendorDahua, host: "10.0.0.2", password: "p"}
	drv, info, err := Detect(ctx, target("10.0.0.2", "p"), []drivers.Driver{hik, dah}, fast)
	if err != nil || drv != dah || info.Vendor != model.VendorDahua {
		t.Fatalf("detect: %v %v %v", drv, info, err)
	}
	// A wrong login stops the search and is the error reported.
	onv := &fake{vendor: model.VendorONVIF, host: "10.0.0.2", password: "x"}
	_, _, err = Detect(ctx, target("10.0.0.2", "bad"), []drivers.Driver{hik, &fake{vendor: model.VendorDahua, probeErr: drivers.ErrAuth}, onv}, fast)
	if !errors.Is(err, drivers.ErrAuth) {
		t.Fatalf("want ErrAuth, got %v", err)
	}
	if _, _, err := Detect(ctx, target("10.0.0.2", "p"), nil, fast); !errors.Is(err, drivers.ErrUnsupported) {
		t.Fatalf("no candidates: %v", err)
	}
}

func TestCheckName(t *testing.T) {
	if CheckName("Cổng trước").OK != true || CheckName("").OK || CheckName("a<b").OK {
		t.Fatal("name rules")
	}
	if !CheckChannelTitle("Kho's 1").OK || CheckName("Kho's 1").OK {
		t.Fatal("an apostrophe is fine in a channel title, not in a device name")
	}
}
