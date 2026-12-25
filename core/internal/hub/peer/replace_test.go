package peer_test

import (
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/session"
)

func ended(s *session.Session, within time.Duration) bool {
	select {
	case <-s.Done():
		return true
	case <-time.After(within):
		return false
	}
}

// A phone that goes from Wi-Fi to 4G opens a new session while the Hub still
// has the old one: the device keeps exactly one, the newest, and is never
// refused as busy.
func TestNewSessionReplacesOldOfSameDevice(t *testing.T) {
	e := setup(t, "viewer", nil)
	var prev *session.Session
	for i := 0; i < 4; i++ {
		s, err := e.dial(t)
		if err != nil {
			t.Fatalf("session %d: %v", i, err)
		}
		defer s.Close()
		if prev != nil && !ended(prev, 5*time.Second) {
			t.Fatalf("session %d still open after a newer one", i-1)
		}
		prev = s
	}
	if ended(prev, 500*time.Millisecond) {
		t.Fatal("the newest session was closed")
	}
}
