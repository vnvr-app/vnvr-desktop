package rtc

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/hubtest"
)

// One TURN transport answers and another never does, as on many mobile
// networks: the offer must not wait for the silent one.
func TestGatherDoesNotWaitForSilentServers(t *testing.T) {
	answers := hubtest.StartTURN(t)
	silent, err := net.ListenPacket("udp4", "127.0.0.1:0") // never answers
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()

	p, err := NewAPI().NewPeerConnection(webrtc.Configuration{ICEServers: []webrtc.ICEServer{{
		URLs:     []string{answers.URLs[0] + "?transport=udp", "turn:" + silent.LocalAddr().String() + "?transport=udp"},
		Username: answers.Username, Credential: answers.Credential}}})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if _, err := p.CreateDataChannel("x", nil); err != nil {
		t.Fatal(err)
	}
	offer, err := p.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	wait := Gather(p)
	start := time.Now()
	if err := p.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	wait()
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("waited %v", d)
	}
	if !strings.Contains(p.LocalDescription().SDP, "typ relay") {
		t.Fatal("no relay candidate in the offer")
	}
}
