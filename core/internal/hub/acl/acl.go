// Package acl decides what a paired client may call (docs/reference/hub-protocol.md).
// Every remote call goes through Grant.Check before any handler runs.
package acl

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Errors map to RPC codes 1002 and 1003 in the remote layer.
var (
	ErrForbidden = errors.New("acl: forbidden")
	// ErrNotFound is returned for a channel outside the grant, so a client
	// cannot tell it from a channel that does not exist.
	ErrNotFound = errors.New("acl: not found")
)

// Grant is what one client may do.
type Grant struct {
	Role     proto.Role
	Channels []proto.Chan // empty: every channel
}

// All reports whether the grant covers every channel.
func (g Grant) All() bool { return len(g.Channels) == 0 }

// Perms lists what the grant allows: a role's permissions, but adding devices
// only with every channel (a new device would be outside a channel list).
func (g Grant) Perms() []proto.Perm {
	p := g.Role.Perms()
	if g.All() {
		return p
	}
	return slices.DeleteFunc(p, func(x proto.Perm) bool { return x == proto.PermDevices })
}

// Channel reports whether channel ch of device dev is in the grant.
func (g Grant) Channel(dev string, ch int) bool {
	if g.All() {
		return true
	}
	for _, c := range g.Channels {
		if c.DeviceID == dev && c.Channel == ch {
			return true
		}
	}
	return false
}

// Device reports whether any channel of dev is in the grant. Device-level
// events (channel 0) are visible to anyone who sees a channel of the device.
func (g Grant) Device(dev string) bool {
	if g.All() {
		return true
	}
	for _, c := range g.Channels {
		if c.DeviceID == dev {
			return true
		}
	}
	return false
}

// Event reports whether an event is visible.
func (g Grant) Event(dev string, ch int) bool {
	if ch == 0 {
		return g.Device(dev)
	}
	return g.Channel(dev, ch)
}

type target struct {
	DeviceID string       `json:"deviceId"`
	Channel  int          `json:"channel"`
	Channels []proto.Chan `json:"channels"`
}

// Check allows or refuses a remote call. Methods outside proto.RemoteMethods
// and methods needing a permission the role lacks are ErrForbidden. When the
// params name a device and channel, the channel must be in the grant
// (ErrNotFound otherwise); a device alone must have a granted channel. A
// "channels" list (AI search) must be all in the grant, each with a channel.
func (g Grant) Check(method string, params json.RawMessage) error {
	perm, ok := proto.RemoteMethods[method]
	if !ok {
		return ErrForbidden
	}
	if perm != "" && !slices.Contains(g.Perms(), perm) {
		return ErrForbidden
	}
	if len(params) == 0 || params[0] != '{' {
		return nil
	}
	var t target
	if err := json.Unmarshal(params, &t); err != nil {
		return nil // the handler reports bad params
	}
	switch {
	case t.DeviceID != "" && t.Channel != 0:
		if !g.Channel(t.DeviceID, t.Channel) {
			return ErrNotFound
		}
	case t.DeviceID != "":
		if !g.Device(t.DeviceID) {
			return ErrNotFound
		}
	}
	for _, c := range t.Channels {
		if c.DeviceID == "" || c.Channel < 1 || !g.Channel(c.DeviceID, c.Channel) {
			return ErrNotFound
		}
	}
	return nil
}

// Devices filters a device list to the grant and removes what a remote
// client must not learn: the recorder's address, RTSP URL and serial.
func (g Grant) Devices(in []model.Device) []model.Device {
	out := make([]model.Device, 0, len(in))
	for _, d := range in {
		if !g.Device(d.ID) {
			continue
		}
		d.Host, d.Port, d.RTSPURL = "", 0, ""
		d.Info.Serial, d.CloudSerial = "", ""
		if !g.All() {
			chs := make([]model.Channel, 0, len(d.Channels))
			for _, c := range d.Channels {
				if g.Channel(d.ID, c.Index) {
					chs = append(chs, c)
				}
			}
			d.Channels = chs
			d.Info.ChannelCount = len(chs)
		}
		if !g.Role.Has(proto.PermPTZ) {
			d.Capabilities = without(d.Capabilities, "ptz")
		}
		if !g.Role.Has(proto.PermTalk) {
			d.Capabilities = without(d.Capabilities, "talk")
		}
		if !g.Role.Has(proto.PermPlayback) {
			d.Capabilities = without(d.Capabilities, "playback")
		}
		out = append(out, d)
	}
	return out
}

// Groups filters the Hub's camera groups for a client that was sent devs
// (from Devices). A client that sees only some cameras gets only the groups
// one of them is in, each with only the channels it may see, so a group never
// tells of cameras outside the grant.
func (g Grant) Groups(in []model.Group, devs []model.Device) []model.Group {
	if g.All() {
		return in
	}
	used := map[string]bool{}
	seen := map[model.GroupChannel]bool{}
	for _, d := range devs {
		if d.GroupID != "" {
			used[d.GroupID] = true
		}
		for _, c := range d.Channels {
			seen[model.GroupChannel{DeviceID: d.ID, Channel: c.Index}] = true
		}
	}
	var out []model.Group
	for _, x := range in {
		var chans []model.GroupChannel
		for _, c := range x.Channels {
			if seen[c] {
				chans = append(chans, c)
			}
		}
		x.Channels = chans
		if used[x.ID] || len(chans) > 0 {
			out = append(out, x)
		}
	}
	return out
}

// Order cuts the arranged order of cameras to those in devs.
func (g Grant) Order(in map[string][]string, devs []model.Device) map[string][]string {
	if g.All() {
		return in
	}
	seen := map[string]bool{}
	for _, d := range devs {
		for _, c := range d.Channels {
			seen[d.ID+":"+strconv.Itoa(c.Index)] = true
		}
	}
	out := map[string][]string{}
	for unit, keys := range in {
		var l []string
		for _, k := range keys {
			if seen[k] {
				l = append(l, k)
			}
		}
		if len(l) > 0 {
			out[unit] = l
		}
	}
	return out
}

func without(list []string, s string) []string {
	out := make([]string, 0, len(list))
	for _, x := range list {
		if x != s {
			out = append(out, x)
		}
	}
	return out
}
