package dahuap2p

import (
	"time"
)

// netWatchEvery is how often the route to the internet is checked.
const netWatchEvery = 2 * time.Second

// WatchNetwork drops the tunnels when the route to the internet changes (a
// phone leaving Wi-Fi, a laptop changing networks, a VPN): their UDP sockets
// point at a path that is gone, and every stream on them would otherwise wait
// out the tunnel's timeouts before reconnecting. It returns when stop closes.
func (m *Manager) WatchNetwork(stop <-chan struct{}) {
	watchRoute(stop, netWatchEvery, LocalRoute, func() {
		m.log.Info("network changed, resetting P2P tunnels")
		m.Reset()
	})
}

func watchRoute(stop <-chan struct{}, every time.Duration, route func() string, changed func()) {
	last := route()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		if now := route(); now != last {
			last = now
			changed()
		}
	}
}
