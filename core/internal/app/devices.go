package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vnvr-app/vnvr-desktop/core/internal/diag"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/link"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

func (a *App) devicesList(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
	list, err := a.d.Store.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []model.Device{}
	}
	for i := range list {
		a.withCaps(&list[i])
	}
	groups := a.listGroups(ctx, list)
	return rpc.DevicesListResult{Devices: list, Groups: groups, Order: a.listOrder(ctx, list, groups)}, nil
}

// autoOrder is the order vendors are tried when devices.add has no vendor:
// native APIs first (richer info), ONVIF last. RTSP is never guessed.
var autoOrder = []model.Vendor{model.VendorHikvision, model.VendorDahua, model.VendorONVIF}

// errRank orders probe failures: the most telling one is reported.
func errRank(err error) int {
	switch {
	case errors.Is(err, drivers.ErrLocked):
		return 4
	case errors.Is(err, drivers.ErrAuth), errors.Is(err, drivers.ErrRTSPDigest):
		return 3
	case errors.Is(err, drivers.ErrUnsupported):
		return 2
	case errors.Is(err, drivers.ErrUnreachable):
		return 1
	}
	return 0
}

// normalizeAdd validates params and fills defaults. It returns the device
// skeleton (no id yet) and the credentials.
func (a *App) normalizeAdd(p *rpc.DevicesAddParams) (model.Device, model.Credentials, error) {
	if p.Vendor == model.VendorPhone {
		return model.Device{}, model.Credentials{}, invalid("A phone adds itself, in VNVR on the phone")
	}
	if p.Vendor == model.VendorWebcam {
		d, err := a.normalizeWebcam(p)
		return d, model.Credentials{}, err
	}
	creds := model.Credentials{Username: p.Username, Password: p.Password, VideoKey: p.VideoKey}
	d := model.Device{Name: strings.TrimSpace(p.Name), Host: strings.TrimSpace(p.Host), Port: p.Port}
	if utf8.RuneCountInString(d.Name) > 100 || len(p.Username) > 128 || len(p.Password) > 256 || len(p.VideoKey) > maxVideoKey {
		return d, creds, invalid("Invalid parameters")
	}
	switch p.Link {
	case model.LinkDirect:
		if p.Serial != "" {
			return d, creds, invalid("serial is only for a cloud link")
		}
	default:
		// Reached by serial through a vendor service: no host or port.
		prov, ok := a.d.Links.Get(p.Link)
		if !ok {
			if validLinkName(p.Link) {
				return d, creds, errUnsupported
			}
			return d, creds, invalid("Unsupported link")
		}
		serial, err := prov.Normalize(p.Serial)
		if err != nil {
			return d, creds, invalid("Invalid serial number")
		}
		if p.Vendor != "" && p.Vendor != prov.Vendor() {
			return d, creds, invalid("This link is for another vendor")
		}
		d.Host, d.Port, d.Link, d.CloudSerial = "", 0, p.Link, serial
		d.Info.Vendor = prov.Vendor()
		return d, creds, nil
	}
	if p.Port < 0 || p.Port > 65535 {
		return d, creds, invalid("Invalid port")
	}
	vendor := p.Vendor
	if vendor == "" && p.RTSPURL != "" {
		vendor = model.VendorRTSP
	}
	if vendor != "" {
		if _, ok := a.d.Drivers.Get(vendor); !ok {
			return d, creds, invalid("Unsupported vendor")
		}
	}
	d.Info.Vendor = vendor

	if vendor == model.VendorRTSP {
		r, err := parseRTSPURL(p.RTSPURL, &creds)
		if err != nil {
			return d, creds, err
		}
		d.RTSPURL = r.url
		if d.Host == "" {
			d.Host = r.host
		}
		if d.Port == 0 {
			d.Port = r.port
		}
	} else if p.RTSPURL != "" {
		return d, creds, invalid("rtspUrl is only for vendor rtsp")
	}
	if d.Host == "" || len(d.Host) > 253 || strings.ContainsAny(d.Host, "/@ ") {
		return d, creds, invalid("Invalid host")
	}
	if h, port, err := net.SplitHostPort(d.Host); err == nil && d.Port == 0 {
		// Accept "host:port" in the host field.
		d.Host = h
		d.Port, _ = strconv.Atoi(port)
	}
	if d.Port == 0 {
		d.Port = 80
	}
	return d, creds, nil
}

type rtspAddr struct {
	url  string // without credentials
	host string
	port int
}

// parseRTSPURL checks a stream address. Credentials typed into it go to c
// (the vault), unless c already has them, and never stay in the URL.
func parseRTSPURL(raw string, c *model.Credentials) (rtspAddr, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "rtsp" && u.Scheme != "rtsps") || u.Hostname() == "" || len(raw) > 2048 {
		return rtspAddr{}, invalid("Invalid RTSP URL")
	}
	if u.User != nil {
		if c.Username == "" {
			c.Username = u.User.Username()
		}
		if pw, ok := u.User.Password(); ok && c.Password == "" {
			c.Password = pw
		}
		u.User = nil
	}
	r := rtspAddr{url: u.String(), host: u.Hostname(), port: 554}
	if ps := u.Port(); ps != "" {
		r.port, _ = strconv.Atoi(ps)
	}
	return r, nil
}

// duplicateOf reports whether d (not yet stored, or being edited) reaches the
// same device as one in list, other than itself.
func duplicateOf(d model.Device, list []model.Device) bool {
	for _, e := range list {
		if e.ID == d.ID && d.ID != "" {
			continue
		}
		if d.Link != model.LinkDirect || e.Link != model.LinkDirect {
			if d.Link == e.Link && strings.EqualFold(e.CloudSerial, d.CloudSerial) {
				return true
			}
			continue
		}
		if d.Info.Vendor.Attached() || e.Info.Vendor.Attached() {
			if d.Info.Vendor == e.Info.Vendor && d.Info.Serial == e.Info.Serial {
				return true
			}
			continue
		}
		if d.Info.Vendor == model.VendorRTSP {
			if e.RTSPURL == d.RTSPURL {
				return true
			}
		} else if e.Info.Vendor != model.VendorRTSP && strings.EqualFold(e.Host, d.Host) && e.Port == d.Port {
			return true
		}
	}
	return false
}

// soloName names the only channel of a camera after the camera, so a camera
// on its own or in a group shows the name the user gave it.
func soloName(d *model.Device) {
	if len(d.Channels) == 1 {
		d.Channels[0].Name = d.Name
	}
}

func (a *App) devicesAdd(ctx context.Context, x *rpc.Session, raw json.RawMessage) (res any, err error) {
	var p rpc.DevicesAddParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.Vendor == model.VendorWebcam && x.Actor().Kind != rpc.ActorLocal {
		return nil, errWebcamLocal
	}
	d, creds, err := a.normalizeAdd(&p)
	if err != nil {
		return nil, err
	}

	a.addMu.Lock()
	defer a.addMu.Unlock()

	existing, err := a.d.Store.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	if duplicateOf(d, existing) {
		return nil, errDuplicate
	}
	if p.GroupID != "" {
		if err := a.checkGroup(ctx, p.GroupID); err != nil {
			return nil, err
		}
	}

	// Recorded for diag.report; cause is the failure under the answer.
	at := a.beginAttempt(&p, &d, creds)
	var cause error
	base := ctx
	ctx = diag.With(ctx, at.trace)
	defer func() { a.endAttempt(base, at, &d, err, cause) }()

	candidates := []model.Vendor{d.Info.Vendor}
	// Many Dahua/Imou and Hikvision firmwares disable their own HTTP API
	// (404 or no answer) but keep ONVIF on; fall back to it for those.
	if v := d.Info.Vendor; d.Link == model.LinkDirect && (v == model.VendorHikvision || v == model.VendorDahua) {
		if _, ok := a.d.Drivers.Get(model.VendorONVIF); ok {
			candidates = append(candidates, model.VendorONVIF)
		}
	}
	if d.Info.Vendor == "" {
		candidates = nil
		for _, v := range autoOrder {
			if _, ok := a.d.Drivers.Get(v); ok {
				candidates = append(candidates, v)
			}
		}
		if len(candidates) == 0 {
			return nil, errUnsupported
		}
	}

	var prov link.Provider
	if d.Link != model.LinkDirect {
		prov, _ = a.d.Links.Get(d.Link)
		// Reach the device first, so a wrong serial or an offline device gets
		// its own message instead of a generic probe failure.
		if err := prov.Check(d.CloudSerial, creds); err != nil {
			cause = err
			a.linkSteps(at, d.CloudSerial)
			a.log.Info("device add: link check", "link", string(d.Link), "serial", maskSerial(d.CloudSerial), "err", rpc.Redact(strings.ReplaceAll(err.Error(), d.CloudSerial, maskSerial(d.CloudSerial))))
			prov.Forget(d.CloudSerial)
			switch {
			case errors.Is(err, drivers.ErrAuth):
				return nil, errDeviceAuth
			case errors.Is(err, drivers.ErrLocked):
				return nil, errDeviceLocked
			case errors.Is(err, link.ErrNotFound):
				return nil, errCloudNotFound
			case errors.Is(err, link.ErrLogin):
				return nil, errCloudLogin
			case errors.Is(err, link.ErrSignIn):
				return nil, errCloudSignIn
			}
			return nil, errCloudNoPath
		}
	}
	t := a.target(&d, creds)
	var info *model.DeviceInfo
	var drv drivers.Driver
	var best error
	for _, v := range candidates {
		dr, _ := a.d.Drivers.Get(v)
		i, nt, err := a.probe(diag.WithDriver(ctx, string(v)), &d, dr, t)
		if err == nil {
			info, drv, t = i, dr, nt
			break
		}
		a.log.Info("device add: probe", "driver", string(v), "err", rpc.Redact(err.Error()))
		if best == nil || errRank(err) > errRank(best) {
			best = err
		}
		// A driver that recognised the device but refused the login settles it.
		if errors.Is(err, drivers.ErrAuth) || errors.Is(err, drivers.ErrLocked) || ctx.Err() != nil {
			break
		}
	}
	if info == nil {
		cause = best
		a.log.Info("device add: probe failed", "vendor", string(d.Info.Vendor), "err", rpc.Redact(best.Error()))
		return nil, mapErr(best)
	}
	if duplicateOf(d, existing) {
		return nil, errDuplicate // added before, at the port just found
	}
	if ts, ok := drv.(drivers.Tester); ok {
		// The system may be asking the user to allow the camera.
		tctx, cancel := context.WithTimeout(ctx, webcamTestTimeout)
		err := ts.Test(tctx, t)
		cancel()
		if err != nil {
			cause = err
			a.log.Info("device add: test failed", "driver", string(drv.Vendor()), "err", rpc.Redact(err.Error()))
			return nil, mapErr(err)
		}
	}
	info.Vendor = drv.Vendor()
	d.Info = *info

	cctx, cancel := context.WithTimeout(diag.WithDriver(ctx, string(drv.Vendor())), a.channelsTimeout(&d, info))
	channels, err := drv.Channels(cctx, t)
	cancel()
	if errors.Is(err, drivers.ErrUnsupported) {
		channels, err = defaultChannels(info.ChannelCount), nil
	}
	if err != nil {
		cause = err
		a.log.Info("device add: channels failed", "driver", string(drv.Vendor()), "err", rpc.Redact(err.Error()))
		return nil, mapErr(err)
	}
	d.Channels = channels
	if d.Info.NoAPI {
		d.Info.ChannelCount = len(channels)
	}
	d.Info.VideoLock = a.lookAtDevice(ctx, &d, drv, t)
	if l := d.Info.VideoLock; l == model.VideoLockWrong || l == model.VideoLockNeeded && p.AskVideoKey {
		cause = lockErr(l)
		return nil, cause
	}
	if d.Name == "" {
		d.Name = info.Model
		if d.Name == "" {
			d.Name = d.Host
		}
		if d.Name == "" {
			d.Name = maskSerial(d.CloudSerial)
		}
	}
	if p.GroupID != "" {
		if len(d.Channels) != 1 {
			return nil, errGroupNotCamera
		}
		d.GroupID = p.GroupID
	}
	soloName(&d)

	for {
		if d.ID, err = newID(); err != nil {
			return nil, err
		}
		if _, err := a.d.Store.GetDevice(ctx, d.ID); errors.Is(err, store.ErrNotFound) {
			break
		} else if err != nil {
			return nil, err
		}
	}
	if err := a.putCreds(d.ID, creds); err != nil {
		return nil, err
	}
	if err := a.d.Store.PutDevice(ctx, d); err != nil {
		_ = a.d.Vault.Delete(vaultKey(d.ID))
		return nil, err
	}
	a.log.Info("device added", "id", d.ID, "vendor", string(d.Info.Vendor), "channels", len(d.Channels))
	a.startEvents(&d)
	a.notify(rpc.NotifyDevicesChanged, nil)
	a.withCaps(&d)
	return rpc.DeviceResult{Device: d}, nil
}

func defaultChannels(n int) []model.Channel {
	n = max(n, 1)
	out := make([]model.Channel, n)
	for i := range out {
		out[i] = model.Channel{Index: i + 1, Name: fmt.Sprintf("Channel %d", i+1), Online: true}
	}
	return out
}

func (a *App) devicesRemove(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.DeviceIDParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.DeviceID == "" {
		return nil, invalid("Invalid parameters")
	}
	if err := a.removeDevice(ctx, p.DeviceID); err != nil {
		return nil, err
	}
	a.notify(rpc.NotifyDevicesChanged, nil)
	return struct{}{}, nil
}

// removeDevice deletes a device with its login and everything that hangs on it.
func (a *App) removeDevice(ctx context.Context, id string) error {
	removed, err := a.d.Store.GetDevice(ctx, id)
	if err != nil {
		return mapErr(err)
	}
	a.closeDeviceStreams(id, "Device removed")
	a.stopEvents(id)
	a.repeats.forget(id)
	a.alerts.ForgetTroubles(id)
	if removed.Info.Vendor == model.VendorPhone && a.d.Phones != nil {
		a.d.Phones.End(removed.Info.Serial)
	}
	if err := a.d.Store.DeleteDevice(ctx, id); err != nil {
		return mapErr(err)
	}
	if err := a.d.Vault.Delete(vaultKey(id)); err != nil {
		a.log.Warn("device removed but its vault entry was not", "id", id, "err", rpc.Redact(err.Error()))
	}
	if p, ok := a.d.Links.Get(removed.Link); ok && removed.Link != model.LinkDirect {
		p.Forget(removed.CloudSerial)
	}
	_ = a.d.Vault.Delete(vaultBase + id) // only imported devices have one
	a.forgetSecurity(ctx, id)
	a.forgetDiag(id)
	a.locks.forget(id)
	a.refreshAlertRules(ctx) // its rules went with it
	a.log.Info("device removed", "id", id)
	return nil
}

func (a *App) devicesRefresh(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.DeviceIDParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	d, drv, t, err := a.loadDevice(ctx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	if err := a.rereadDevice(ctx, d, drv, t); err != nil {
		return nil, err
	}
	a.notify(rpc.NotifyDevicesChanged, nil)
	a.withCaps(d)
	return rpc.DeviceResult{Device: *d}, nil
}

// rereadDevice asks the device for its details and channels again and saves
// them.
func (a *App) rereadDevice(ctx context.Context, d *model.Device, drv drivers.Driver, t drivers.Target) error {
	typed := d.Port
	info, t, err := a.probe(ctx, d, drv, t)
	if err != nil {
		return mapErr(err)
	}
	if d.Port != typed {
		// The right port may be that of a device added since.
		list, err := a.d.Store.ListDevices(ctx)
		if err != nil {
			return err
		}
		if duplicateOf(*d, list) {
			return errDuplicate
		}
		a.log.Info("device: port corrected", "id", d.ID, "from", typed, "to", d.Port)
	}
	cctx, cancel := context.WithTimeout(ctx, a.channelsTimeout(d, info))
	channels, err := drv.Channels(cctx, t)
	cancel()
	if errors.Is(err, drivers.ErrUnsupported) {
		channels, err = defaultChannels(info.ChannelCount), nil
	}
	if err != nil {
		return mapErr(err)
	}
	info.Vendor = d.Info.Vendor
	takeChannels(d, *info, channels)
	if len(d.Channels) != 1 {
		d.GroupID = "" // a camera became a recorder: it leaves its group
	}
	soloName(d)
	if err := a.d.Store.PutDevice(ctx, *d); err != nil {
		return err
	}
	if d.Port != typed {
		a.stopEvents(d.ID)
		a.startEvents(d)
	}
	return nil
}

// withCaps fills Device.Capabilities from the optional driver interfaces.
func (a *App) withCaps(d *model.Device) {
	d.Capabilities = []string{}
	drv, ok := a.d.Drivers.Get(d.Info.Vendor)
	if !ok {
		return
	}
	_, replays := drv.(drivers.Playback)
	if !replays {
		_, _, replays = a.streamDriver(d, drivers.Target{Host: d.Host, RTSPURL: d.RTSPURL})
	}
	if replays {
		d.Capabilities = append(d.Capabilities, model.CapPlayback)
		// Every playback driver hands out an RTSP URL, which the speed
		// proxy can play faster.
		if a.d.Speed != nil {
			d.Capabilities = append(d.Capabilities, model.CapSpeed)
		}
	}
	if _, ok := drv.(drivers.PTZ); ok {
		d.Capabilities = append(d.Capabilities, model.CapPTZ)
	}
	// Whether a camera really has a speaker shows when talk is opened: every
	// vendor's source can carry one.
	d.Capabilities = append(d.Capabilities, model.CapTalk)
	if _, ok := drv.(drivers.EventSource); ok {
		d.Capabilities = append(d.Capabilities, model.CapEvents)
	}
}

// maskSerial shortens a serial number for logs: first and last three characters.
func maskSerial(s string) string {
	if len(s) <= 6 {
		return "•••"
	}
	return s[:3] + "•••" + s[len(s)-3:]
}

// validLinkName: a link this core may offer in another build (refused as
// unsupported rather than invalid).
func validLinkName(l model.Link) bool {
	switch l {
	case model.LinkDahuaP2P:
		return true
	}
	return false
}
