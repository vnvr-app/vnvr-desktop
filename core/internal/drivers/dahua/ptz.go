package dahua

import (
	"context"
	"errors"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
)

var _ drivers.PTZ = Driver{}

// ptzCodes turns a move into the CGI direction and zoom codes:
// /cgi-bin/ptz.cgi?action=start&channel=N&code=<Code>&arg1=0&arg2=<speed 1-8>&arg3=0.
func ptzCodes(m drivers.Move) (dir, zoom string, speed int) {
	h, v := sign(m.Pan), sign(m.Tilt)
	switch {
	case h < 0 && v > 0:
		dir = "LeftUp"
	case h > 0 && v > 0:
		dir = "RightUp"
	case h < 0 && v < 0:
		dir = "LeftDown"
	case h > 0 && v < 0:
		dir = "RightDown"
	case v > 0:
		dir = "Up"
	case v < 0:
		dir = "Down"
	case h < 0:
		dir = "Left"
	case h > 0:
		dir = "Right"
	}
	switch sign(m.Zoom) {
	case 1:
		zoom = "ZoomTele"
	case -1:
		zoom = "ZoomWide"
	}
	s := math.Max(math.Abs(m.Pan), math.Abs(m.Tilt))
	speed = int(math.Round(s * 8))
	speed = max(1, min(8, speed))
	return dir, zoom, speed
}

func sign(f float64) int {
	switch {
	case f > 0.01:
		return 1
	case f < -0.01:
		return -1
	}
	return 0
}

// ptzCall sends one PTZ command: over CGI, or over the device's own port when
// CGI is off, as on many Imou cameras.
func ptzCall(ctx context.Context, t drivers.Target, channel int, action, code string, arg2 int) error {
	if channel < 1 || channel > maxChannel {
		return drivers.ErrNoChannel
	}
	if t.DahuaPort == 0 && t.RTSPPort > 0 {
		return ptzCGI(ctx, t, channel, action, code, arg2)
	}
	l := ptzLineOf(t)
	cctx, cancel := ctx, context.CancelFunc(func() {})
	switch l.way() {
	case wayOwnPort:
		return l.send(ctx, t, channel, action, code, arg2)
	case wayUnknown:
		// CGI that is off may stay silent: leave time for the other way.
		if dl, ok := ctx.Deadline(); ok {
			cctx, cancel = context.WithTimeout(ctx, time.Until(dl)/2)
		}
	}
	err := ptzCGI(cctx, t, channel, action, code, arg2)
	cancel()
	if err == nil {
		l.learn(wayCGI)
		return nil
	}
	if !cgiOff(err) && !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		return err
	}
	if oerr := l.send(ctx, t, channel, action, code, arg2); oerr != nil {
		return err
	}
	l.learn(wayOwnPort)
	return nil
}

func ptzCGI(ctx context.Context, t drivers.Target, channel int, action, code string, arg2 int) error {
	q := url.Values{"action": {action}, "channel": {strconv.Itoa(channel)}, "code": {code},
		"arg1": {"0"}, "arg2": {strconv.Itoa(arg2)}, "arg3": {"0"}}
	r, err := httpauth.Get(ctx, httpauth.Client(t), httpauth.BaseURL(t, 80)+"/cgi-bin/ptz.cgi?"+q.Encode())
	if err != nil {
		return err
	}
	return check(r)
}

// PTZMove implements drivers.PTZ.
func (Driver) PTZMove(ctx context.Context, t drivers.Target, channel int, m drivers.Move) error {
	dir, zoom, speed := ptzCodes(m)
	if dir != "" {
		if err := ptzCall(ctx, t, channel, "start", dir, speed); err != nil {
			return err
		}
	}
	if zoom != "" {
		return ptzCall(ctx, t, channel, "start", zoom, 0)
	}
	return nil
}

// PTZStop implements drivers.PTZ.
func (Driver) PTZStop(ctx context.Context, t drivers.Target, channel int, last drivers.Move) error {
	dir, zoom, _ := ptzCodes(last)
	if dir == "" && zoom == "" {
		dir = "Up" // stopping any code halts the head
	}
	var first error
	if dir != "" {
		first = ptzCall(ctx, t, channel, "stop", dir, 0)
	}
	if zoom != "" {
		if err := ptzCall(ctx, t, channel, "stop", zoom, 0); first == nil {
			first = err
		}
	}
	return first
}

// PTZGotoPreset implements drivers.PTZ (GotoPreset takes the preset in arg2).
func (Driver) PTZGotoPreset(ctx context.Context, t drivers.Target, channel int, preset int) error {
	if preset < 1 {
		return drivers.ErrUnsupported
	}
	return ptzCall(ctx, t, channel, "start", "GotoPreset", preset)
}

// hasPTZ reads getCurrentProtocolCaps: caps.Pan / caps.Tile (sic) / caps.Zoom.
func hasPTZ(caps map[string]string) bool {
	for _, k := range []string{"caps.Pan", "caps.Tile", "caps.Tilt", "caps.Zoom"} {
		if strings.EqualFold(caps[k], "true") {
			return true
		}
	}
	return false
}
