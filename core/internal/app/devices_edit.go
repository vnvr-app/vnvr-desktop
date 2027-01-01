package app

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// Methods added for installer mode (docs/reference/local-rpc.md).
const (
	MethodDevicesUpdate   = "devices.update"
	MethodDevicesTimeGet  = "devices.time.get"
	MethodDevicesTimeSync = "devices.time.sync"
)

// DevicesUpdateParams edits a device: its name, how it is reached (host and
// port, stream address or serial number), its login and its camera group.
// Missing fields are kept. A new address or login is checked against the
// device before anything is stored.
type DevicesUpdateParams struct {
	DeviceID string  `json:"deviceId"`
	Name     *string `json:"name,omitempty"`
	Username *string `json:"username,omitempty"`
	Password *string `json:"password,omitempty"` // stored in the vault, never returned
	// Host and Port: a device reached directly (not RTSP, not a cloud link).
	Host *string `json:"host,omitempty"`
	Port *int    `json:"port,omitempty"`
	// RTSPURL: an RTSP camera's stream address. Credentials in it go to the
	// vault, as with devices.add.
	RTSPURL *string `json:"rtspUrl,omitempty"`
	// Serial: a device reached through a vendor cloud.
	Serial *string `json:"serial,omitempty"`
	// VideoKey is the password of the device's stream encryption; "" forgets
	// it. Checked against the device's video before it is stored.
	VideoKey *string `json:"videoKey,omitempty"`
	// GroupID moves a camera into a group; "" takes it out.
	GroupID *string `json:"groupId,omitempty"`
}

// DeviceTimeResult compares a device clock with this computer's.
type DeviceTimeResult struct {
	Supported bool `json:"supported"`
	// DeviceTime is the device's wall clock written as this computer's
	// local time (what the device shows on its picture).
	DeviceTime time.Time `json:"deviceTime,omitzero"`
	// ComputerTime is this computer's time when the device answered.
	ComputerTime time.Time `json:"computerTime"`
	// DriftSeconds is device minus computer, wall clock to wall clock.
	DriftSeconds int `json:"driftSeconds"`
	// ZoneDiffers is true when the device reports a UTC offset different
	// from this computer's.
	ZoneDiffers bool `json:"zoneDiffers,omitempty"`
	// OK is true within MaxClockDrift and with the same zone.
	OK bool `json:"ok"`
}

// MaxClockDrift is the drift the checklist accepts.
const MaxClockDrift = 60 * time.Second

// AuditFunc records an entry in the audit log.
type AuditFunc func(ctx context.Context, a rpc.Actor, kind, target string, detail map[string]any)

func (a *App) audit(ctx context.Context, x *rpc.Session, kind, target string, d map[string]any) {
	if a.d.Audit != nil {
		a.d.Audit(ctx, x.Actor(), kind, target, d)
	}
}

func (a *App) registerEdit(s *rpc.Server) {
	s.Handle(MethodDevicesUpdate, a.devicesUpdate)
	s.Handle(MethodDevicesTimeGet, a.devicesTimeGet)
	s.Handle(MethodDevicesTimeSync, a.devicesTimeSync)
}

func (a *App) devicesUpdate(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p DevicesUpdateParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	d, drv, t, err := a.loadDeviceAny(ctx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	a.addMu.Lock() // duplicates are checked against the stored list
	defer a.addMu.Unlock()

	changed := map[string]any{"deviceId": d.ID}
	if p.Name != nil {
		n := strings.TrimSpace(*p.Name)
		if n == "" || utf8.RuneCountInString(n) > 100 {
			return nil, invalid("Invalid name")
		}
		if n != d.Name {
			changed["from"], changed["to"] = d.Name, n
			d.Name = n
		}
	}

	// Login: typed fields, then any typed into a new stream address.
	c := t.Creds
	credsChanged := false
	if p.Username != nil && *p.Username != c.Username {
		c.Username, credsChanged = *p.Username, true
	}
	if p.Password != nil && *p.Password != c.Password {
		c.Password, credsChanged = *p.Password, true
	}

	keyChanged := p.VideoKey != nil && *p.VideoKey != c.VideoKey
	if keyChanged {
		c.VideoKey = *p.VideoKey
	}

	// Address.
	nd := *d
	if err := a.editAddress(&nd, &p, &c, &credsChanged); err != nil {
		return nil, err
	}
	if len(c.Username) > 128 || len(c.Password) > 256 || len(c.VideoKey) > maxVideoKey {
		return nil, invalid("Invalid parameters")
	}
	another := false // the new address is that of another device
	addrChanged := nd.Host != d.Host || nd.Port != d.Port || nd.RTSPURL != d.RTSPURL || nd.CloudSerial != d.CloudSerial
	if addrChanged {
		list, err := a.d.Store.ListDevices(ctx)
		if err != nil {
			return nil, err
		}
		if duplicateOf(nd, list) {
			return nil, errDuplicate
		}
		changed["address"] = map[string]any{"from": addressText(d), "to": addressText(&nd)}
		// The stored password would be sent to whatever answers there.
		if t.Creds.Password != "" && c.Password == t.Creds.Password && (p.Password == nil || *p.Password == "") {
			// A paired device has nothing to confirm with: it types the
			// device's password.
			if x != nil && x.Actor().Kind == rpc.ActorRemote {
				return nil, invalid("Enter the password again to change the address")
			}
			if err := x.Confirm("devices.update"); err != nil {
				return nil, err
			}
		}
	}

	if addrChanged || credsChanged {
		t2 := a.target(&nd, c)
		pctx, cancel := context.WithTimeout(ctx, a.probeTimeout(&nd))
		info, err := drv.Probe(pctx, t2)
		cancel()
		if err != nil {
			if addrChanged && nd.Link != model.LinkDirect {
				if prov, ok := a.d.Links.Get(nd.Link); ok {
					prov.Forget(nd.CloudSerial)
				}
			}
			return nil, mapErr(err)
		}
		if addrChanged {
			// Another address may be another device: read its channels again.
			cctx, cancel := context.WithTimeout(ctx, a.channelsTimeout(&nd, info))
			channels, err := drv.Channels(cctx, t2)
			cancel()
			if errors.Is(err, drivers.ErrUnsupported) {
				channels, err = defaultChannels(info.ChannelCount), nil
			}
			if err != nil {
				return nil, mapErr(err)
			}
			info.Vendor = d.Info.Vendor
			// The same recorder at a new address keeps what was removed from
			// it and its groups; another device starts whole.
			if info.Serial == "" || info.Serial != d.Info.Serial {
				nd.Info.Removed = nil
				another = true
				nd.Info.VideoLock = model.VideoLockNone
				if !keyChanged {
					c.VideoKey = "" // of the other device
				}
			}
			takeChannels(&nd, *info, channels)
		}
	}

	if keyChanged {
		switch l := a.lookAtDevice(ctx, &nd, drv, a.target(&nd, c)); {
		case c.VideoKey != "" && l == model.VideoLockWrong:
			return nil, errVideoKeyWrong
		default:
			nd.Info.VideoLock = l
		}
	}

	// Group.
	if p.GroupID != nil && *p.GroupID != nd.GroupID {
		if *p.GroupID != "" {
			if err := a.checkGroup(ctx, *p.GroupID); err != nil {
				return nil, err
			}
			if len(nd.Channels) != 1 {
				return nil, errGroupNotCamera
			}
		}
		changed["group"] = map[string]any{"from": nd.GroupID, "to": *p.GroupID}
		nd.GroupID = *p.GroupID
	}
	if len(nd.Channels) != 1 {
		nd.GroupID = ""
	}
	soloName(&nd)

	if credsChanged || keyChanged || c.VideoKey != t.Creds.VideoKey {
		if err := a.putCreds(d.ID, c); err != nil {
			return nil, err
		}
	}
	if err := a.d.Store.PutDevice(ctx, nd); err != nil {
		return nil, err
	}
	if another {
		if gs, err := a.groupStore(); err == nil {
			if err := gs.DropGroupChannels(ctx, d.ID); err != nil {
				a.log.Warn("groups: channels of the device before", "id", d.ID, "err", err)
			}
		}
	}
	a.locks.forget(d.ID)
	if addrChanged || credsChanged || keyChanged {
		// Streams carry the old address or login in their source: drop them.
		reason := "Login changed"
		if addrChanged {
			reason = "Address changed"
		}
		a.closeDeviceStreams(d.ID, reason)
		a.stopEvents(d.ID)
		a.startEvents(&nd)
		if addrChanged && d.Link != model.LinkDirect && d.CloudSerial != nd.CloudSerial {
			if prov, ok := a.d.Links.Get(d.Link); ok {
				prov.Forget(d.CloudSerial)
			}
		}
	}
	_, renamed := changed["to"]
	_, moved := changed["address"]
	_, regrouped := changed["group"]
	if renamed || moved || regrouped {
		a.audit(ctx, x, "device.edit", nd.Name, changed)
	}
	if credsChanged {
		d := map[string]any{"deviceId": d.ID, "usernameChanged": p.Username != nil && *p.Username != t.Creds.Username}
		a.audit(ctx, x, "device.credentials", nd.Name, d)
	}
	if keyChanged {
		a.audit(ctx, x, "device.videokey", nd.Name, map[string]any{"deviceId": d.ID, "set": c.VideoKey != ""})
	}
	a.notify(rpc.NotifyDevicesChanged, nil)
	a.withCaps(&nd)
	return rpc.DeviceResult{Device: nd}, nil
}

// editAddress applies the address fields of p to d, the way devices.add
// reads them. Fields for another kind of device are refused.
func (a *App) editAddress(d *model.Device, p *DevicesUpdateParams, c *model.Credentials, credsChanged *bool) error {
	switch {
	case d.Info.Vendor.Attached():
		if p.Host != nil || p.Port != nil || p.RTSPURL != nil || p.Serial != nil {
			return invalid("This camera has no address")
		}
		return nil
	case d.Link != model.LinkDirect:
		if p.Host != nil || p.Port != nil || p.RTSPURL != nil {
			return invalid("This device is reached by its serial number")
		}
		if p.Serial == nil {
			return nil
		}
		prov, ok := a.d.Links.Get(d.Link)
		if !ok {
			return errUnsupported
		}
		serial, err := prov.Normalize(*p.Serial)
		if err != nil {
			return invalid("Invalid serial number")
		}
		d.CloudSerial = serial
	case d.Info.Vendor == model.VendorRTSP:
		if p.Host != nil || p.Port != nil || p.Serial != nil {
			return invalid("An RTSP camera is reached by its stream address")
		}
		if p.RTSPURL == nil {
			return nil
		}
		// Credentials typed into the URL replace the stored ones.
		var inURL model.Credentials
		r, err := parseRTSPURL(*p.RTSPURL, &inURL)
		if err != nil {
			return err
		}
		if inURL.Username != "" && inURL.Username != c.Username {
			c.Username, *credsChanged = inURL.Username, true
		}
		if inURL.Password != "" && inURL.Password != c.Password {
			c.Password, *credsChanged = inURL.Password, true
		}
		d.RTSPURL, d.Host, d.Port = r.url, r.host, r.port
	default:
		if p.RTSPURL != nil || p.Serial != nil {
			return invalid("Invalid parameters")
		}
		if p.Host != nil {
			h := strings.TrimSpace(*p.Host)
			port := d.Port
			if hh, ps, err := net.SplitHostPort(h); err == nil {
				h = hh
				port, _ = strconv.Atoi(ps)
			}
			if h == "" || len(h) > 253 || strings.ContainsAny(h, "/@ ") {
				return invalid("Invalid host")
			}
			d.Host, d.Port = h, port
		}
		if p.Port != nil {
			if *p.Port < 0 || *p.Port > 65535 {
				return invalid("Invalid port")
			}
			d.Port = *p.Port
			if d.Port == 0 {
				d.Port = 80
			}
		}
	}
	return nil
}

// addressText is how a device is reached, for the audit log (no login).
func addressText(d *model.Device) string {
	switch {
	case d.Link != model.LinkDirect:
		return string(d.Link) + " " + maskSerial(d.CloudSerial)
	case d.RTSPURL != "":
		return d.RTSPURL
	case d.Info.Vendor.Attached():
		return d.Info.Model
	}
	return net.JoinHostPort(d.Host, strconv.Itoa(d.Port))
}

func (a *App) deviceName(ctx context.Context, id string) string {
	if d, err := a.d.Store.GetDevice(ctx, id); err == nil {
		return d.Name
	}
	return id
}

func (a *App) deviceTime(ctx context.Context, id string) (DeviceTimeResult, error) {
	_, drv, t, err := a.loadDevice(ctx, id)
	if err != nil {
		return DeviceTimeResult{}, err
	}
	clk, ok := drv.(drivers.Clock)
	if !ok {
		return DeviceTimeResult{Supported: false, ComputerTime: time.Now()}, nil
	}
	tctx, cancel := context.WithTimeout(ctx, a.d.ProbeTimeout)
	dt, err := clk.DeviceTime(tctx, t)
	cancel()
	now := time.Now()
	if errors.Is(err, drivers.ErrUnsupported) {
		return DeviceTimeResult{Supported: false, ComputerTime: now}, nil
	}
	if err != nil {
		return DeviceTimeResult{}, mapErr(err)
	}
	return compareClock(dt, now), nil
}

// compareClock compares wall clocks: what the device writes on its picture
// against what this computer's clock shows.
func compareClock(dt drivers.DeviceTime, now time.Time) DeviceTimeResult {
	w := dt.Wall
	devLocal := time.Date(w.Year(), w.Month(), w.Day(), w.Hour(), w.Minute(), w.Second(), 0, now.Location())
	drift := drivers.Wall(devLocal).Sub(drivers.Wall(now)).Round(time.Second)
	r := DeviceTimeResult{Supported: true, DeviceTime: devLocal, ComputerTime: now, DriftSeconds: int(drift / time.Second)}
	if dt.HasOffset {
		_, off := now.Zone()
		r.ZoneDiffers = dt.Offset != off
	}
	r.OK = drift.Abs() <= MaxClockDrift && !r.ZoneDiffers
	return r
}

func (a *App) devicesTimeGet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.DeviceIDParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	return a.deviceTime(ctx, p.DeviceID)
}

// devicesTimeSync sets the device clock to this computer's, only when the
// user asks (the checklist offers it; nothing syncs on its own).
func (a *App) devicesTimeSync(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.DeviceIDParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	d, drv, t, err := a.loadDevice(ctx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	clk, ok := drv.(drivers.Clock)
	if !ok {
		return nil, errUnsupported
	}
	before, _ := a.deviceTime(ctx, p.DeviceID)
	sctx, cancel := context.WithTimeout(ctx, a.d.ProbeTimeout)
	err = clk.SetDeviceTime(sctx, t, time.Now())
	cancel()
	if err != nil {
		return nil, mapErr(err)
	}
	a.audit(ctx, x, "device.timeSync", d.Name, map[string]any{"deviceId": d.ID, "driftSeconds": before.DriftSeconds})
	return a.deviceTime(ctx, p.DeviceID)
}
