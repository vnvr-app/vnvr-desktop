package dahuap2p

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/blackjid/dahua-p2p/dh"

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

// The channel is asked for without the login first; the login is sent to a
// device that refuses that, or stays silent twice.
func TestHandshakeLoginOrder(t *testing.T) {
	silent := fmt.Errorf("%w: timeout", dh.ErrNoAnswerToLogin)
	refused := dh.ErrAuthenticationFailed
	for _, c := range []struct {
		name      string
		known     bool
		answers   []error
		tries     []bool // with the login?
		withLogin bool
		err       error
	}{
		{"opens without", false, []error{nil}, []bool{false}, false, nil},
		{"wants the login", false, []error{refused, nil}, []bool{false, true}, true, nil},
		{"remembered", true, []error{nil}, []bool{true}, true, nil},
		{"one lost packet", false, []error{silent, nil}, []bool{false, false}, false, nil},
		{"silent without", false, []error{silent, silent, nil}, []bool{false, false, true}, true, nil},
		{"wrong password", false, []error{refused, refused}, []bool{false, true}, true, refused},
		{"all silent", false, []error{silent, silent, silent}, []bool{false, false, true}, true, dh.ErrNoAnswerToLogin},
		{"unknown serial", false, []error{dh.ErrDeviceNotFound}, []bool{false}, false, dh.ErrDeviceNotFound},
	} {
		var tries []bool
		_, withLogin, err := handshake(c.known, func(login bool) (int, error) {
			tries = append(tries, login)
			return 0, c.answers[len(tries)-1]
		})
		if fmt.Sprint(tries) != fmt.Sprint(c.tries) || !errors.Is(err, c.err) || withLogin != c.withLogin {
			t.Errorf("%s: tries %v, with login %t, err %v", c.name, tries, withLogin, err)
		}
	}
}
