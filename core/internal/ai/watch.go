package ai

import "time"

// WatchFor is how long one Watch lasts; a viewer asks again while it looks,
// so one that goes away without saying costs nothing for long.
const WatchFor = 15 * time.Second

// Watch asks for (or stops) what is in view on a channel (Options.Tracks).
// It starts no analysis: a channel nobody analyses stays silent.
func (m *Manager) Watch(deviceID string, channel int, on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := chanKey{deviceID, channel}
	if !on {
		delete(m.watches, k)
		return
	}
	if m.watches == nil {
		m.watches = map[chanKey]time.Time{}
	}
	m.watches[k] = time.Now().Add(WatchFor)
}

func (m *Manager) watched(k chanKey) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	until, ok := m.watches[k]
	if ok && time.Now().After(until) {
		delete(m.watches, k)
		return false
	}
	return ok
}
