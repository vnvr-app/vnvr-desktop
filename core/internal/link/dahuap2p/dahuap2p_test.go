package dahuap2p

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/blackjid/dahua-p2p/dh"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/link"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// No network: listeners only, the tunnel is opened on the first connection.
func TestEndpointLifecycle(t *testing.T) {
	m := New(nil)
	defer m.Close()
	c := model.Credentials{Username: "admin", Password: "x"}

	if _, _, err := m.Endpoint("bad serial", c); err == nil {
		t.Fatal("invalid serial accepted")
	}
	hp, rp, err := m.Endpoint("ABCD1234EFGH5678", c)
	if err != nil || hp == 0 || rp == 0 || hp == rp {
		t.Fatalf("ports %d %d %v", hp, rp, err)
	}
	// Same device, any case: same ports, so go2rtc sources stay valid.
	if hp2, rp2, _ := m.Endpoint("abcd1234efgh5678", c); hp2 != hp || rp2 != rp {
		t.Fatalf("ports changed: %d %d", hp2, rp2)
	}
	// (Connecting would start a real handshake with Dahua's cloud: not here.)

	m.Forget("abcd1234efgh5678")
	if conn, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(hp), 200*time.Millisecond); err == nil {
		conn.Close()
		t.Fatal("listener still open after Forget")
	}

	m.Close()
	if _, _, err := m.Endpoint("ABCD1234EFGH5678", c); err != ErrClosed {
		t.Fatalf("after Close: %v", err)
	}
}

// A service that refuses the device is told apart from a network that blocks it.
func TestCheckErrors(t *testing.T) {
	refused := checkErr(fmt.Errorf("%w: Not Found", dh.ErrChannelRefused))
	if !errors.Is(refused, link.ErrRefused) || !errors.Is(refused, link.ErrNoPath) {
		t.Fatalf("refused: %v", refused)
	}
	if err := checkErr(dh.ErrTimeout); errors.Is(err, link.ErrRefused) || !errors.Is(err, link.ErrNoPath) {
		t.Fatalf("timeout: %v", err)
	}
	if err := checkErr(dh.ErrDeviceNotFound); !errors.Is(err, link.ErrNotFound) {
		t.Fatalf("not found: %v", err)
	}
}

// The login goes first; only silence leads to asking without it, and a refusal
// ends the attempt.
func TestHandshakeLoginOrder(t *testing.T) {
	silent := fmt.Errorf("%w: timeout", dh.ErrNoAnswerToLogin)
	wrong := &dh.RefusedError{Reason: "DevPwd_InvalidDigest", LoginSent: true}
	salt := &dh.RefusedError{Reason: "DevPwd_InvalidSalt"}
	for _, c := range []struct {
		name    string
		known   way
		answers []error
		tries   string // L: with the login, n: without
		worked  way
		err     error
	}{
		{"takes the login", wayUnknown, []error{nil}, "L", wayLogin, nil},
		{"one lost packet", wayUnknown, []error{dh.ErrTimeout, nil}, "LL", wayLogin, nil},
		{"silent twice after a sign of life", wayUnknown, []error{dh.ErrTimeout, dh.ErrTimeout, nil}, "LLn", wayNoLogin, nil},
		{"wrong password", wayUnknown, []error{wrong}, "L", wayUnknown, drivers.ErrAuth},
		{"never answers the login", wayUnknown, []error{silent, nil}, "Ln", wayNoLogin, nil},
		{"silent for 30 s after it", wayUnknown, []error{silent, silent, silent, nil}, "Lnnn", wayNoLogin, nil},
		{"offline", wayUnknown, []error{silent, silent, silent, silent}, "Lnnn", wayUnknown, link.ErrLogin},
		{"silent, then wants the login", wayUnknown, []error{silent, salt, nil}, "LnL", wayLogin, nil},
		{"known to take it, offline", wayLogin, []error{silent, silent, silent}, "LLL", wayLogin, link.ErrLogin},
		{"known not to answer it", wayNoLogin, []error{nil}, "n", wayNoLogin, nil},
		{"known not to, now it does", wayNoLogin, []error{silent, silent, nil}, "nnL", wayLogin, nil},
		{"known not to, now wants it", wayNoLogin, []error{salt, nil}, "nL", wayLogin, nil},
		// The order of 0.9.0, for the devices it worked with.
		{"before: open", wayBefore, []error{nil}, "n", wayNoLogin, nil},
		{"before: wants the login", wayBefore, []error{salt, nil}, "nL", wayLogin, nil},
		{"before: one lost packet", wayBefore, []error{silent, nil}, "nn", wayNoLogin, nil},
		{"before: silent", wayBefore, []error{silent, silent, silent}, "nnL", wayBefore, link.ErrLogin},
		{"before: refuses both", wayBefore, []error{salt, &dh.RefusedError{Reason: "DevPwd_InvalidSalt", LoginSent: true}}, "nL", wayBefore, link.ErrSignIn},
		{"unknown serial", wayUnknown, []error{dh.ErrDeviceNotFound}, "L", wayUnknown, link.ErrNotFound},
	} {
		tries := ""
		_, worked, err := handshake(c.known, func(login bool) (int, error) {
			if login {
				tries += "L"
			} else {
				tries += "n"
			}
			return 0, c.answers[len(tries)-1]
		})
		if err != nil {
			err = checkErr(err)
		}
		if tries != c.tries || worked != c.worked || !errors.Is(err, c.err) {
			t.Errorf("%s: tries %s, worked %q, err %v", c.name, tries, worked, err)
		}
	}
	if err := checkErr(salt); errors.Is(err, drivers.ErrAuth) {
		t.Errorf("blamed on the password: %v", err)
	}
	if err := checkErr(&dh.RefusedError{Reason: "DevPwd_AccountLocked", LoginSent: true}); !errors.Is(err, drivers.ErrLocked) {
		t.Errorf("locked: %v", err)
	}
}

// What worked survives a restart, without the serial number in the file; a
// device that refused is left alone for a while.
func TestWays(t *testing.T) {
	const serial = "ABCD1234EFGH5678"
	path := filepath.Join(t.TempDir(), "p2p-ways.json")
	w := newWays()
	w.load(path)
	if err := w.learn(serial, wayNoLogin); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); len(b) == 0 || strings.Contains(string(b), serial) {
		t.Fatalf("file: %s", b)
	}
	w = newWays()
	w.load(path)
	now := time.Now()
	w.now = func() time.Time { return now }
	if got, err := w.get(strings.ToLower(serial), false); got != wayNoLogin || err != nil {
		t.Fatalf("after a restart: %q, %v", got, err)
	}
	if got, _ := w.get("OTHER12345678", false); got != wayBefore {
		t.Fatalf("a device of an earlier version: %q", got)
	}
	if got, _ := w.get("OTHER12345678", true); got != wayUnknown {
		t.Fatalf("a device being added: %q", got)
	}

	w.failed(serial, &dh.RefusedError{Reason: "DevPwd_InvalidSalt", LoginSent: true})
	if got, err := w.get(serial, false); got != wayLogin || !errors.Is(checkErr(err), link.ErrSignIn) {
		t.Fatalf("refused both ways: %q, %v", got, err)
	}
	now = now.Add(refusalRest)
	if _, err := w.get(serial, false); err != nil {
		t.Fatalf("after the rest: %v", err)
	}
	w.failed(serial, &dh.RefusedError{Reason: "DevPwd_InvalidDigest", LoginSent: true})
	if _, err := w.get(serial, false); err != nil {
		t.Fatalf("a corrected password must be tried at once: %v", err)
	}
	w.failed(serial, dh.ErrNoAnswerToLogin)
	if got, _ := w.get(serial, false); got != wayUnknown {
		t.Fatalf("no longer answers the login: %q", got)
	}

	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	w = newWays()
	w.load(path)
	if got, _ := w.get(serial, true); got != wayUnknown {
		t.Fatalf("damaged file: %q", got)
	}
}

// A refused login is not sent again by itself: that would lock the account.
func TestRefusedLoginRests(t *testing.T) {
	const serial = "ABCD1234EFGH5678"
	m := New(nil)
	defer m.Close()
	bad, good := model.Credentials{Username: "admin", Password: "old"}, model.Credentials{Username: "admin", Password: "new"}
	if _, _, err := m.Endpoint(serial, bad); err != nil {
		t.Fatal(err)
	}
	ep, now := m.eps[serial], time.Now()
	ep.answered(bad, dh.ErrTimeout, now)
	ep.answered(bad, &dh.RefusedError{Reason: "DevPwd_InvalidSalt", LoginSent: true}, now)
	if err := m.Refused(serial, bad); err != nil {
		t.Fatalf("not about the password: %v", err)
	}
	ep.answered(bad, &dh.RefusedError{Reason: "DevPwd_InvalidDigest", LoginSent: true}, now)
	if err := m.Refused(strings.ToLower(serial), bad); !errors.Is(err, drivers.ErrAuth) {
		t.Fatalf("wrong password: %v", err)
	}
	if err := m.Refused(serial, good); err != nil {
		t.Fatalf("a new password goes at once: %v", err)
	}
	if ep.resting(bad, now.Add(loginRest)) != nil {
		t.Fatal("rests for ever")
	}
	// A connection made meanwhile ends without asking the device.
	hp, _, _ := m.Endpoint(serial, bad)
	since := time.Now()
	c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", hp))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("connected")
	}
	if l := m.Steps(serial, since); len(l) != 1 || !strings.Contains(l[0], "refused this login") {
		t.Fatalf("steps %q", l)
	}
	ep.answered(bad, &dh.RefusedError{Reason: "DevPwd_AccountLocked", LoginSent: true}, now)
	if err := m.Refused(serial, bad); !errors.Is(err, drivers.ErrLocked) {
		t.Fatalf("locked: %v", err)
	}
	ep.answered(bad, nil, now)
	if m.Refused(serial, bad) != nil {
		t.Fatal("it worked since")
	}
}
