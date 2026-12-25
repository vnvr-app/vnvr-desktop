package onvif

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
)

var _ drivers.PTZ = Driver{}

const ptzNS = "http://www.onvif.org/ver20/ptz/wsdl"

// ptzTarget finds the PTZ service address and the main profile token.
func (s *session) ptzTarget(channel int) (endpoint, token string, err error) {
	if channel != 1 {
		return "", "", drivers.ErrNoChannel
	}
	profiles, err := s.profiles()
	if err != nil {
		return "", "", err
	}
	if len(profiles) == 0 || profiles[0].PTZ == nil {
		return "", "", fmt.Errorf("%w: no PTZ on this profile", drivers.ErrUnsupported)
	}
	var r struct {
		XAddr string `xml:"Body>GetCapabilitiesResponse>Capabilities>PTZ>XAddr"`
	}
	err = s.call(s.deviceURL, `<GetCapabilities xmlns="http://www.onvif.org/ver10/device/wsdl"><Category>PTZ</Category></GetCapabilities>`, &r)
	if err != nil && !errors.Is(err, drivers.ErrUnsupported) {
		return "", "", err
	}
	endpoint = s.deviceURL
	if x := strings.TrimSpace(r.XAddr); x != "" {
		if u, err := s.sameDevice(x, true); err == nil {
			endpoint = u
		}
	}
	return endpoint, profiles[0].Token, nil
}

func clamp(f float64) float64 { return math.Max(-1, math.Min(1, f)) }

// PTZMove sends ContinuousMove with normalised velocities.
func (Driver) PTZMove(ctx context.Context, t drivers.Target, channel int, m drivers.Move) error {
	s := newSession(ctx, t)
	ep, tok, err := s.ptzTarget(channel)
	if err != nil {
		return err
	}
	body := fmt.Sprintf(`<ContinuousMove xmlns="%s"><ProfileToken>%s</ProfileToken><Velocity>`+
		`<PanTilt xmlns="http://www.onvif.org/ver10/schema" x="%.2f" y="%.2f"/>`+
		`<Zoom xmlns="http://www.onvif.org/ver10/schema" x="%.2f"/></Velocity></ContinuousMove>`,
		ptzNS, xmlEscape(tok), clamp(m.Pan), clamp(m.Tilt), clamp(m.Zoom))
	var out struct{}
	return s.call(ep, body, &out)
}

// PTZStop stops pan, tilt and zoom.
func (Driver) PTZStop(ctx context.Context, t drivers.Target, channel int, _ drivers.Move) error {
	s := newSession(ctx, t)
	ep, tok, err := s.ptzTarget(channel)
	if err != nil {
		return err
	}
	body := fmt.Sprintf(`<Stop xmlns="%s"><ProfileToken>%s</ProfileToken><PanTilt>true</PanTilt><Zoom>true</Zoom></Stop>`, ptzNS, xmlEscape(tok))
	var out struct{}
	return s.call(ep, body, &out)
}

// PTZGotoPreset goes to the n-th preset returned by GetPresets.
func (Driver) PTZGotoPreset(ctx context.Context, t drivers.Target, channel int, preset int) error {
	s := newSession(ctx, t)
	ep, tok, err := s.ptzTarget(channel)
	if err != nil {
		return err
	}
	var r struct {
		Presets []struct {
			Token string `xml:"token,attr"`
		} `xml:"Body>GetPresetsResponse>Preset"`
	}
	if err := s.call(ep, fmt.Sprintf(`<GetPresets xmlns="%s"><ProfileToken>%s</ProfileToken></GetPresets>`, ptzNS, xmlEscape(tok)), &r); err != nil {
		return err
	}
	if preset < 1 || preset > len(r.Presets) {
		return fmt.Errorf("%w: preset %d not set", drivers.ErrUnsupported, preset)
	}
	body := fmt.Sprintf(`<GotoPreset xmlns="%s"><ProfileToken>%s</ProfileToken><PresetToken>%s</PresetToken></GotoPreset>`,
		ptzNS, xmlEscape(tok), xmlEscape(r.Presets[preset-1].Token))
	var out struct{}
	return s.call(ep, body, &out)
}
