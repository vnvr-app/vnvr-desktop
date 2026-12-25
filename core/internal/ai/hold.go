package ai

import "github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"

// Holds: a live search on the Live wall (ai.live.start) needs people and
// vehicles detected on its cameras now, whether or not AI is turned on for
// them. A hold analyses its channels until it is released; the settings in
// the store are not touched.
//
//   - A channel with AI off is analysed with the default settings (every
//     class, medium sensitivity, no zones).
//   - A channel with AI on keeps its sensitivity and zones, but looks for
//     every class while held: a search for vehicles must not miss them
//     because the channel was set to people only.

// HoldChannel names one channel of a hold.
type HoldChannel struct {
	DeviceID string
	Channel  int
}

// Hold analyses chans until the returned release is called (more than once
// is fine). Holds of the same channel add up.
func (m *Manager) Hold(chans []HoldChannel) (release func()) {
	m.mu.Lock()
	if m.holds == nil {
		m.holds = map[uint64][]chanKey{}
	}
	m.nextHold++
	id := m.nextHold
	keys := make([]chanKey, 0, len(chans))
	for _, c := range chans {
		keys = append(keys, chanKey{c.DeviceID, c.Channel})
	}
	m.holds[id] = keys
	m.mu.Unlock()
	m.Changed()
	return func() {
		m.mu.Lock()
		_, ok := m.holds[id]
		delete(m.holds, id)
		m.mu.Unlock()
		if ok {
			m.Changed()
		}
	}
}

// held returns the channels some hold keeps.
func (m *Manager) held() map[chanKey]bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[chanKey]bool{}
	for _, ks := range m.holds {
		for _, k := range ks {
			out[k] = true
		}
	}
	return out
}

// withHolds adds the held channels that still exist to want (see the
// comment at the top of this file).
func (m *Manager) withHolds(want map[chanKey]ChannelSettings, known map[chanKey]bool) {
	for k := range m.held() {
		if !known[k] {
			continue
		}
		cs, on := want[k]
		if !on {
			cs = ChannelSettings{Enabled: true, Sensitivity: zone.Medium}
		}
		cs.Kinds = nil
		want[k] = cs
	}
}
