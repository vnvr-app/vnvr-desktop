package hub

import (
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// TestVNVRRelayIsNotYourOwn: VNVR Cloud's relay cannot be typed in as a
// self-hosted one, which would skip the sign-in.
func TestVNVRRelayIsNotYourOwn(t *testing.T) {
	for _, u := range []string{"wss://relay.vnvr.app", "wss://RELAY.vnvr.app./", " wss://relay.vnvr.app:443/v1 "} {
		if err := checkRelay(&rpc.RelayConfig{Mode: rpc.RelaySelf, URL: u}); err != errVNVRRelay {
			t.Errorf("%q: %v", u, err)
		}
	}
	if err := checkRelay(&rpc.RelayConfig{Mode: rpc.RelaySelf, URL: "wss://relay.example.org"}); err != nil {
		t.Fatal(err)
	}
}
