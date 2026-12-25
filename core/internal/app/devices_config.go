package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/devtools"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// Device configuration for installers: read
// and change a device's network, ports, name, channel titles, time and
// encoder, change its password and restart it. Every write is local only
// (remote clients do not have these methods), checked first, and audited.

const (
	MethodDevicesConfigGet   = "devices.config.get"
	MethodDevicesConfigCheck = "devices.config.check"
	MethodDevicesConfigSet   = "devices.config.set"
	MethodDevicesPassword    = "devices.password.change"
	MethodDevicesReboot      = "devices.reboot"
	// NotifyDevicesFollow reports a device moving to a new address or port,
	// or coming back after a restart.
	NotifyDevicesFollow = "devices.follow"
)

// Config sections.
const (
	SecNetwork      = "network"
	SecPorts        = "ports"
	SecName         = "name"
	SecChannelTitle = "channelTitle"
	SecTime         = "time"
	SecEncoding     = "encoding"
)

// DeviceConfig is what devices.config.get returns. A section is absent when
// the device does not have it; Errors holds sections that failed to read.
type DeviceConfig struct {
	DeviceID     string                `json:"deviceId"`
	Channel      int                   `json:"channel,omitempty"`
	Caps         ConfigCaps            `json:"caps"`
	Network      *drivers.NetConfig    `json:"network,omitempty"`
	Ports        *drivers.PortConfig   `json:"ports,omitempty"`
	Name         *string               `json:"name,omitempty"`
	ChannelTitle *string               `json:"channelTitle,omitempty"`
	Time         *drivers.TimeConfig   `json:"time,omitempty"`
	Encoding     *drivers.EncodeConfig `json:"encoding,omitempty"`
	Errors       map[string]string     `json:"errors,omitempty"`
}

// ConfigGetParams selects a device, an optional channel (for channel title
// and encoding) and optionally some sections (all when empty).
type ConfigGetParams struct {
	DeviceID string   `json:"deviceId"`
	Channel  int      `json:"channel,omitempty"`
	Sections []string `json:"sections,omitempty"`
}

// ConfigSetParams changes one section. Values is the whole section as
// devices.config.get returned it, edited. Force accepts warnings.
type ConfigSetParams struct {
	DeviceID string          `json:"deviceId"`
	Channel  int             `json:"channel,omitempty"`
	Section  string          `json:"section"`
	Values   json.RawMessage `json:"values"`
	Force    bool            `json:"force,omitempty"`
}

// ConfigSetResult is the outcome of devices.config.set. Applied is false
// when the check failed (or has warnings and Force was not set); Follow is
// set when the device moves to a new address or port.
type ConfigSetResult struct {
	Check   ConfigCheck   `json:"check"`
	Applied bool          `json:"applied"`
	Follow  *FollowState  `json:"follow,omitempty"`
	Config  *DeviceConfig `json:"config,omitempty"`
}

// FollowState tracks a device after an address change or a restart.
//
//	waiting   VNVR is trying the new address (or waiting for the restart)
//	back      the device answers at Host:Port, which VNVR now stores
//	unchanged the device still answers at the old address (it did not apply)
//	lost      nothing answered before the timeout; VNVR stores the new
//	          address, since the device most likely took it
type FollowState struct {
	DeviceID string    `json:"deviceId"`
	Reason   string    `json:"reason"` // "network", "ports", "reboot"
	State    string    `json:"state"`
	Host     string    `json:"host"`
	Port     int       `json:"port"`
	FromHost string    `json:"fromHost"`
	FromPort int       `json:"fromPort"`
	Since    time.Time `json:"since"`
	Until    time.Time `json:"until"`
}

// PasswordChangeParams changes the password of the account VNVR logs in
// with, on the device and then in the vault.
type PasswordChangeParams struct {
	DeviceID string `json:"deviceId"`
	Password string `json:"password"`
}

func (a *App) registerConfig(s *rpc.Server) {
	s.Handle(MethodDevicesConfigGet, a.local(a.configGet))
	s.Handle(MethodDevicesConfigCheck, a.local(a.configCheck))
	s.Handle(MethodDevicesConfigSet, a.local(a.configSet))
	s.Handle(MethodDevicesPassword, a.local(a.passwordChange))
	s.Handle(MethodDevicesReboot, a.local(a.reboot))
	s.Handle(MethodDiscoveryNetworkSet, a.local(a.discoveryNetworkSet))
}

var errLocalOnly = rpc.NewError(rpc.CodeForbidden, "Only on the computer the devices are added to")

// local refuses a handler to remote sessions. Remote clients reach only the
// methods their peer allows, so this is a second fence.
func (a *App) local(h rpc.Handler) rpc.Handler {
	return func(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
		if x.Remote() || x.Actor().Kind == rpc.ActorRemote {
			return nil, errLocalOnly
		}
		return h(ctx, x, raw)
	}
}

// configDevice loads a device that can be configured: a direct LAN device
// (a vendor-cloud link has no address to change), not a remote one.
func (a *App) configDevice(ctx context.Context, id string) (*model.Device, drivers.Driver, drivers.Target, error) {
	if isToolID(id) {
		return a.toolDevice(id)
	}
	d, drv, t, err := a.loadDevice(ctx, id)
	if err != nil {
		return nil, nil, t, err
	}
	if d.Remote != nil || d.Link != model.LinkDirect || d.Info.Vendor == model.VendorRTSP {
		return nil, nil, t, errUnsupported
	}
	return d, drv, t, nil
}

func (a *App) configGet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p ConfigGetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	d, drv, t, err := a.configDevice(ctx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	if p.Channel != 0 {
		if _, err := findChannel(d, p.Channel); err != nil {
			return nil, err
		}
	}
	return a.readConfig(ctx, d, drv, t, p.Channel, p.Sections)
}

func (a *App) readConfig(ctx context.Context, d *model.Device, drv drivers.Driver, t drivers.Target, ch int, sections []string) (*DeviceConfig, error) {
	want := func(s string) bool { return len(sections) == 0 || slices.Contains(sections, s) }
	out := &DeviceConfig{DeviceID: d.ID, Channel: ch, Caps: devtools.CapsOf(drv), Errors: map[string]string{}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var authErr error
	run := func(sec string, on bool, f func(context.Context) error) {
		if !on || !want(sec) {
			return
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			rctx, cancel := context.WithTimeout(ctx, a.d.ProbeTimeout)
			defer cancel()
			err := f(rctx)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
			case errors.Is(err, drivers.ErrUnsupported), errors.Is(err, drivers.ErrNoChannel):
				out.setCap(sec, false)
			case errors.Is(err, drivers.ErrAuth), errors.Is(err, drivers.ErrLocked):
				authErr = err
			default:
				var re *rpc.Error
				if errors.As(mapErr(err), &re) {
					out.Errors[sec] = re.Message
				} else {
					out.Errors[sec] = "Could not read this from the device"
					a.log.Warn("config: read failed", "id", d.ID, "section", sec, "err", rpc.Redact(err.Error()))
				}
			}
		}()
	}
	c := out.Caps
	run(SecNetwork, c.Network, func(ctx context.Context) error {
		n, err := drv.(drivers.NetworkConfigurer).Network(ctx, t)
		if err == nil {
			mu.Lock()
			out.Network = &n
			mu.Unlock()
		}
		return err
	})
	run(SecPorts, c.Ports, func(ctx context.Context) error {
		pc, err := drv.(drivers.PortConfigurer).Ports(ctx, t)
		if err == nil {
			mu.Lock()
			out.Ports = &pc
			mu.Unlock()
		}
		return err
	})
	run(SecName, c.Name, func(ctx context.Context) error {
		s, err := drv.(drivers.NameConfigurer).DeviceName(ctx, t)
		if err == nil {
			mu.Lock()
			out.Name = &s
			mu.Unlock()
		}
		return err
	})
	run(SecTime, c.Time, func(ctx context.Context) error {
		tc, err := drv.(drivers.TimeConfigurer).TimeConfig(ctx, t)
		if err == nil {
			mu.Lock()
			out.Time = &tc
			mu.Unlock()
		}
		return err
	})
	run(SecChannelTitle, c.ChannelTitle && ch > 0, func(ctx context.Context) error {
		s, err := drv.(drivers.ChannelTitler).ChannelTitle(ctx, t, ch)
		if err == nil {
			mu.Lock()
			out.ChannelTitle = &s
			mu.Unlock()
		}
		return err
	})
	run(SecEncoding, c.Encoding && ch > 0, func(ctx context.Context) error {
		e, err := drv.(drivers.Encoder).Encoding(ctx, t, ch)
		if err == nil {
			mu.Lock()
			out.Encoding = &e
			mu.Unlock()
		}
		return err
	})
	wg.Wait()
	if authErr != nil {
		return nil, mapErr(authErr)
	}
	if ch == 0 {
		out.Caps.ChannelTitle, out.Caps.Encoding = false, false
	}
	if len(out.Errors) == 0 {
		out.Errors = nil
	}
	return out, nil
}

func (c *DeviceConfig) setCap(sec string, on bool) {
	switch sec {
	case SecNetwork:
		c.Caps.Network = on
	case SecPorts:
		c.Caps.Ports = on
	case SecName:
		c.Caps.Name = on
	case SecChannelTitle:
		c.Caps.ChannelTitle = on
	case SecTime:
		c.Caps.Time = on
	case SecEncoding:
		c.Caps.Encoding = on
	}
}

// change is a decoded, checked section write.
type change struct {
	check ConfigCheck
	apply func(ctx context.Context) error
	audit map[string]any
	after func(ctx context.Context, x *rpc.Session) *FollowState
}

func (a *App) configCheck(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p ConfigSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	d, drv, t, err := a.configDevice(ctx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	c, err := a.prepare(ctx, d, drv, t, p)
	if err != nil {
		return nil, err
	}
	return c.check, nil
}

func (a *App) configSet(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p ConfigSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	d, drv, t, err := a.configDevice(ctx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	if a.following(d.ID) {
		return nil, invalid("The device is moving to a new address. Wait until VNVR finds it.")
	}
	c, err := a.prepare(ctx, d, drv, t, p)
	if err != nil {
		return nil, err
	}
	res := ConfigSetResult{Check: c.check}
	if c.check.Blocked(p.Force) {
		return res, nil
	}
	actx, cancel := context.WithTimeout(ctx, 2*a.d.ProbeTimeout)
	err = c.apply(actx)
	cancel()
	moving := c.after != nil
	// A device that changes address may drop the connection before it
	// answers: the follow-up then tells whether it took the change.
	if err != nil && !(moving && errors.Is(mapErr(err), errUnreachable)) {
		return nil, mapErr(err)
	}
	res.Applied = true
	c.audit["deviceId"], c.audit["section"] = d.ID, p.Section
	if isToolID(d.ID) {
		delete(c.audit, "deviceId")
		c.audit["host"], c.audit["added"] = d.Host, false
	}
	if p.Channel > 0 {
		c.audit["channel"] = p.Channel
	}
	a.audit(ctx, x, "device.config", d.Name, c.audit)
	if moving {
		res.Follow = c.after(ctx, x)
	}
	if res.Follow == nil {
		res.Config, _ = a.readConfig(ctx, d, drv, t, p.Channel, []string{p.Section})
	}
	return res, nil
}

func decodeValues(raw json.RawMessage, v any) error {
	if len(raw) == 0 {
		return invalid("Invalid parameters")
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	if err := dec.Decode(v); err != nil {
		return invalid("Invalid parameters")
	}
	return nil
}

// prepare decodes and checks one section and builds its write.
func (a *App) prepare(ctx context.Context, d *model.Device, drv drivers.Driver, t drivers.Target, p ConfigSetParams) (*change, error) {
	caps := devtools.CapsOf(drv)
	rctx, cancel := context.WithTimeout(ctx, a.d.ProbeTimeout)
	defer cancel()
	switch p.Section {
	case SecNetwork:
		if !caps.Network {
			return nil, errUnsupported
		}
		nc := drv.(drivers.NetworkConfigurer)
		var n drivers.NetConfig
		if err := decodeValues(p.Values, &n); err != nil {
			return nil, err
		}
		old, err := nc.Network(rctx, t)
		if err != nil {
			return nil, mapErr(err)
		}
		n = devtools.NormalizeNet(n)
		n.MAC = old.MAC
		chk := CheckNetwork(old, n, a.netEnv(ctx, d.ID))
		moved := (!n.DHCP && n.Address != old.Address) || (n.DHCP && !old.DHCP)
		c := &change{
			check: chk,
			apply: func(ctx context.Context) error { return nc.SetNetwork(ctx, t, n) },
			audit: map[string]any{"from": netSummary(old), "to": netSummary(n)},
		}
		if moved {
			c.after = func(_ context.Context, _ *rpc.Session) *FollowState {
				host := n.Address
				if n.DHCP {
					host = ""
				}
				return a.follow(*d, t, "network", host, d.Port, old.MAC)
			}
		}
		return c, nil
	case SecPorts:
		if !caps.Ports {
			return nil, errUnsupported
		}
		pc := drv.(drivers.PortConfigurer)
		var n drivers.PortConfig
		if err := decodeValues(p.Values, &n); err != nil {
			return nil, err
		}
		old, err := pc.Ports(rctx, t)
		if err != nil {
			return nil, mapErr(err)
		}
		c := &change{
			check: CheckPorts(old, n),
			apply: func(ctx context.Context) error { return pc.SetPorts(ctx, t, n) },
			audit: map[string]any{"from": old, "to": n},
		}
		if n.HTTP != 0 && n.HTTP != old.HTTP {
			c.after = func(_ context.Context, _ *rpc.Session) *FollowState {
				return a.follow(*d, t, "ports", d.Host, n.HTTP, "")
			}
		}
		if n.RTSP != 0 && n.RTSP != old.RTSP {
			a.closeDeviceStreams(d.ID, "Ports changed")
		}
		return c, nil
	case SecName:
		if !caps.Name {
			return nil, errUnsupported
		}
		var s string
		if err := decodeValues(p.Values, &s); err != nil {
			return nil, err
		}
		s = strings.TrimSpace(s)
		nc := drv.(drivers.NameConfigurer)
		return &change{
			check: devtools.CheckName(s),
			apply: func(ctx context.Context) error { return nc.SetDeviceName(ctx, t, s) },
			audit: map[string]any{"to": s},
		}, nil
	case SecChannelTitle:
		if !caps.ChannelTitle {
			return nil, errUnsupported
		}
		if _, err := findChannel(d, p.Channel); err != nil || p.Channel < 1 {
			return nil, errChannelNotFound
		}
		var s string
		if err := decodeValues(p.Values, &s); err != nil {
			return nil, err
		}
		s = strings.TrimSpace(s)
		ct := drv.(drivers.ChannelTitler)
		ch := p.Channel
		return &change{
			check: devtools.CheckChannelTitle(s),
			apply: func(ctx context.Context) error {
				if err := ct.SetChannelTitle(ctx, t, ch, s); err != nil {
					return err
				}
				// VNVR shows the device's channel names: keep them in step.
				a.renameChannel(ctx, d.ID, ch, s)
				return nil
			},
			audit: map[string]any{"to": s},
		}, nil
	case SecTime:
		if !caps.Time {
			return nil, errUnsupported
		}
		var n drivers.TimeConfig
		if err := decodeValues(p.Values, &n); err != nil {
			return nil, err
		}
		n.NTPServer = strings.TrimSpace(n.NTPServer)
		tc := drv.(drivers.TimeConfigurer)
		return &change{
			check: CheckTime(n),
			apply: func(ctx context.Context) error { return tc.SetTimeConfig(ctx, t, n) },
			audit: map[string]any{"ntp": n.NTPEnabled, "server": n.NTPServer, "offsetSec": n.OffsetSec},
		}, nil
	case SecEncoding:
		if !caps.Encoding {
			return nil, errUnsupported
		}
		if _, err := findChannel(d, p.Channel); err != nil || p.Channel < 1 {
			return nil, errChannelNotFound
		}
		enc := drv.(drivers.Encoder)
		var n drivers.EncodeConfig
		if err := decodeValues(p.Values, &n); err != nil {
			return nil, err
		}
		old, err := enc.Encoding(rctx, t, p.Channel)
		if err != nil {
			return nil, mapErr(err)
		}
		n.MainOptions, n.SubOptions = nil, nil
		ch := p.Channel
		return &change{
			check: CheckEncoding(n, old.MainOptions, old.SubOptions),
			apply: func(ctx context.Context) error {
				if err := enc.SetEncoding(ctx, t, ch, n); err != nil {
					return err
				}
				// Open streams carry the old codec and size: reopen them.
				a.closeDeviceStreams(d.ID, "Encoding changed")
				return nil
			},
			audit: map[string]any{"main": streamSummary(n.Main), "sub": streamSummary(n.Sub)},
		}, nil
	}
	return nil, invalid("Invalid parameters")
}

func netSummary(n drivers.NetConfig) map[string]any {
	if n.DHCP {
		return map[string]any{"dhcp": true}
	}
	return map[string]any{"address": n.Address, "mask": n.Mask, "gateway": n.Gateway, "dns": strings.TrimSpace(n.DNS1 + " " + n.DNS2)}
}

func streamSummary(s drivers.StreamConfig) string {
	return s.Codec + " " + strconv.Itoa(s.Width) + "x" + strconv.Itoa(s.Height) + " " + strconv.Itoa(s.FPS) + "fps " + strconv.Itoa(s.BitrateKbps) + "kbps"
}

func (a *App) renameChannel(ctx context.Context, id string, ch int, name string) {
	d, err := a.d.Store.GetDevice(ctx, id)
	if err != nil {
		return
	}
	for i := range d.Channels {
		if d.Channels[i].Index == ch {
			d.Channels[i].Name = name
		}
	}
	if a.d.Store.PutDevice(ctx, *d) == nil {
		a.notify(rpc.NotifyDevicesChanged, nil)
	}
}

// netEnv gathers what CheckNetwork needs: other devices' hosts, this
// computer's networks and an "address in use" probe.
func (a *App) netEnv(ctx context.Context, id string) NetEnv {
	env := NetEnv{InUse: devtools.AddressInUse}
	if ds, err := a.d.Store.ListDevices(ctx); err == nil {
		for _, d := range ds {
			if d.ID != id && d.Host != "" {
				env.OtherHosts = append(env.OtherHosts, d.Host)
			}
		}
	}
	if a.d.LocalNets != nil {
		env.LocalNets = a.d.LocalNets()
	} else {
		env.LocalNets = devtools.LocalNets()
	}
	return env
}

// ---- password and restart ----

func (a *App) passwordChange(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p PasswordChangeParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	d, drv, t, err := a.configDevice(ctx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	err = devtools.ChangePassword(ctx, drv, t, p.Password, a.timing())
	if errors.Is(err, devtools.ErrNotAccepted) {
		a.audit(ctx, x, "device.password", d.Name, map[string]any{"deviceId": d.ID, "stored": false})
		return nil, invalid("The device took the request but does not accept the new password yet. VNVR keeps the old one; try again, or edit the login in the device's properties.")
	}
	if err != nil {
		return nil, toolErr(err)
	}
	// Store the new password only once the device accepts it.
	nc := t.Creds
	nc.Password = p.Password
	if isToolID(d.ID) {
		a.toolUpdate(d.ID, func(t *drivers.Target) { t.Creds = nc })
		a.audit(ctx, x, "device.password", d.Name, map[string]any{"host": d.Host, "added": false})
		return rpc.DeviceResult{Device: *d}, nil
	}
	if err := a.putCreds(d.ID, nc); err != nil {
		return nil, err
	}
	a.closeDeviceStreams(d.ID, "Login changed")
	a.stopEvents(d.ID)
	a.startEvents(d)
	a.audit(ctx, x, "device.password", d.Name, map[string]any{"deviceId": d.ID, "stored": true})
	a.withCaps(d)
	return rpc.DeviceResult{Device: *d}, nil
}

func (a *App) reboot(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.DeviceIDParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	d, drv, t, err := a.configDevice(ctx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	rb, ok := drv.(drivers.Rebooter)
	if !ok {
		return nil, errUnsupported
	}
	if a.following(d.ID) {
		return nil, invalid("The device is moving to a new address. Wait until VNVR finds it.")
	}
	rctx, cancel := context.WithTimeout(ctx, a.d.ProbeTimeout)
	err = rb.Reboot(rctx, t)
	cancel()
	if err != nil && !errors.Is(mapErr(err), errUnreachable) {
		return nil, mapErr(err)
	}
	a.audit(ctx, x, "device.reboot", d.Name, map[string]any{"deviceId": d.ID})
	a.closeDeviceStreams(d.ID, "Device restarting")
	return a.follow(*d, t, "reboot", d.Host, d.Port, ""), nil
}

// ---- following a device to its new address ----

type followers struct {
	mu sync.Mutex
	m  map[string]*FollowState
}

func (a *App) following(id string) bool {
	a.fol.mu.Lock()
	defer a.fol.mu.Unlock()
	s, ok := a.fol.m[id]
	return ok && s.State == "waiting"
}

func (a *App) followEvery() time.Duration {
	if a.d.FollowEvery > 0 {
		return a.d.FollowEvery
	}
	return 3 * time.Second
}

func (a *App) followTimeout() time.Duration {
	if a.d.FollowTimeout > 0 {
		return a.d.FollowTimeout
	}
	return 3 * time.Minute
}

// follow starts watching d after a change that moves it (host "" means
// DHCP: find it again by MAC with a LAN scan) or restarts it. It returns the
// first state and reports the rest as devices.follow notifications.
func (a *App) follow(d model.Device, t drivers.Target, reason, host string, port int, mac string) *FollowState {
	now := time.Now()
	st := &FollowState{DeviceID: d.ID, Reason: reason, State: "waiting", Host: host, Port: port,
		FromHost: d.Host, FromPort: d.Port, Since: now, Until: now.Add(a.followTimeout())}
	a.fol.mu.Lock()
	if a.fol.m == nil {
		a.fol.m = map[string]*FollowState{}
	}
	a.fol.m[d.ID] = st
	first := *st
	a.fol.mu.Unlock()
	a.notify(NotifyDevicesFollow, first)
	drv, _ := a.driver(d.Info.Vendor)
	a.folWG.Add(1)
	go func() {
		defer a.folWG.Done()
		a.followLoop(d, drv, t, st, mac)
	}()
	return &first
}

func (a *App) followLoop(d model.Device, drv drivers.Driver, t drivers.Target, st *FollowState, mac string) {
	ctx := a.folCtx
	spec := devtools.FollowSpec{
		FromHost: st.FromHost, FromPort: st.FromPort, Host: st.Host, Port: st.Port,
		Reboot:  st.Reason == "reboot",
		Answers: devtools.Answers(drv, t, min(a.d.ProbeTimeout, 5*time.Second)),
		Every:   a.followEvery(), Timeout: a.followTimeout(), Since: st.Since,
	}
	if mac != "" && a.d.Scan != nil {
		spec.Find = func(ctx context.Context) string { return a.findByMAC(ctx, mac) }
	}
	r, err := devtools.Follow(ctx, spec)
	if err != nil {
		return
	}
	state, host, port := r.State, r.Host, r.Port
	if isToolID(d.ID) {
		if (state == devtools.StateBack || state == devtools.StateLost) && host != "" {
			a.toolUpdate(d.ID, func(t *drivers.Target) { t.Host, t.Port = host, port })
		}
	} else if state == devtools.StateBack || state == devtools.StateLost {
		if host != "" && (host != d.Host || port != d.Port) {
			if cur, err := a.d.Store.GetDevice(ctx, d.ID); err == nil {
				cur.Host, cur.Port = host, port
				if a.d.Store.PutDevice(ctx, *cur) == nil {
					a.closeDeviceStreams(d.ID, "Address changed")
					a.stopEvents(d.ID)
					a.startEvents(cur)
					a.notify(rpc.NotifyDevicesChanged, nil)
				}
			}
		} else if state == devtools.StateBack {
			a.stopEvents(d.ID)
			a.startEvents(&d)
		}
	}
	a.fol.mu.Lock()
	st.State, st.Host, st.Port = state, host, port
	s := *st
	a.fol.mu.Unlock()
	a.notify(NotifyDevicesFollow, s)
	a.log.Info("config: follow done", "id", d.ID, "reason", st.Reason, "state", state)
}

func (a *App) findByMAC(ctx context.Context, mac string) string {
	sctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	found, err := a.d.Scan(sctx, 3*time.Second)
	if err != nil {
		return ""
	}
	for _, f := range found {
		if strings.EqualFold(f.MAC, mac) {
			return f.Host
		}
	}
	return ""
}

// ---- network of a device not added yet (bulk IP) ----

// MethodDiscoveryNetworkSet sets the network of a device found by a scan but
// not added: the installer gives each new camera its address before adding
// it. The device is checked by MAC, so a write never lands on another device
// that answers at the same (factory default) address.
const MethodDiscoveryNetworkSet = "discovery.network.set"

// DiscoveryNetworkParams addresses a found device and its new network.
type DiscoveryNetworkParams struct {
	Host     string            `json:"host"`
	Port     int               `json:"port,omitempty"`
	Vendor   model.Vendor      `json:"vendor"`
	MAC      string            `json:"mac,omitempty"`
	Username string            `json:"username"`
	Password string            `json:"password"`
	Network  drivers.NetConfig `json:"network"`
	Force    bool              `json:"force,omitempty"`
}

// DiscoveryNetworkResult says what happened: State is "back" (answers at
// Host), "unchanged" (still at the old address) or "lost".
type DiscoveryNetworkResult struct {
	Check   ConfigCheck `json:"check"`
	Applied bool        `json:"applied"`
	State   string      `json:"state,omitempty"`
	Host    string      `json:"host,omitempty"`
}

func (a *App) discoveryNetworkSet(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p DiscoveryNetworkParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if _, ok := devtools.IPv4(p.Host); !ok || p.Network.DHCP {
		return nil, invalid("Invalid parameters")
	}
	drv, err := a.driver(p.Vendor)
	if err != nil {
		return nil, err
	}
	nc, ok := drv.(drivers.NetworkConfigurer)
	if !ok {
		return nil, errUnsupported
	}
	t := drivers.Target{Host: p.Host, Port: p.Port, Creds: model.Credentials{Username: p.Username, Password: p.Password}}
	old, err := devtools.ReadNetwork(ctx, nc, t, p.MAC, a.timing())
	if err != nil {
		return nil, toolErr(err)
	}
	n := p.Network
	n.MAC = old.MAC
	chk := CheckNetwork(old, n, a.netEnv(ctx, ""))
	res := DiscoveryNetworkResult{Check: chk}
	if chk.Blocked(p.Force) {
		return res, nil
	}
	if err := devtools.ApplyNetwork(ctx, nc, t, n, a.timing()); err != nil {
		return nil, mapErr(err)
	}
	res.Applied = true
	a.audit(ctx, x, "device.network", p.Host, map[string]any{"from": netSummary(old), "to": netSummary(n), "added": false})
	if n.Address == old.Address {
		res.State, res.Host = devtools.StateBack, n.Address
		return res, nil
	}
	r, err := devtools.Follow(ctx, devtools.FollowSpec{
		FromHost: old.Address, FromPort: t.Port, Host: n.Address, Port: t.Port,
		Answers: devtools.Answers(drv, t, min(a.d.ProbeTimeout, 5*time.Second)),
		Every:   a.followEvery(), Timeout: min(a.followTimeout(), 90*time.Second),
	})
	if err != nil {
		return nil, err
	}
	res.State, res.Host = r.State, r.Host
	return res, nil
}
