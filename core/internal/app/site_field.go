package app

// The installer's checks and on-site changes (site.field.*, docs/reference/local-rpc.md).
// A call names a device of the site book; the core reads its login there, so a
// password never goes to the UI or into a log. The checks are internal/field,
// shared with the phone; the changes are the Tools page's (internal/devtools).

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/devtools"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/field"
	"github.com/vnvr-app/vnvr-desktop/core/internal/installer"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

const (
	MethodSiteCheck     = "site.field.check"
	MethodSiteDiagnose  = "site.field.diagnose"
	MethodSiteAudit     = "site.field.audit"
	MethodSitePing      = "site.field.ping"
	MethodSitePorts     = "site.field.ports"
	MethodSiteTrace     = "site.field.trace"
	MethodSiteWan       = "site.field.wan"
	MethodSiteConnect   = "site.field.connect"
	MethodSiteClockSync = "site.field.clockSync"
	MethodSitePassword  = "site.field.password"
	MethodSiteNetwork   = "site.field.network"
	MethodSiteViewer    = "site.field.viewer"
)

// siteTraceURL answers with the address a request comes from; it is the
// server the speed test already uses.
var siteTraceURL = "https://speed.cloudflare.com/cdn-cgi/trace"

// siteFollowLimit keeps an address change within the shell's device timeout.
const siteFollowLimit = 60 * time.Second

var (
	errSiteNoDevice   = rpc.NewError(rpc.CodeNotFound, "This device is not in the site book")
	errSiteNoPassword = rpc.NewError(rpc.CodeInvalid, "Enter the password of this device first (Edit device)")
	errSiteByAddress  = rpc.NewError(rpc.CodeUnsupported, "Only a device added by address can be changed")
	errSiteWan        = rpc.NewError(rpc.CodeUnreachable, "The address could not be read. Check the internet connection.")
)

// registerSiteField adds the site.* methods of this area.
func (a *App) registerSiteField(s *rpc.Server) {
	for m, h := range map[string]rpc.Handler{
		MethodSiteCheck:     a.siteCheck,
		MethodSiteDiagnose:  a.siteDiagnose,
		MethodSiteAudit:     a.siteAudit,
		MethodSitePing:      a.sitePing,
		MethodSitePorts:     a.sitePorts,
		MethodSiteTrace:     a.siteTrace,
		MethodSiteWan:       a.siteWan,
		MethodSiteConnect:   a.siteConnect,
		MethodSiteClockSync: a.siteClockSync,
		MethodSitePassword:  a.sitePassword,
		MethodSiteNetwork:   a.siteNetwork,
		MethodSiteViewer:    a.siteViewer,
	} {
		s.Handle(m, a.local(h))
	}
}

type siteDeviceParams struct {
	DeviceID string `json:"deviceId"`
}

// siteSnapshot reads the site book, passwords included. It stays in the core.
func (a *App) siteSnapshot() ([]installer.Device, error) {
	if err := a.openSite(); err != nil {
		return nil, siteError(err)
	}
	out, err := a.site.svc.Call(installer.MethodSnapshot, "")
	if err != nil {
		return nil, siteError(err)
	}
	var snap struct {
		Devices []installer.Device `json:"devices"`
	}
	if err := json.Unmarshal([]byte(out), &snap); err != nil {
		return nil, siteError(err)
	}
	return snap.Devices, nil
}

func (a *App) siteDevice(id string) (installer.Device, error) {
	list, err := a.siteSnapshot()
	if err != nil {
		return installer.Device{}, err
	}
	for _, d := range list {
		if d.ID == id && d.RemovedAt == 0 {
			return d, nil
		}
	}
	return installer.Device{}, errSiteNoDevice
}

// siteSave writes a changed device back to the site book.
func (a *App) siteSave(d installer.Device) error {
	p, err := json.Marshal(struct {
		installer.Device
		Force bool `json:"force"`
	}{d, true})
	if err != nil {
		return err
	}
	if _, err := a.site.svc.Call(installer.MethodDeviceSave, string(p)); err != nil {
		return siteError(err)
	}
	return nil
}

func siteVendor(s string) model.Vendor {
	switch strings.ToLower(s) {
	case "hikvision", "hilook":
		return model.VendorHikvision
	case "dahua", "kbvision", "imou":
		return model.VendorDahua
	case "onvif", "xmeye":
		return model.VendorONVIF
	}
	return ""
}

func siteByAddress(d installer.Device) bool { return d.Link != "p2p" }

// siteHTTPPort is the device's web port; 0 in the book means 80.
func siteHTTPPort(d installer.Device) int {
	if d.Port == 0 {
		return 80
	}
	return d.Port
}

// siteTarget is how a driver reaches a device of the book now.
func (a *App) siteTarget(d installer.Device) (drivers.Target, error) {
	creds := model.Credentials{Username: d.User, Password: d.Password}
	if siteByAddress(d) {
		return drivers.Target{Host: d.Host, Port: siteHTTPPort(d), RTSPPort: d.RTSPPort, Creds: creds}, nil
	}
	p, ok := a.d.Links.Get(model.LinkDahuaP2P)
	if !ok {
		return drivers.Target{}, errUnsupported
	}
	t, err := p.Target(d.Serial, creds)
	if err != nil {
		return t, errCloudNoPath
	}
	return t, nil
}

// siteSignIn finds the driver that signs in: the vendor's then ONVIF, or
// Hikvision, Dahua then ONVIF. A wrong password stops the search.
func (a *App) siteSignIn(ctx context.Context, d installer.Device) (drivers.Driver, *model.DeviceInfo, drivers.Target, error) {
	// An empty password is not tried: a refused sign-in can lock the account.
	if d.Password == "" {
		return nil, nil, drivers.Target{}, errSiteNoPassword
	}
	t, err := a.siteTarget(d)
	if err != nil {
		return nil, nil, t, err
	}
	order := []model.Vendor{model.VendorHikvision, model.VendorDahua, model.VendorONVIF}
	switch v := siteVendor(d.Vendor); {
	case !siteByAddress(d):
		order = []model.Vendor{model.VendorDahua}
	case v == model.VendorONVIF:
		order = []model.Vendor{v}
	case v != "":
		order = []model.Vendor{v, model.VendorONVIF}
	}
	var cands []drivers.Driver
	for _, v := range order {
		if drv, err := a.driver(v); err == nil {
			cands = append(cands, drv)
		}
	}
	timing := a.timing()
	if !siteByAddress(d) {
		timing.Probe = max(timing.Probe, cloudProbeTimeout)
	}
	drv, info, err := devtools.Detect(ctx, t, cands, timing)
	if err != nil {
		return nil, nil, t, mapErr(err)
	}
	info.Vendor = drv.Vendor()
	return drv, info, t, nil
}

// siteCode is the short word internal/field and the UI use for an error.
func siteCode(err error) string {
	if errors.Is(err, errSiteNoPassword) {
		return "no_password"
	}
	var re *rpc.Error
	if errors.As(mapErr(err), &re) {
		switch re.Code {
		case rpc.CodeDeviceAuth:
			return "device_auth"
		case rpc.CodeDeviceLocked:
			return "device_locked"
		case rpc.CodeUnreachable:
			return "unreachable"
		case rpc.CodeUnsupported:
			return "unsupported"
		}
	}
	return "failed"
}

// siteSubject hands a device of the book to the shared checks.
func (a *App) siteSubject(ctx context.Context, d installer.Device) field.Subject {
	return field.Subject{
		ByAddress: siteByAddress(d),
		Host:      d.Host, Port: siteHTTPPort(d), RTSPPort: d.RTSPPort,
		Creds: model.Credentials{Username: d.User, Password: d.Password},
		Login: func() (*field.Session, string) {
			drv, info, t, err := a.siteSignIn(ctx, d)
			if err != nil {
				return nil, siteCode(err)
			}
			cctx, cancel := context.WithTimeout(ctx, a.d.ProbeTimeout)
			defer cancel()
			channels, err := drv.Channels(cctx, t)
			if errors.Is(err, drivers.ErrUnsupported) {
				channels, err = defaultChannels(info.ChannelCount), nil
			}
			if err != nil {
				return nil, siteCode(err)
			}
			return &field.Session{
				Info: *info, Channels: channels, Driver: drv,
				Target: func() (drivers.Target, string) { return t, "" },
			}, ""
		},
	}
}

func (a *App) siteParamsDevice(raw json.RawMessage) (installer.Device, error) {
	var p siteDeviceParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return installer.Device{}, err
	}
	return a.siteDevice(p.DeviceID)
}

func (a *App) siteCheck(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	d, err := a.siteParamsDevice(raw)
	if err != nil {
		return nil, err
	}
	return field.Check(ctx, a.siteSubject(ctx, d), time.Now), nil
}

func (a *App) siteDiagnose(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	d, err := a.siteParamsDevice(raw)
	if err != nil {
		return nil, err
	}
	nets := a.d.LocalNets
	if nets == nil {
		nets = devtools.LocalNets
	}
	return field.Diagnose(ctx, a.siteSubject(ctx, d), time.Now, nets()), nil
}

func (a *App) siteAudit(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	d, err := a.siteParamsDevice(raw)
	if err != nil {
		return nil, err
	}
	return field.Audit(ctx, a.siteSubject(ctx, d)), nil
}

// ---- address tests ----

type siteHostParams struct {
	Host  string `json:"host"`
	Ports []int  `json:"ports,omitempty"`
}

func siteNetErr(err error) error {
	if errors.Is(err, field.ErrBadHost) {
		return invalid("Invalid parameters")
	}
	return errUnreachable
}

func (a *App) sitePing(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p siteHostParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	res, err := field.PingHost(ctx, p.Host, p.Ports)
	if err != nil {
		return nil, siteNetErr(err)
	}
	return res, nil
}

func (a *App) sitePorts(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p siteHostParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	res, err := field.ScanHost(ctx, p.Host, p.Ports)
	if err != nil {
		return nil, siteNetErr(err)
	}
	return map[string]any{"ports": res}, nil
}

func (a *App) siteTrace(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p siteHostParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	res, err := field.TraceHost(ctx, p.Host)
	if err != nil {
		return nil, siteNetErr(err)
	}
	return res, nil
}

var siteIPLine = regexp.MustCompile(`(?m)^ip=([0-9a-fA-F.:]+)$`)

// siteWan asks the internet which address this network is seen from.
func (a *App) siteWan(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, siteTraceURL, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, errSiteWan
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 4<<10))
	m := siteIPLine.FindSubmatch(body)
	if err != nil || res.StatusCode != http.StatusOK || m == nil {
		return nil, errSiteWan
	}
	return map[string]string{"publicIp": string(m[1])}, nil
}

// ---- changes ----

type siteCaps struct {
	Password bool `json:"password"`
	Network  bool `json:"network"`
	Viewer   bool `json:"viewer"`
}

type siteConnection struct {
	Vendor  model.Vendor       `json:"vendor"`
	Info    model.DeviceInfo   `json:"info"`
	Caps    siteCaps           `json:"caps"`
	Network *drivers.NetConfig `json:"network,omitempty"`
}

// siteChangeable signs in to a device that may be changed: one reached by address.
func (a *App) siteChangeable(ctx context.Context, id string) (installer.Device, drivers.Driver, *model.DeviceInfo, drivers.Target, error) {
	d, err := a.siteDevice(id)
	if err != nil {
		return d, nil, nil, drivers.Target{}, err
	}
	if !siteByAddress(d) {
		return d, nil, nil, drivers.Target{}, errSiteByAddress
	}
	drv, info, t, err := a.siteSignIn(ctx, d)
	return d, drv, info, t, err
}

func (a *App) siteConnect(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p siteDeviceParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	_, drv, info, t, err := a.siteChangeable(ctx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	c := devtools.CapsOf(drv)
	_, viewer := drv.(drivers.ViewerCreator)
	out := siteConnection{Vendor: drv.Vendor(), Info: *info, Caps: siteCaps{Password: c.Password, Network: c.Network, Viewer: viewer}}
	if nc, ok := drv.(drivers.NetworkConfigurer); ok {
		cctx, cancel := context.WithTimeout(ctx, a.d.ProbeTimeout)
		defer cancel()
		if n, err := nc.Network(cctx, t); err == nil {
			out.Network = &n
		} else if errors.Is(err, drivers.ErrUnsupported) {
			out.Caps.Network = false
		}
	}
	return out, nil
}

// siteAdded is the camera of this computer at the same address with the same
// user, if any: a change must reach its saved login and address too, or the
// app would keep trying the old ones.
func (a *App) siteAdded(ctx context.Context, d installer.Device) *model.Device {
	list, err := a.d.Store.ListDevices(ctx)
	if err != nil {
		return nil
	}
	for _, x := range list {
		port := x.Port
		if port == 0 {
			port = 80
		}
		if x.Link != model.LinkDirect || x.Remote != nil || x.Host != d.Host || port != siteHTTPPort(d) {
			continue
		}
		if c, err := a.creds(x.ID); err == nil && c.Username == d.User {
			return &x
		}
	}
	return nil
}

func (a *App) restartAdded(d *model.Device, why string) {
	a.closeDeviceStreams(d.ID, why)
	a.stopEvents(d.ID)
	a.startEvents(d)
	a.notify(rpc.NotifyDevicesChanged, nil)
}

func (a *App) siteClockSync(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	d, err := a.siteParamsDevice(raw)
	if err != nil {
		return nil, err
	}
	if !siteByAddress(d) {
		return nil, errSiteByAddress
	}
	drv, _, t, err := a.siteSignIn(ctx, d)
	if err != nil {
		return nil, err
	}
	clk, ok := drv.(drivers.Clock)
	if !ok {
		return nil, errUnsupported
	}
	cctx, cancel := context.WithTimeout(ctx, 2*a.d.ProbeTimeout)
	defer cancel()
	if err := clk.SetDeviceTime(cctx, t, time.Now()); err != nil {
		return nil, mapErr(err)
	}
	a.audit(ctx, x, "device.timeSync", d.Name, map[string]any{"host": d.Host})
	return struct{}{}, nil
}

func (a *App) sitePassword(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p struct {
		DeviceID    string `json:"deviceId"`
		NewPassword string `json:"newPassword"`
	}
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	d, drv, _, t, err := a.siteChangeable(ctx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	added := a.siteAdded(ctx, d)
	err = devtools.ChangePassword(ctx, drv, t, p.NewPassword, a.timing())
	if errors.Is(err, devtools.ErrNotAccepted) {
		a.audit(ctx, x, "device.credentials", d.Name, map[string]any{"host": d.Host, "stored": false})
		return map[string]bool{"verified": false}, nil
	}
	if err != nil {
		return nil, toolErr(err)
	}
	// Stored only now that the device signs in with it.
	d.Password = p.NewPassword
	if err := a.siteSave(d); err != nil {
		return nil, err
	}
	if added != nil {
		if err := a.putCreds(added.ID, model.Credentials{Username: d.User, Password: p.NewPassword}); err != nil {
			return nil, err
		}
		a.restartAdded(added, "Login changed")
	}
	a.audit(ctx, x, "device.credentials", d.Name, map[string]any{"host": d.Host, "stored": true})
	return map[string]bool{"verified": true}, nil
}

// siteNetwork gives a device a new fixed address. State: "applied" (same
// address), "back" (answers at Host), "unchanged" or "lost" (the old address
// stays in the book).
func (a *App) siteNetwork(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p struct {
		DeviceID string            `json:"deviceId"`
		Network  drivers.NetConfig `json:"network"`
	}
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.Network.DHCP {
		return nil, invalid("Invalid parameters")
	}
	d, drv, _, t, err := a.siteChangeable(ctx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	nc, ok := drv.(drivers.NetworkConfigurer)
	if !ok {
		return nil, errUnsupported
	}
	// Refuse a device that is not the one the book recorded.
	old, err := devtools.ReadNetwork(ctx, nc, t, d.MAC, a.timing())
	if err != nil {
		return nil, toolErr(err)
	}
	added := a.siteAdded(ctx, d)
	skip := ""
	if added != nil {
		skip = added.ID
	}
	env := a.netEnv(ctx, skip)
	book, err := a.siteSnapshot()
	if err != nil {
		return nil, err
	}
	for _, o := range book {
		if o.ID != d.ID && o.ProjectID == d.ProjectID && o.RemovedAt == 0 && o.Host != "" && o.Host != d.Host {
			env.OtherHosts = append(env.OtherHosts, o.Host)
		}
	}
	n := devtools.NormalizeNet(p.Network)
	n.MAC = old.MAC
	if chk := CheckNetwork(old, n, env); chk.Blocked(false) {
		issues := append(chk.Errors, chk.Warnings...)
		return nil, &rpc.Error{Code: rpc.CodeInvalid, Message: issues[0].Message, Data: issues[0].Params}
	}
	if err := devtools.ApplyNetwork(ctx, nc, t, n, a.timing()); err != nil {
		return nil, toolErr(err)
	}
	a.audit(ctx, x, "device.edit", d.Name, map[string]any{"from": netSummary(old), "to": netSummary(n)})
	state, host := "applied", old.Address
	if n.Address != old.Address {
		r, err := devtools.Follow(ctx, devtools.FollowSpec{
			FromHost: old.Address, FromPort: t.Port, Host: n.Address, Port: t.Port,
			Answers: devtools.Answers(drv, t, min(a.d.ProbeTimeout, 5*time.Second)),
			Every:   a.followEvery(), Timeout: min(a.followTimeout(), siteFollowLimit),
		})
		if err != nil {
			return nil, mapErr(err)
		}
		state, host = r.State, r.Host
	}
	if state == devtools.StateBack {
		d.Host = n.Address
		if err := a.siteSave(d); err != nil {
			return nil, err
		}
		if added != nil {
			added.Host = n.Address
			if err := a.d.Store.PutDevice(ctx, *added); err != nil {
				return nil, err
			}
			a.restartAdded(added, "Address changed")
		}
	}
	return map[string]string{"state": state, "host": host}, nil
}

var siteViewerName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)

// siteViewer adds an account that may only view, where the driver can.
func (a *App) siteViewer(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p struct {
		DeviceID    string `json:"deviceId"`
		NewUser     string `json:"newUser"`
		NewPassword string `json:"newPassword"`
	}
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	user := strings.TrimSpace(p.NewUser)
	if !siteViewerName.MatchString(user) {
		return nil, invalid("Use 1 to 32 letters, digits, dots, dashes or underscores for the user name.")
	}
	if m := devtools.PasswordProblem(p.NewPassword, user); m != "" {
		return nil, invalid(m)
	}
	d, drv, _, t, err := a.siteChangeable(ctx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	vc, ok := drv.(drivers.ViewerCreator)
	if !ok {
		return nil, errUnsupported
	}
	cctx, cancel := context.WithTimeout(ctx, a.d.ProbeTimeout)
	defer cancel()
	err = vc.AddViewer(cctx, t, user, p.NewPassword)
	if errors.Is(err, drivers.ErrUserExists) {
		return nil, invalid("The device already has a user with this name.")
	}
	if err != nil {
		return nil, mapErr(err)
	}
	a.audit(ctx, x, "device.credentials", d.Name, map[string]any{"host": d.Host, "viewer": user})
	return struct{}{}, nil
}
