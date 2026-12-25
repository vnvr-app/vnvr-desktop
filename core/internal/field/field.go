// Package field is the installer's checks on site: "check before leaving",
// the step-by-step camera diagnostics, the security check of one device, and
// ping, port and route tests. The phone (core/mobile) and the desktop
// (internal/app, site.field.*) both call it. Nothing here changes a device,
// and no result carries a password, a user name, a serial number or a raw
// error text: the app may copy a diagnostics report to anyone.
package field

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/rtsp"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/security"
)

const (
	// Limit bounds one check, diagnosis or security check.
	Limit         = 90 * time.Second
	checkChannels = 32 // recorder channels searched for footage
	probeTimeout  = 8 * time.Second
	// clockTolerance is how far a device clock may be off before it is flagged.
	clockTolerance = 60
)

// Statuses of a diagnostics step.
const (
	StepOK   = "ok"
	StepWarn = "warn"
	StepFail = "fail"
	StepSkip = "skip"
)

// Subject is the device to look at.
type Subject struct {
	// ByAddress is false for a device reached through a vendor cloud: it has
	// no address of its own to test.
	ByAddress bool
	Host      string
	Port      int
	// RTSPPort is 0 for 554.
	RTSPPort int
	Creds    model.Credentials
	// Login signs in and reads what the device is. code is a core error code
	// ("device_auth", "unreachable", ...) when it did not; session is nil then.
	Login func() (session *Session, code string)
}

// Session is a signed-in device.
type Session struct {
	Info     model.DeviceInfo
	Channels []model.Channel
	Driver   drivers.Driver
	// Target is how the driver reaches the device now, or a core error code.
	Target func() (drivers.Target, string)
}

// Clock compares a device's clock with the installer's.
type Clock struct {
	DriftSeconds int  `json:"driftSeconds"`
	ZoneDiffers  bool `json:"zoneDiffers"`
}

// ClockReading is Clock with the device's wall clock.
type ClockReading struct {
	// Device is "2006-01-02T15:04:05" (no zone).
	Device string
	// DriftSeconds is the device clock minus now.
	DriftSeconds int
	ZoneDiffers  bool
}

// ReadClock compares the device clock with now, in now's zone.
func ReadClock(ctx context.Context, clk drivers.Clock, t drivers.Target, now time.Time) (*ClockReading, error) {
	dt, err := clk.DeviceTime(ctx, t)
	if err != nil {
		return nil, err
	}
	_, offset := now.Zone()
	drift := dt.Wall.Sub(drivers.Wall(now)).Round(time.Second)
	return &ClockReading{
		Device:       dt.Wall.Format("2006-01-02T15:04:05"),
		DriftSeconds: int(drift / time.Second),
		ZoneDiffers:  dt.HasOffset && dt.Offset != offset,
	}, nil
}

// CheckResult is one device of "check before leaving".
type CheckResult struct {
	Reachable bool `json:"reachable"`
	// Code says why not: a core error code.
	Code     string `json:"code,omitempty"`
	Channels int    `json:"channels"`
	Online   int    `json:"online"`
	// Offline names the channels without video.
	Offline []string `json:"offline"`
	// Footage counts channels with a recording in the last hour, of Searched
	// (0 when the device cannot be searched).
	Footage  int    `json:"footage"`
	Searched int    `json:"searched"`
	Clock    *Clock `json:"clock,omitempty"`
	// Password is "default", "weak" or "" for the one that logged in.
	Password string `json:"password"`
}

// Check looks at one device before leaving. now is the installer's time.
func Check(ctx context.Context, s Subject, now func() time.Time) CheckResult {
	out := CheckResult{Offline: []string{}}
	ses, code := s.Login()
	if code != "" {
		out.Code = code
		return out
	}
	t, code := ses.Target()
	if code != "" {
		out.Code = code
		return out
	}
	out.Reachable = true
	ctx, cancel := context.WithTimeout(ctx, Limit)
	defer cancel()
	out.Channels = len(ses.Channels)
	for _, c := range ses.Channels {
		if c.Online {
			out.Online++
			continue
		}
		name := c.Name
		if name == "" {
			name = "#" + strconv.Itoa(c.Index)
		}
		out.Offline = append(out.Offline, name)
	}
	out.Footage, out.Searched = footage(ctx, ses, t)
	out.Clock, _ = deviceClock(ctx, ses, t, now)
	out.Password = security.PasswordStrength(ses.Info.Vendor, s.Creds)
	return out
}

// footage searches each online channel for a recording in the last hour.
func footage(ctx context.Context, ses *Session, t drivers.Target) (with, searched int) {
	pb, ok := ses.Driver.(drivers.Playback)
	if !ok {
		return 0, 0
	}
	now := time.Now()
	for _, c := range ses.Channels {
		if !c.Online || searched >= checkChannels || ctx.Err() != nil {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, probeTimeout)
		recs, err := pb.Recordings(cctx, t, c.Index, now.Add(-time.Hour), now)
		cancel()
		if err != nil {
			continue
		}
		searched++
		if len(recs) > 0 {
			with++
		}
	}
	return with, searched
}

var errNoClock = errors.New("field: the device does not tell its time")

func deviceClock(ctx context.Context, ses *Session, t drivers.Target, now func() time.Time) (*Clock, error) {
	clk, ok := ses.Driver.(drivers.Clock)
	if !ok {
		return nil, errNoClock
	}
	cctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	c, err := ReadClock(cctx, clk, t, now())
	if err != nil {
		return nil, err
	}
	return &Clock{DriftSeconds: c.DriftSeconds, ZoneDiffers: c.ZoneDiffers}, nil
}

// Step of a diagnosis.
type Step struct {
	ID     string         `json:"id"`
	Status string         `json:"status"`
	Data   map[string]any `json:"data,omitempty"`
}

// Diagnosis of one device.
type Diagnosis struct {
	Vendor   model.Vendor `json:"vendor,omitempty"`
	Model    string       `json:"model,omitempty"`
	Firmware string       `json:"firmware,omitempty"`
	Steps    []Step       `json:"steps"`
}

// Diagnose checks one device step by step. nets are this device's own IPv4
// networks.
func Diagnose(ctx context.Context, s Subject, now func() time.Time, nets []netip.Prefix) *Diagnosis {
	ctx, cancel := context.WithTimeout(ctx, Limit)
	defer cancel()
	out := &Diagnosis{Steps: []Step{}}
	add := func(id, status string, data map[string]any) {
		out.Steps = append(out.Steps, Step{ID: id, Status: status, Data: data})
	}
	skip := func(ids ...string) {
		for _, id := range ids {
			add(id, StepSkip, nil)
		}
	}

	if len(nets) > 0 {
		add("network", StepOK, nil)
	} else {
		add("network", StepWarn, nil)
	}
	if s.ByAddress {
		a, err := netip.ParseAddr(s.Host)
		switch {
		case err != nil || !a.IsPrivate() || len(nets) == 0:
			skip("subnet")
		case slices.ContainsFunc(nets, func(n netip.Prefix) bool { return n.Contains(a) }):
			add("subnet", StepOK, nil)
		default:
			add("subnet", StepWarn, nil)
		}
		ports := append([]int{s.Port}, pingPorts...)
		pg := Ping(ctx, s.Host, ports, PingCount)
		if pg.Received == 0 {
			add("reach", StepFail, map[string]any{"sent": pg.Sent, "received": 0})
		} else {
			status := StepOK
			if pg.Received < pg.Sent {
				status = StepWarn
			}
			add("reach", status, map[string]any{"sent": pg.Sent, "received": pg.Received, "ms": pg.Ms})
		}
		rtspPort := s.RTSPPort
		if rtspPort == 0 {
			rtspPort = 554
		}
		var open, closed []int
		for _, r := range PortScan(ctx, s.Host, unique(s.Port, rtspPort, 8000, 37777)) {
			if r.Open {
				open = append(open, r.Port)
			} else {
				closed = append(closed, r.Port)
			}
		}
		status := StepOK
		switch {
		case !slices.Contains(open, s.Port):
			status = StepFail
		case !slices.Contains(open, rtspPort):
			status = StepWarn
		}
		add("ports", status, map[string]any{"open": open, "closed": closed})
		cctx, c := context.WithTimeout(ctx, 4*time.Second)
		anonymous, ok := security.ONVIFAnonymous(cctx, nil, "http://"+net.JoinHostPort(s.Host, strconv.Itoa(s.Port)))
		c()
		switch {
		case !ok:
			skip("onvif")
		case anonymous:
			add("onvif", StepWarn, map[string]any{"anonymous": true})
		default:
			add("onvif", StepOK, nil)
		}
	} else {
		skip("subnet", "reach", "ports", "onvif")
	}

	ses, code := s.Login()
	if code != "" {
		add("login", StepFail, map[string]any{"code": code})
		skip("channels", "clock", "video", "recording", "password")
		return out
	}
	add("login", StepOK, nil)
	out.Vendor, out.Model, out.Firmware = ses.Info.Vendor, ses.Info.Model, ses.Info.Firmware
	t, code := ses.Target()
	if code != "" {
		skip("channels", "clock", "video", "recording", "password")
		return out
	}

	online, first := 0, 0
	for _, c := range ses.Channels {
		if c.Online {
			online++
			if first == 0 {
				first = c.Index
			}
		}
	}
	status := StepOK
	switch {
	case online == 0:
		status = StepFail
	case online < len(ses.Channels):
		status = StepWarn
	}
	add("channels", status, map[string]any{"total": len(ses.Channels), "online": online})

	if clock, err := deviceClock(ctx, ses, t, now); err != nil {
		skip("clock")
	} else {
		status = StepOK
		if clock.DriftSeconds > clockTolerance || clock.DriftSeconds < -clockTolerance || clock.ZoneDiffers {
			status = StepWarn
		}
		add("clock", status, map[string]any{"drift": clock.DriftSeconds, "zoneDiffers": clock.ZoneDiffers})
	}

	if first == 0 {
		skip("video")
	} else {
		data, status := map[string]any{}, StepOK
		for _, k := range []struct {
			kind model.StreamKind
			name string
		}{{model.StreamSub, "sub"}, {model.StreamMain, "main"}} {
			codec, err := describeStream(ctx, ses, t, first, k.kind)
			switch {
			case errors.Is(err, errNotRTSP):
				continue
			case err != nil:
				data[k.name] = "failed"
				status = StepFail
			default:
				data[k.name] = codec // "h264", "h265" or ""
			}
		}
		if len(data) == 0 {
			skip("video")
		} else {
			add("video", status, data)
		}
	}

	if with, searched := footage(ctx, ses, t); searched == 0 {
		skip("recording")
	} else {
		status = StepOK
		if with < searched {
			status = StepWarn
		}
		add("recording", status, map[string]any{"footage": with, "searched": searched})
	}

	switch strength := security.PasswordStrength(ses.Info.Vendor, s.Creds); strength {
	case "":
		add("password", StepOK, nil)
	default:
		add("password", StepWarn, map[string]any{"strength": strength})
	}
	return out
}

// AuditResult is the desktop's security check of one device.
type AuditResult struct {
	// Code says why nothing was checked: a core error code.
	Code     string                  `json:"code,omitempty"`
	Findings []model.SecurityFinding `json:"findings"`
	Checked  []string                `json:"checked"`
}

// Audit runs the security check of one device. It changes nothing.
func Audit(ctx context.Context, s Subject) AuditResult {
	out := AuditResult{Findings: []model.SecurityFinding{}, Checked: []string{}}
	ses, code := s.Login()
	if code != "" {
		out.Code = code
		return out
	}
	t, code := ses.Target()
	if code != "" {
		out.Code = code
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, Limit)
	defer cancel()
	in := security.Input{
		Vendor: ses.Info.Vendor, Creds: s.Creds, CredsOK: true, Firmware: ses.Info.Firmware,
		HTTPS: t.HTTPS, ViaVendorCloud: !s.ByAddress,
	}
	if au, ok := ses.Driver.(drivers.SecurityAuditor); ok {
		// A model without these settings still gets the generic checks.
		if rep, err := au.Security(ctx, t); err == nil {
			in.Report = rep
		}
	}
	if s.ByAddress && s.Host != "" {
		in.Open = security.OpenPorts(ctx, nil, s.Host, security.Ports)
		base := "http://" + net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
		if anonymous, ok := security.ONVIFAnonymous(ctx, nil, base); ok {
			in.ONVIFAnonymous = &anonymous
		}
	}
	findings, checked := security.Audit(in, security.Vulns)
	out.Findings = append(out.Findings, findings...)
	out.Checked = append(out.Checked, checked...)
	return out
}

var errNotRTSP = errors.New("not an RTSP source")

// describeStream asks the device to describe a live stream and returns its
// video codec. The source holds the login: it goes nowhere else.
func describeStream(ctx context.Context, ses *Session, t drivers.Target, channel int, kind model.StreamKind) (string, error) {
	src, err := ses.Driver.LiveSource(t, channel, kind)
	if err != nil {
		return "", errNotRTSP
	}
	u, err := url.Parse(strings.SplitN(src, "#", 2)[0])
	if err != nil || u.Scheme != "rtsp" {
		return "", errNotRTSP
	}
	port := 554
	if n, err := strconv.Atoi(u.Port()); err == nil {
		port = n
	}
	t.Host, u.User = u.Hostname(), nil
	cctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	return rtsp.Describe(cctx, t, port, u.String())
}
