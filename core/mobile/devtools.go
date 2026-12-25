package vnvrmobile

// Installer tools on a device found on the LAN (the app's Tools tab): read
// and change its network settings, name and admin password, set its clock
// to the phone's and restart it. The device need not be added to the app:
// every call carries its address and login. The checks, password change,
// network write and follow-up are the desktop's (core/internal/devtools);
// this file keeps the phone's JSON surface, its clock and its wording.
// Check messages are English keys the app translates, after "Invalid: ".

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/devtools"
	"github.com/vnvr-app/vnvr-desktop/core/internal/discovery"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/field"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Methods of DeviceTool.
const (
	ToolConnect = "device.connect"
	ToolNetwork = "network.set"
	// ToolNetworkCheck checks network values without writing them.
	ToolNetworkCheck = "network.check"
	ToolName         = "name.set"
	ToolTimeSync     = "time.sync"
	ToolPassword     = "password.change"
	ToolReboot       = "reboot"
	// ToolActivate gives a factory-new device its admin password.
	ToolActivate = "activate"
	// ToolViewer adds an account that may only view.
	ToolViewer = "user.add"
)

// Test hooks.
var (
	toolDriver      = drivers.Get
	toolTimeout     = probeTimeout
	toolFollowEvery = 2 * time.Second
	toolFollowLimit = 60 * time.Second
	toolNow         = time.Now
	toolInUse       = devtools.AddressInUse
	toolActivate    = devtools.Activate
	toolLocalNets   = phoneNets
)

// toolLogin is the device a tool call works on.
type toolLogin struct {
	Host string `json:"host"`
	// Port is the HTTP (web/ONVIF) port; 0 means 80.
	Port int `json:"port,omitempty"`
	// Vendor as found by the scan or returned by device.connect; "" tries
	// Hikvision, Dahua then ONVIF.
	Vendor   string `json:"vendor,omitempty"`
	User     string `json:"user"`
	Password string `json:"password"`
}

type toolParams struct {
	toolLogin
	// OffsetSec is the phone's UTC offset in seconds (east positive): the
	// clock is compared with and set to the phone's wall clock.
	OffsetSec int `json:"offsetSec"`
	// MAC, when known from the scan, guards network.set against another
	// device that answers at the same address.
	MAC         string            `json:"mac,omitempty"`
	Network     drivers.NetConfig `json:"network"`
	Name        string            `json:"name"`
	NewPassword string            `json:"newPassword"`
	// Force writes a network change despite warnings the user accepted
	// (network.check lists them).
	Force bool `json:"force,omitempty"`
	// NewUser is the view-only account user.add creates, with NewPassword.
	NewUser string `json:"newUser"`
}

// ToolCaps are the tools a device offers.
type ToolCaps struct {
	Network  bool `json:"network"`
	Name     bool `json:"name"`
	Time     bool `json:"time"`
	Password bool `json:"password"`
	Reboot   bool `json:"reboot"`
	Viewer   bool `json:"viewer"`
}

// ToolClock compares the device clock with the phone's.
type ToolClock struct {
	// Device is the device's wall clock, "2006-01-02T15:04:05" (no zone).
	Device string `json:"device"`
	// DriftSeconds is the device clock minus the phone's.
	DriftSeconds int  `json:"driftSeconds"`
	ZoneDiffers  bool `json:"zoneDiffers"`
}

// ToolDevice is the result of device.connect.
type ToolDevice struct {
	Vendor  model.Vendor       `json:"vendor"`
	Info    model.DeviceInfo   `json:"info"`
	Caps    ToolCaps           `json:"caps"`
	Name    string             `json:"name,omitempty"`
	Network *drivers.NetConfig `json:"network,omitempty"`
	Clock   *ToolClock         `json:"clock,omitempty"`
}

// ToolNetworkResult is the result of network.set. State: "applied" (same
// address or DHCP: nothing to follow), "back" (answers at Host),
// "unchanged" (still at the old address), "lost" (not found at Host yet).
type ToolNetworkResult struct {
	State string `json:"state"`
	Host  string `json:"host"`
}

// ToolPasswordResult is the result of password.change. Verified is false
// when the device took the request but did not log in with the new password
// yet.
type ToolPasswordResult struct {
	Verified bool `json:"verified"`
}

// DeviceTool runs an installer tool on a device reached by address; params
// and result are JSON. Methods: device.connect (login check, identity,
// capabilities and current values), network.check (the desktop's errors
// and warnings for new values, devtools.Check), network.set, name.set,
// time.sync, password.change, reboot, user.add (a view-only account, where
// caps.viewer), activate (a factory-new device: host, port, vendor, mac,
// newPassword). Every other call carries host, port, vendor, user and
// password; pass the vendor device.connect returned.
func DeviceTool(method, paramsJSON string) (string, error) {
	var p toolParams
	if err := json.Unmarshal([]byte(paramsJSON), &p); err != nil {
		return "", invalidf("parameters")
	}
	res, err := deviceTool(method, &p)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(res)
	return string(b), err
}

func deviceTool(method string, p *toolParams) (any, error) {
	t, err := toolTarget(&p.toolLogin)
	if err != nil {
		return nil, err
	}
	switch method {
	case ToolConnect:
		return toolConnect(t, p)
	case ToolActivate:
		return toolActivateDevice(t, p)
	}
	drv, err := toolResolve(t, p.Vendor, false)
	if err != nil {
		return nil, err
	}
	switch method {
	case ToolNetworkCheck:
		_, c, err := toolCheckNetwork(drv, t, p)
		return c, err
	case ToolNetwork:
		return toolSetNetwork(drv, t, p)
	case ToolName:
		return toolSetName(drv, t, p.Name)
	case ToolTimeSync:
		return toolTimeSync(drv, t, p.OffsetSec)
	case ToolPassword:
		return toolPassword(drv, t, p.NewPassword)
	case ToolViewer:
		return toolAddViewer(drv, t, p.NewUser, p.NewPassword)
	case ToolReboot:
		rb, ok := drv.(drivers.Rebooter)
		if !ok {
			return nil, ErrUnsupported
		}
		ctx, cancel := context.WithTimeout(context.Background(), toolTimeout)
		defer cancel()
		// A device that restarts before answering has done it.
		if err := rb.Reboot(ctx, t); err != nil && !devtools.Gone(err) {
			return nil, directErr(err)
		}
		return struct{}{}, nil
	}
	return nil, fmt.Errorf("%w method: %s", ErrInvalid, method)
}

func toolTarget(l *toolLogin) (drivers.Target, error) {
	host := strings.TrimSpace(l.Host)
	if _, err := netip.ParseAddr(host); err != nil || l.Port < 0 || l.Port > 65535 {
		return drivers.Target{}, invalidf("parameters")
	}
	if len(l.User) > 128 || len(l.Password) > 256 {
		return drivers.Target{}, invalidf("parameters")
	}
	port := l.Port
	if port == 0 {
		port = 80
	}
	return drivers.Target{Host: host, Port: port, Creds: model.Credentials{Username: l.User, Password: l.Password}}, nil
}

func toolTiming() devtools.Timing {
	return devtools.Timing{Probe: toolTimeout, Every: toolFollowEvery}
}

// toolErr maps a devtools error: a check message as "Invalid: <key>", the
// rest as Direct's errors.
func toolErr(err error) error {
	var inv *devtools.Invalid
	if errors.As(err, &inv) {
		return toolInvalid(inv.Message)
	}
	return directErr(err)
}

// toolResolve returns the driver for vendor; with probe (or no vendor) it
// logs in with each candidate as Direct.Add does and keeps the first that
// answers.
func toolResolve(t drivers.Target, vendor string, probe bool) (drivers.Driver, error) {
	v, err := vendorOf(vendor)
	if err != nil {
		return nil, err
	}
	if v != "" && !probe {
		drv, ok := toolDriver(v)
		if !ok {
			return nil, ErrUnsupported
		}
		return drv, nil
	}
	drv, _, err := toolProbe(t, v)
	return drv, err
}

// toolProbe finds the driver that logs in: the vendor's then ONVIF, or
// Hikvision, Dahua then ONVIF; a wrong password stops the search.
func toolProbe(t drivers.Target, v model.Vendor) (drivers.Driver, *model.DeviceInfo, error) {
	order := autoOrder
	if v != "" {
		order = []model.Vendor{v}
		if v == model.VendorHikvision || v == model.VendorDahua {
			order = append(order, model.VendorONVIF)
		}
	}
	var candidates []drivers.Driver
	for _, c := range order {
		if dr, ok := toolDriver(c); ok {
			candidates = append(candidates, dr)
		}
	}
	drv, info, err := devtools.Detect(context.Background(), t, candidates, toolTiming())
	if err != nil {
		return nil, nil, directErr(err)
	}
	return drv, info, nil
}

// toolCaps are the desktop's capabilities, with Time meaning the phone can
// read and set the clock (drivers.Clock, not the desktop's time settings).
func toolCaps(drv drivers.Driver) ToolCaps {
	c := devtools.CapsOf(drv)
	_, clock := drv.(drivers.Clock)
	_, viewer := drv.(drivers.ViewerCreator)
	return ToolCaps{Network: c.Network, Name: c.Name, Time: clock, Password: c.Password, Reboot: c.Reboot, Viewer: viewer}
}

func toolConnect(t drivers.Target, p *toolParams) (*ToolDevice, error) {
	v, err := vendorOf(p.Vendor)
	if err != nil {
		return nil, err
	}
	drv, info, err := toolProbe(t, v)
	if err != nil {
		return nil, err
	}
	out := &ToolDevice{Vendor: drv.Vendor(), Info: *info, Caps: toolCaps(drv)}
	out.Info.Vendor = drv.Vendor()
	// Current values, each best effort: a model without one hides that tool.
	ctx, cancel := context.WithTimeout(context.Background(), toolTimeout)
	defer cancel()
	if nc, ok := drv.(drivers.NetworkConfigurer); ok {
		if n, err := nc.Network(ctx, t); err == nil {
			out.Network = &n
		} else if errors.Is(err, drivers.ErrUnsupported) {
			out.Caps.Network = false
		}
	}
	if nc, ok := drv.(drivers.NameConfigurer); ok {
		if s, err := nc.DeviceName(ctx, t); err == nil {
			out.Name = s
		} else if errors.Is(err, drivers.ErrUnsupported) {
			out.Caps.Name = false
		}
	}
	if clk, ok := drv.(drivers.Clock); ok {
		if c, err := toolClock(ctx, clk, t, p.OffsetSec); err == nil {
			out.Clock = c
		} else if errors.Is(err, drivers.ErrUnsupported) {
			out.Caps.Time = false
		}
	}
	return out, nil
}

// phoneNow is the phone's time in its own zone.
func phoneNow(offsetSec int) time.Time {
	return toolNow().In(time.FixedZone("", offsetSec))
}

func toolClock(ctx context.Context, clk drivers.Clock, t drivers.Target, offsetSec int) (*ToolClock, error) {
	c, err := field.ReadClock(ctx, clk, t, phoneNow(offsetSec))
	if err != nil {
		return nil, err
	}
	return (*ToolClock)(c), nil
}

func toolTimeSync(drv drivers.Driver, t drivers.Target, offsetSec int) (*ToolClock, error) {
	clk, ok := drv.(drivers.Clock)
	if !ok {
		return nil, ErrUnsupported
	}
	if offsetSec < -12*3600 || offsetSec > 14*3600 {
		return nil, invalidf("parameters")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*toolTimeout)
	defer cancel()
	if err := clk.SetDeviceTime(ctx, t, phoneNow(offsetSec)); err != nil {
		return nil, directErr(err)
	}
	c, err := toolClock(ctx, clk, t, offsetSec)
	if err != nil {
		// Set but not read back: report it as in step.
		return &ToolClock{Device: drivers.Wall(phoneNow(offsetSec)).Format("2006-01-02T15:04:05")}, nil
	}
	return c, nil
}

// toolInvalid is a check message for the UI: "Invalid: <English key>".
func toolInvalid(msg string) error { return fmt.Errorf("%w: %s", ErrInvalid, msg) }

func toolSetName(drv drivers.Driver, t drivers.Target, name string) (any, error) {
	nc, ok := drv.(drivers.NameConfigurer)
	if !ok {
		return nil, ErrUnsupported
	}
	name = strings.TrimSpace(name)
	if c := devtools.CheckName(name); !c.OK {
		return nil, toolInvalid(c.Errors[0].Message)
	}
	ctx, cancel := context.WithTimeout(context.Background(), toolTimeout)
	defer cancel()
	if err := nc.SetDeviceName(ctx, t, name); err != nil {
		return nil, directErr(err)
	}
	return struct {
		Name string `json:"name"`
	}{name}, nil
}

func toolPassword(drv drivers.Driver, t drivers.Target, pw string) (*ToolPasswordResult, error) {
	err := devtools.ChangePassword(context.Background(), drv, t, pw, toolTiming())
	switch {
	case err == nil:
		return &ToolPasswordResult{Verified: true}, nil
	case errors.Is(err, devtools.ErrNotAccepted):
		return &ToolPasswordResult{Verified: false}, nil
	}
	return nil, toolErr(err)
}

func toolActivateDevice(t drivers.Target, p *toolParams) (any, error) {
	v, err := vendorOf(p.Vendor)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*toolTimeout)
	defer cancel()
	err = toolActivate(ctx, devtools.ActivateSpec{Vendor: v, Host: t.Host, Port: t.Port, MAC: p.MAC, Password: p.NewPassword})
	switch {
	case errors.Is(err, devtools.ErrActivateUnsupported):
		return nil, ErrUnsupported
	case errors.Is(err, devtools.ErrAlreadyActive):
		return nil, toolInvalid("This device already has a password.")
	case err != nil:
		return nil, toolErr(err)
	}
	return struct {
		User string `json:"user"`
	}{devtools.ActivateUser}, nil
}

var viewerName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)

func toolAddViewer(drv drivers.Driver, t drivers.Target, user, pw string) (any, error) {
	vc, ok := drv.(drivers.ViewerCreator)
	if !ok {
		return nil, ErrUnsupported
	}
	user = strings.TrimSpace(user)
	if !viewerName.MatchString(user) {
		return nil, toolInvalid("Use 1 to 32 letters, digits, dots, dashes or underscores for the user name.")
	}
	if m := devtools.PasswordProblem(pw, user); m != "" {
		return nil, toolInvalid(m)
	}
	ctx, cancel := context.WithTimeout(context.Background(), toolTimeout)
	defer cancel()
	err := vc.AddViewer(ctx, t, user, pw)
	if errors.Is(err, drivers.ErrUserExists) {
		return nil, toolInvalid("The device already has a user with this name.")
	}
	if err != nil {
		return nil, directErr(err)
	}
	return struct{}{}, nil
}

// phoneNets are the phone's IPv4 networks, listed as the scan lists them
// (devtools.LocalNets uses the net package, which fails on Android 11+).
func phoneNets() []netip.Prefix {
	nets, _ := discovery.Networks()
	var out []netip.Prefix
	for _, n := range nets {
		if p, err := netip.ParsePrefix(n.Prefix); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// phoneWording rewords the desktop's warnings that speak of "this computer"
// and VNVR finding the device again.
var phoneWording = map[string]string{
	"This computer is not on the {subnet} network, so VNVR will not reach the device at its new address.":                                                  "This phone is not on the {subnet} network, so the app will not reach the device at its new address.",
	"With DHCP the router chooses the address and may change it. VNVR finds the device again by a LAN scan, which needs the computer on the same network.": "With DHCP the router chooses the address and may change it. Find the device again with a scan from a phone on the same network.",
}

func phoneIssues(l []devtools.Issue) []devtools.Issue {
	for i := range l {
		if m, ok := phoneWording[l[i].Message]; ok {
			l[i].Message = m
		}
	}
	return l
}

// toolCheckNetwork reads the device's network (refusing another device's
// MAC) and checks the new values as the desktop does. It returns the old
// configuration and the check.
func toolCheckNetwork(drv drivers.Driver, t drivers.Target, p *toolParams) (drivers.NetConfig, devtools.Check, error) {
	nc, ok := drv.(drivers.NetworkConfigurer)
	if !ok {
		return drivers.NetConfig{}, devtools.Check{}, ErrUnsupported
	}
	old, err := devtools.ReadNetwork(context.Background(), nc, t, p.MAC, toolTiming())
	if err != nil {
		return old, devtools.Check{}, toolErr(err)
	}
	c := devtools.CheckNetwork(old, devtools.NormalizeNet(p.Network), devtools.NetEnv{LocalNets: toolLocalNets(), InUse: toolInUse})
	c.Errors, c.Warnings = phoneIssues(c.Errors), phoneIssues(c.Warnings)
	return old, c, nil
}

func toolSetNetwork(drv drivers.Driver, t drivers.Target, p *toolParams) (*ToolNetworkResult, error) {
	old, c, err := toolCheckNetwork(drv, t, p)
	if err != nil {
		return nil, err
	}
	if c.Blocked(p.Force) {
		// The app shows network.check first; this is the last guard.
		if len(c.Errors) > 0 {
			return nil, toolInvalid(c.Errors[0].Message)
		}
		return nil, toolInvalid(c.Warnings[0].Message)
	}
	n := devtools.NormalizeNet(p.Network)
	n.MAC = old.MAC
	nc := drv.(drivers.NetworkConfigurer)
	if err := devtools.ApplyNetwork(context.Background(), nc, t, n, toolTiming()); err != nil {
		return nil, toolErr(err)
	}
	if n.DHCP || n.Address == old.Address {
		return &ToolNetworkResult{State: "applied", Host: old.Address}, nil
	}
	r, err := devtools.Follow(context.Background(), devtools.FollowSpec{
		FromHost: old.Address, FromPort: t.Port, Host: n.Address, Port: t.Port,
		Answers: devtools.Answers(drv, t, min(toolTimeout, 5*time.Second)),
		Every:   toolFollowEvery, Timeout: toolFollowLimit,
	})
	if err != nil {
		return nil, directErr(err)
	}
	return &ToolNetworkResult{State: r.State, Host: r.Host}, nil
}
