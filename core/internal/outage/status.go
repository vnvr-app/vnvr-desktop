package outage

import (
	"context"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// States of a device or a camera in Status.
const (
	StateOK      = "ok"
	StateFailing = "failing" // lost, but not for long enough yet
	StateLost    = "lost"
	StateUnknown = "unknown" // not looked at yet, or the recorder does not say
	StateOff     = "off"     // not watched, by choice
	StateSkipped = "skipped" // not watchable, or not now
)

// CameraStatus is one camera of a recorder.
type CameraStatus struct {
	Channel  int        `json:"channel"`
	Name     string     `json:"name"`
	State    string     `json:"state"`
	Since    *time.Time `json:"since,omitempty"`
	Unstable bool       `json:"unstable,omitempty"`
}

// DeviceStatus is one device; Cameras is empty for a single camera.
type DeviceStatus struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	State    string     `json:"state"`
	Since    *time.Time `json:"since,omitempty"`
	Unstable bool       `json:"unstable,omitempty"`
	// Refused: the device answers, but this login may not read its cameras.
	Refused bool           `json:"refused,omitempty"`
	Cameras []CameraStatus `json:"cameras"`
}

// Entry is one line of the history.
type Entry struct {
	ID       int64      `json:"id"`
	Kind     string     `json:"kind"`
	DeviceID string     `json:"deviceId,omitempty"`
	Channel  int        `json:"channel,omitempty"`
	Device   string     `json:"device,omitempty"`
	Camera   string     `json:"camera,omitempty"`
	Cameras  int        `json:"cameras,omitempty"`
	Start    time.Time  `json:"start"`
	End      *time.Time `json:"end,omitempty"`
	Reason   string     `json:"reason,omitempty"`
}

// Status is what is going on now.
type Status struct {
	// Checked is when the devices were last looked at; nil: not yet.
	Checked *time.Time     `json:"checked,omitempty"`
	Devices []DeviceStatus `json:"devices"`
	// Other are the open outages that are not of a device or camera.
	Other []Entry `json:"other"`
}

// ToEntry is the public form of a row.
func ToEntry(o store.Outage) Entry {
	e := Entry{ID: o.ID, Kind: o.Kind, DeviceID: o.DeviceID, Channel: o.Channel, Device: o.Device, Camera: o.Camera, Cameras: o.Cameras, Start: o.Start, Reason: o.Reason}
	if !o.End.IsZero() {
		e.End = &o.End
	}
	return e
}

func (it *item) state() (string, *time.Time) {
	switch {
	case it == nil:
		return StateUnknown, nil
	case it.open != nil:
		t := it.open.Start
		return StateLost, &t
	case !it.bad.IsZero():
		t := it.bad
		return StateFailing, &t
	}
	return StateOK, nil
}

// Status returns the state of every device of this computer.
func (m *Monitor) Status(ctx context.Context) (Status, error) {
	list, err := m.o.Store.ListDevices(ctx)
	if err != nil {
		return Status{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loadLocked(ctx)
	out := Status{Devices: []DeviceStatus{}, Other: []Entry{}}
	if !m.round.IsZero() {
		t := m.round
		out.Checked = &t
	}
	for _, d := range list {
		ds := DeviceStatus{ID: d.ID, Name: d.Name, State: StateUnknown, Cameras: []CameraStatus{}}
		s, it := m.devs[d.ID], m.items[key(KindDevice, d.ID, 0)]
		switch {
		case !m.cfg.Enabled || m.cfg.offDevice(d.ID):
			ds.State = StateOff
		case s == nil || !s.have:
		case s.last.Skip:
			ds.State = StateSkipped
		default:
			ds.State, ds.Since = it.state()
			ds.Refused = s.last.Up && s.last.Refused
		}
		ds.Unstable = it != nil && it.flap
		if len(d.Channels) > 1 {
			for _, c := range d.Channels {
				cs := CameraStatus{Channel: c.Index, Name: c.Name, State: StateUnknown}
				ci := m.items[key(KindCamera, d.ID, c.Index)]
				switch {
				case ds.State == StateOff || m.cfg.offCamera(d.ID, c.Index):
					cs.State = StateOff
				case ci != nil && (ci.open != nil || !ci.bad.IsZero()):
					cs.State, cs.Since = ci.state()
				case ds.State == StateOK && s.last.States != nil && s.last.States.Of(c.Index) == drivers.StateUp:
					cs.State = StateOK
				}
				cs.Unstable = ci != nil && ci.flap
				ds.Cameras = append(ds.Cameras, cs)
			}
		}
		out.Devices = append(out.Devices, ds)
	}
	for _, it := range m.items {
		if it.open != nil && it.kind != KindDevice && it.kind != KindCamera {
			out.Other = append(out.Other, ToEntry(*it.open))
		}
	}
	return out, nil
}

// History lists outages before id before (0: the newest), newest first.
func (m *Monitor) History(ctx context.Context, before int64, limit int) ([]Entry, error) {
	rows, err := m.o.Store.ListOutages(ctx, before, limit)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, len(rows))
	for i, r := range rows {
		out[i] = ToEntry(r)
	}
	return out, nil
}
