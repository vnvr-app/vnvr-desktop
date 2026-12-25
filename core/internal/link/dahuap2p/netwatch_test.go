package dahuap2p

import (
	"testing"
	"time"
)

func TestWatchRouteReportsEachChangeOnce(t *testing.T) {
	routes := []string{"10.0.0.2", "10.0.0.2", "192.168.1.5", "192.168.1.5"}
	i := 0
	stop := make(chan struct{})
	done := make(chan struct{})
	changes := 0
	go func() {
		defer close(done)
		watchRoute(stop, time.Millisecond, func() string {
			if i == len(routes) {
				close(stop)
				i++
			}
			if i >= len(routes) {
				return routes[len(routes)-1]
			}
			i++
			return routes[i-1]
		}, func() { changes++ })
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("watch did not stop")
	}
	if changes != 1 {
		t.Fatalf("changes = %d, want 1", changes)
	}
}
