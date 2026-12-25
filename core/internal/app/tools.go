package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/devtools"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// The Tools page: scan everything on the LAN, and
// configure a camera or recorder that is not added to VNVR. tools.connect
// logs in and returns a short-lived tool id; the device-config methods
// (devices.config.*, devices.password.change, devices.reboot) accept that id
// in place of a device id, so the page reuses the same dialog, checks and
// follow-up as an added device. A tool login lives in memory only: it is
// never written to the vault or the database.

const (
	MethodToolsScan    = "tools.scan"
	MethodToolsConnect = "tools.connect"
	MethodToolsClose   = "tools.close"
	// MethodToolsActivate gives a factory-new device its admin password.
	MethodToolsActivate = "tools.activate"

	toolPrefix = "tool-"
	// toolIdle is how long an unused tool login is kept.
	toolIdle = 30 * time.Minute
	// toolScanTimeout bounds a Tools scan: protocol listen time plus the
	// TCP sweep and the neighbour table.
	toolScanTimeout = 15 * time.Second
)

// HostScanFunc scans every device on the local networks (discovery.ScanHosts).
type HostScanFunc func(ctx context.Context, timeout time.Duration) ([]model.Host, error)

// ToolHost is one scan row; DeviceID is set when the address belongs to a
// device already added to VNVR.
type ToolHost struct {
	model.Host
	DeviceID string `json:"deviceId,omitempty"`
}

// ToolsScanParams sets the protocol listen time (default 3 s, at most 10 s).
type ToolsScanParams struct {
	TimeoutMs int `json:"timeoutMs,omitempty"`
}

// ToolsScanResult lists what the scan saw.
type ToolsScanResult struct {
	Hosts []ToolHost `json:"hosts"`
}

// ToolsConnectParams logs in to a device by address. Vendor is a hint from
// the scan; empty tries Hikvision, Dahua, then ONVIF.
type ToolsConnectParams struct {
	Host     string       `json:"host"`
	Port     int          `json:"port,omitempty"`
	Vendor   model.Vendor `json:"vendor,omitempty"`
	MAC      string       `json:"mac,omitempty"`
	Username string       `json:"username"`
	Password string       `json:"password"`
}

// ToolsConnectResult is either a tool login (ID, prefixed "tool-") or, when
// the device is already in VNVR, its DeviceID: configure that one instead,
// with the login VNVR keeps.
type ToolsConnectResult struct {
	ID       string           `json:"id,omitempty"`
	DeviceID string           `json:"deviceId,omitempty"`
	Vendor   model.Vendor     `json:"vendor,omitempty"`
	Info     model.DeviceInfo `json:"info"`
	Host     string           `json:"host,omitempty"`
	Port     int              `json:"port,omitempty"`
	Caps     ConfigCaps       `json:"caps"`
}

type toolLogin struct {
	id     string
	vendor model.Vendor
	info   model.DeviceInfo
	target drivers.Target
	used   time.Time
}

type toolLogins struct {
	mu sync.Mutex
	m  map[string]*toolLogin
}

func isToolID(id string) bool { return strings.HasPrefix(id, toolPrefix) }

func (a *App) registerTools(s *rpc.Server) {
	s.Handle(MethodToolsScan, a.local(a.toolsScan))
	s.Handle(MethodToolsConnect, a.local(a.toolsConnect))
	s.Handle(MethodToolsClose, a.local(a.toolsClose))
	s.Handle(MethodToolsActivate, a.local(a.toolsActivate))
}

func (a *App) toolsScan(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p ToolsScanParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.TimeoutMs < 0 {
		return nil, invalid("Invalid parameters")
	}
	timeout := defaultScan
	if p.TimeoutMs > 0 {
		timeout = min(time.Duration(p.TimeoutMs)*time.Millisecond, maxScan)
	}
	res := ToolsScanResult{Hosts: []ToolHost{}}
	if a.d.ScanHosts == nil {
		return res, nil
	}
	sctx, cancel := context.WithTimeout(ctx, toolScanTimeout)
	defer cancel()
	hosts, err := a.d.ScanHosts(sctx, timeout)
	if err != nil && len(hosts) == 0 {
		return nil, err
	}
	added := map[string]string{}
	if ds, err := a.d.Store.ListDevices(ctx); err == nil {
		for _, d := range ds {
			if d.Host != "" && d.Link == model.LinkDirect && d.Remote == nil {
				added[d.Host] = d.ID
			}
		}
	}
	for _, h := range hosts {
		res.Hosts = append(res.Hosts, ToolHost{Host: h, DeviceID: added[h.IP]})
	}
	return res, nil
}

func (a *App) toolsConnect(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p ToolsConnectParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	host := strings.TrimSpace(p.Host)
	if _, ok := devtools.IPv4(host); !ok || p.Port < 0 || p.Port > 65535 || len(p.Username) > 128 || len(p.Password) > 256 {
		return nil, invalid("Invalid parameters")
	}
	// Already in VNVR: configure it as the added device, so the vault and
	// the open streams stay in step with any change.
	if ds, err := a.d.Store.ListDevices(ctx); err == nil {
		for _, d := range ds {
			if d.Host == host && d.Link == model.LinkDirect && d.Remote == nil && (p.Port == 0 || d.Port == 0 || d.Port == p.Port) {
				drv, _ := a.driver(d.Info.Vendor)
				res := ToolsConnectResult{DeviceID: d.ID, Vendor: d.Info.Vendor, Info: d.Info, Host: d.Host, Port: d.Port}
				if drv != nil {
					res.Caps = devtools.CapsOf(drv)
				}
				return res, nil
			}
		}
	}
	var cands []drivers.Driver
	order := []model.Vendor{model.VendorHikvision, model.VendorDahua, model.VendorONVIF}
	if p.Vendor == model.VendorHikvision || p.Vendor == model.VendorDahua {
		order = []model.Vendor{p.Vendor, model.VendorONVIF}
	} else if p.Vendor == model.VendorONVIF {
		order = []model.Vendor{model.VendorONVIF}
	}
	for _, v := range order {
		if drv, err := a.driver(v); err == nil {
			cands = append(cands, drv)
		}
	}
	t := drivers.Target{Host: host, Port: p.Port, Creds: model.Credentials{Username: p.Username, Password: p.Password}}
	drv, info, err := devtools.Detect(ctx, t, cands, a.timing())
	if err != nil {
		return nil, mapErr(err)
	}
	if p.MAC != "" {
		if nc, ok := drv.(drivers.NetworkConfigurer); ok {
			if _, err := devtools.ReadNetwork(ctx, nc, t, p.MAC, a.timing()); errors.Is(err, devtools.ErrOtherDevice) {
				return nil, toolErr(err)
			}
		}
	}
	vendor := drv.Vendor()
	info.Vendor = vendor
	l := &toolLogin{id: toolPrefix + randomID(), vendor: vendor, info: *info, target: t, used: time.Now()}
	a.tools.mu.Lock()
	if a.tools.m == nil {
		a.tools.m = map[string]*toolLogin{}
	}
	for id, o := range a.tools.m {
		if time.Since(o.used) > toolIdle {
			delete(a.tools.m, id)
		}
	}
	a.tools.m[l.id] = l
	a.tools.mu.Unlock()
	return ToolsConnectResult{ID: l.id, Vendor: vendor, Info: *info, Host: host, Port: p.Port, Caps: devtools.CapsOf(drv)}, nil
}

func (a *App) toolsClose(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p struct {
		ID string `json:"id"`
	}
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	a.tools.mu.Lock()
	delete(a.tools.m, p.ID)
	a.tools.mu.Unlock()
	return struct{}{}, nil
}

// ActivateFunc activates a factory-new device (devtools.Activate).
type ActivateFunc func(ctx context.Context, spec devtools.ActivateSpec) error

// ToolsActivateParams names a factory-new device from the scan and its new
// admin password. MAC is required for Dahua (the setup goes by MAC).
type ToolsActivateParams struct {
	Host     string       `json:"host"`
	Port     int          `json:"port,omitempty"`
	Vendor   model.Vendor `json:"vendor"`
	MAC      string       `json:"mac,omitempty"`
	Password string       `json:"password"`
}

// ToolsActivateResult names the account the device now has.
type ToolsActivateResult struct {
	Username string `json:"username"`
}

func (a *App) toolsActivate(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p ToolsActivateParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	host := strings.TrimSpace(p.Host)
	if _, ok := devtools.IPv4(host); !ok || p.Port < 0 || p.Port > 65535 || len(p.Password) > 64 {
		return nil, invalid("Invalid parameters")
	}
	if p.Vendor != model.VendorHikvision && p.Vendor != model.VendorDahua {
		return nil, rpc.NewError(rpc.CodeUnsupported, "Only Hikvision and Dahua devices can be activated here. Use the maker's tool for this one.")
	}
	activate := a.d.Activate
	if activate == nil {
		activate = devtools.Activate
	}
	err := activate(ctx, devtools.ActivateSpec{Vendor: p.Vendor, Host: host, Port: p.Port, MAC: p.MAC, Password: p.Password})
	detail := map[string]any{"host": host, "mac": p.MAC, "vendor": p.Vendor, "ok": err == nil}
	a.audit(ctx, x, "tools.activate", host, detail)
	switch {
	case err == nil:
		return ToolsActivateResult{Username: devtools.ActivateUser}, nil
	case errors.Is(err, devtools.ErrAlreadyActive):
		return nil, invalid("This device is already activated. Log in with its password.")
	case errors.Is(err, devtools.ErrActivateUnsupported):
		return nil, rpc.NewError(rpc.CodeUnsupported, "This device's firmware needs the maker's tool to activate.")
	}
	return nil, toolErr(err)
}

// toolDevice turns a tool login into the device the config methods expect.
// It has no channels: the channel title and encoder tabs stay hidden.
func (a *App) toolDevice(id string) (*model.Device, drivers.Driver, drivers.Target, error) {
	a.tools.mu.Lock()
	l, ok := a.tools.m[id]
	if ok && time.Since(l.used) > toolIdle {
		delete(a.tools.m, id)
		ok = false
	}
	if ok {
		l.used = time.Now()
	}
	a.tools.mu.Unlock()
	if !ok {
		return nil, nil, drivers.Target{}, invalid("The login to this device has expired. Open it again from Tools.")
	}
	drv, err := a.driver(l.vendor)
	if err != nil {
		return nil, nil, drivers.Target{}, err
	}
	t := l.target
	d := &model.Device{ID: id, Name: t.Host, Host: t.Host, Port: t.Port, Link: model.LinkDirect, Info: l.info}
	return d, drv, t, nil
}

// toolUpdate keeps a tool login in step after the device moved or took a
// new password.
func (a *App) toolUpdate(id string, f func(t *drivers.Target)) {
	a.tools.mu.Lock()
	defer a.tools.mu.Unlock()
	if l, ok := a.tools.m[id]; ok {
		f(&l.target)
	}
}

func randomID() string {
	b := make([]byte, 9)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = idAlphabet[int(b[i])%len(idAlphabet)]
	}
	return string(b)
}
