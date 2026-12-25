package hub

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/cloud"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// fakeAccount is VNVR Cloud as a Hub sees it: a licence once signed in.
type fakeAccount struct {
	mu     sync.Mutex
	signed bool
	calls  int
	outs   []bool
	down   bool
	old    bool
}

func (a *fakeAccount) FreeLicence(_ context.Context, key ed25519.PrivateKey) (string, string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	if a.old {
		return "", "", cloud.ErrUpgradeRequired
	}
	if !a.signed {
		return "", "", cloud.ErrLoginRequired
	}
	p, _ := json.Marshal(proto.Licence{ID: "f1", Hub: proto.ID(key.Public().(ed25519.PublicKey)),
		Plan: "free", Expires: time.Now().Add(30 * 24 * time.Hour).Unix()})
	return "vnvr1." + base64.RawURLEncoding.EncodeToString(p) + "." +
		base64.RawURLEncoding.EncodeToString(make([]byte, 64)), "a@example.com", nil
}

func (a *fakeAccount) LoginStart(context.Context, ed25519.PrivateKey, string) (cloud.Login, error) {
	return cloud.Login{URL: "https://api.test/login?id=x", Code: "BCDF-GHJK", Expires: time.Now().Add(time.Minute)}, nil
}

func (a *fakeAccount) SignOut(_ context.Context, _ ed25519.PrivateKey, del bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.down {
		return errors.New("down")
	}
	a.signed, a.outs = false, append(a.outs, del)
	return nil
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("waiting for " + what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSignInThenLicence(t *testing.T) {
	acc := &fakeAccount{}
	s, fs, _ := newServiceWith(t, func(o *Options) { o.Account, o.LoginPoll = acc, 5*time.Millisecond })
	_, key, _ := ed25519.GenerateKey(nil)
	s.mu.Lock()
	s.hubKey, s.role = key, rpc.RoleHub
	s.relay = rpc.RelayConfig{Mode: rpc.RelayCloud, URL: "wss://relay.test"}
	s.mu.Unlock()
	licence := func() string {
		fs.mu.Lock()
		defer fs.mu.Unlock()
		return fs.licence
	}

	relayURL := func() string {
		fs.mu.Lock()
		defer fs.mu.Unlock()
		return fs.started
	}
	s.mu.Lock()
	s.started = true
	s.mu.Unlock()
	s.apply()
	if u := relayURL(); u != "" {
		t.Fatalf("signed out, but connected to %q", u)
	}
	if a := s.Cloud().Account; a == nil || a.Email != "" || licence() != "" {
		t.Fatalf("before signing in: %+v, %q", a, licence())
	}
	if _, err := s.loginStart(context.Background(), nil, nil); err != nil {
		t.Fatal(err)
	}
	if a := s.Cloud().Account; a.Login == nil || a.Login.Code != "BCDF-GHJK" {
		t.Fatalf("no sign-in under way: %+v", a)
	}
	acc.mu.Lock()
	acc.signed = true
	acc.mu.Unlock()
	waitFor(t, "the licence", func() bool { return licence() != "" })
	waitFor(t, "the relay", func() bool { return relayURL() == "wss://relay.test" })
	waitFor(t, "the account", func() bool {
		a := s.Cloud().Account
		return a.Email == "a@example.com" && a.Login == nil
	})

	out := json.RawMessage(`{"delete":true}`)
	acc.down = true
	if _, err := s.signOut(context.Background(), nil, out); err == nil || s.Cloud().Account.Email == "" {
		t.Fatal("signed out although the server never heard of it")
	}
	acc.down = false
	if _, err := s.signOut(context.Background(), nil, out); err != nil {
		t.Fatal(err)
	}
	if a := s.Cloud().Account; a.Email != "" || licence() != "" || len(acc.outs) != 1 || !acc.outs[0] {
		t.Fatalf("after signing out: %+v, %q, %v", a, licence(), acc.outs)
	}
}

// TestSignInTurnsCloudOn: a Hub saved as LAN only goes to VNVR Cloud when
// someone signs in.
func TestSignInTurnsCloudOn(t *testing.T) {
	old := DefaultCloudRelay
	DefaultCloudRelay = "wss://relay.test"
	t.Cleanup(func() { DefaultCloudRelay = old })
	acc := &fakeAccount{}
	s, _, _ := newServiceWith(t, func(o *Options) { o.Account, o.LoginPoll = acc, 5*time.Millisecond })
	s.mu.Lock()
	s.role, s.relay = rpc.RoleHub, rpc.RelayConfig{Mode: rpc.RelayLAN}
	s.mu.Unlock()
	if _, err := s.loginStart(context.Background(), nil, nil); err != nil {
		t.Fatal(err)
	}
	acc.mu.Lock()
	acc.signed = true
	acc.mu.Unlock()
	waitFor(t, "VNVR Cloud", func() bool { return s.Cloud().RelayMode == rpc.RelayCloud })
}

// TestExpiredLicenceReplaced: a bought licence that expires while the Hub
// runs gives way to the free one without a restart.
func TestExpiredLicenceReplaced(t *testing.T) {
	s, fs, _ := newServiceWith(t, nil)
	_, key, _ := ed25519.GenerateKey(nil)
	token := func(expires time.Time) string {
		p, _ := json.Marshal(proto.Licence{ID: "l", Hub: proto.ID(key.Public().(ed25519.PublicKey)), Expires: expires.Unix()})
		return "vnvr1." + base64.RawURLEncoding.EncodeToString(p) + "." +
			base64.RawURLEncoding.EncodeToString(make([]byte, 64))
	}
	paid, free := token(time.Now().Add(-time.Minute)), token(time.Now().Add(time.Hour))
	s.mu.Lock()
	s.started, s.hubKey, s.role = true, key, rpc.RoleHub
	s.relay = rpc.RelayConfig{Mode: rpc.RelayCloud, URL: "wss://relay.test"}
	s.licence, s.free, s.sentLicence = paid, free, paid
	s.mu.Unlock()
	s.refreshLicence()
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if fs.licence != free {
		t.Fatalf("relay got %q", fs.licence)
	}
}

// TestDailyCheck: a signed-in Hub asks every day, keeps the licence it has
// while the answer is the same account, and leaves once it was signed out on
// vnvr.app.
func TestDailyCheck(t *testing.T) {
	acc := &fakeAccount{signed: true}
	s, fs, _ := newServiceWith(t, func(o *Options) { o.Account = acc })
	_, key, _ := ed25519.GenerateKey(nil)
	s.mu.Lock()
	s.hubKey, s.role, s.started = key, rpc.RoleHub, true
	s.relay = rpc.RelayConfig{Mode: rpc.RelayCloud, URL: "wss://relay.test"}
	s.mu.Unlock()
	calls := func() int {
		acc.mu.Lock()
		defer acc.mu.Unlock()
		return acc.calls
	}
	idle := func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return !s.registering
	}
	due := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.registerAt = time.Time{}
	}

	s.register()
	waitFor(t, "the account", func() bool { return idle() && s.Cloud().Account.Email != "" })
	s.mu.Lock()
	first, next := s.free, s.registerAt.Sub(s.now())
	s.mu.Unlock()
	if next < 23*time.Hour || next > 24*time.Hour {
		t.Fatalf("next check in %v", next)
	}
	s.register()
	if n := calls(); n != 1 {
		t.Fatalf("asked again too soon: %d", n)
	}

	due()
	s.register()
	waitFor(t, "the daily check", func() bool { return calls() == 2 && idle() })
	s.mu.Lock()
	kept := s.free == first
	s.mu.Unlock()
	if !kept {
		t.Fatal("the licence in use was replaced although it is not due")
	}

	acc.mu.Lock()
	acc.signed = false // signed out on the account page
	acc.mu.Unlock()
	due()
	s.register()
	waitFor(t, "the Hub to leave", func() bool {
		email := s.Cloud().Account.Email // before fs.mu: Cloud asks fs too
		fs.mu.Lock()
		defer fs.mu.Unlock()
		return email == "" && fs.started == "" && fs.licence == ""
	})
}

// TestRequiredUpdate: a version VNVR Cloud no longer serves loses its licence
// and keeps the account.
func TestRequiredUpdate(t *testing.T) {
	acc := &fakeAccount{signed: true}
	s, fs, _ := newServiceWith(t, func(o *Options) { o.Account = acc })
	_, key, _ := ed25519.GenerateKey(nil)
	s.mu.Lock()
	s.hubKey, s.role, s.started = key, rpc.RoleHub, true
	s.relay = rpc.RelayConfig{Mode: rpc.RelayCloud, URL: "wss://relay.test"}
	s.mu.Unlock()
	licensed := func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.free != ""
	}
	s.register()
	waitFor(t, "the licence", licensed)

	acc.mu.Lock()
	acc.old = true
	acc.mu.Unlock()
	s.mu.Lock()
	s.registerAt = time.Time{}
	s.mu.Unlock()
	s.register()
	waitFor(t, "the licence to go", func() bool {
		email := s.Cloud().Account.Email // before fs.mu: Cloud asks fs too
		fs.mu.Lock()
		defer fs.mu.Unlock()
		return !licensed() && fs.licence == "" && email != ""
	})
}
