package hikvision

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
)

var _ drivers.PTZ = Driver{}

func put(ctx context.Context, t drivers.Target, path string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, httpauth.BaseURL(t, 80)+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/xml")
	}
	r, err := httpauth.Do(httpauth.Client(t), req)
	if err != nil {
		return err
	}
	return check(r)
}

func pct(f float64) int { return int(math.Round(math.Max(-1, math.Min(1, f)) * 100)) }

// PTZMove sends ISAPI continuous: pan, tilt and zoom in -100..100.
func (Driver) PTZMove(ctx context.Context, t drivers.Target, channel int, m drivers.Move) error {
	if channel < 1 || channel > maxChannel {
		return drivers.ErrNoChannel
	}
	body := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?><PTZData><pan>%d</pan><tilt>%d</tilt><zoom>%d</zoom></PTZData>`, pct(m.Pan), pct(m.Tilt), pct(m.Zoom))
	return put(ctx, t, "/ISAPI/PTZCtrl/channels/"+strconv.Itoa(channel)+"/continuous", []byte(body))
}

// PTZStop sends a zero continuous move.
func (d Driver) PTZStop(ctx context.Context, t drivers.Target, channel int, _ drivers.Move) error {
	return d.PTZMove(ctx, t, channel, drivers.Move{})
}

// PTZGotoPreset implements drivers.PTZ.
func (Driver) PTZGotoPreset(ctx context.Context, t drivers.Target, channel int, preset int) error {
	if channel < 1 || channel > maxChannel {
		return drivers.ErrNoChannel
	}
	if preset < 1 {
		return drivers.ErrUnsupported
	}
	return put(ctx, t, "/ISAPI/PTZCtrl/channels/"+strconv.Itoa(channel)+"/presets/"+strconv.Itoa(preset)+"/goto", nil)
}
