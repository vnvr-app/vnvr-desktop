// Package hikvision is the driver for Hikvision and HiLook recorders and
// cameras, over ISAPI (HTTP + XML) and RTSP.
package hikvision

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/diag"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/rtsp"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func init() { drivers.Register(Driver{}) }

// maxChannel keeps <ch>01 a valid ISAPI stream id.
const maxChannel = 999

// Driver implements drivers.Driver for ISAPI devices.
type Driver struct{}

// Vendor implements drivers.Driver.
func (Driver) Vendor() model.Vendor { return model.VendorHikvision }

type deviceInfo struct {
	DeviceName      string `xml:"deviceName"`
	Model           string `xml:"model"`
	SerialNumber    string `xml:"serialNumber"`
	FirmwareVersion string `xml:"firmwareVersion"`
	FirmwareBuild   string `xml:"firmwareReleasedDate"`
	DeviceType      string `xml:"deviceType"`
	HardwareVersion string `xml:"hardwareVersion"`
}

// Probe reads /ISAPI/System/deviceInfo (which checks the credentials) and
// counts the channels.
func (d Driver) Probe(ctx context.Context, t drivers.Target) (*model.DeviceInfo, error) {
	c := httpauth.Client(t)
	var di deviceInfo
	if err := getXML(ctx, c, t, "/ISAPI/System/deviceInfo", &di); err != nil {
		return nil, err
	}
	diag.From(ctx).SetHardware(di.HardwareVersion)
	info := &model.DeviceInfo{
		Vendor:   model.VendorHikvision,
		Model:    strings.TrimSpace(di.Model),
		Serial:   strings.TrimSpace(di.SerialNumber),
		Firmware: strings.TrimSpace(strings.TrimSpace(di.FirmwareVersion) + " " + strings.TrimSpace(di.FirmwareBuild)),
	}
	chans, err := channels(ctx, c, t)
	if err != nil {
		return nil, err
	}
	info.ChannelCount = len(chans)
	return info, nil
}

// Channels implements drivers.Driver.
func (d Driver) Channels(ctx context.Context, t drivers.Target) ([]model.Channel, error) {
	return channels(ctx, httpauth.Client(t), t)
}

type proxyChannelList struct {
	Channels []struct {
		ID   int    `xml:"id"`
		Name string `xml:"name"`
	} `xml:"InputProxyChannel"`
}

type proxyStatusList struct {
	Status []struct {
		ID     int    `xml:"id"`
		Online string `xml:"online"`
		Detect string `xml:"chanDetectResult"`
	} `xml:"InputProxyChannelStatus"`
}

type videoInputList struct {
	Inputs []struct {
		ID      int    `xml:"id"`
		Name    string `xml:"name"`
		Enabled string `xml:"videoInputEnabled"`
		ResDesc string `xml:"resDesc"`
	} `xml:"VideoInputChannel"`
}

type streamingChannelList struct {
	Channels []struct {
		ID      int    `xml:"id"`
		Name    string `xml:"channelName"`
		Enabled string `xml:"enabled"`
		Video   struct {
			Codec  string `xml:"videoCodecType"`
			Width  int    `xml:"videoResolutionWidth"`
			Height int    `xml:"videoResolutionHeight"`
		} `xml:"Video"`
		Audio struct {
			Enabled string `xml:"enabled"`
		} `xml:"Audio"`
	} `xml:"StreamingChannel"`
}

func channels(ctx context.Context, c *http.Client, t drivers.Target) ([]model.Channel, error) {
	byIdx := map[int]*model.Channel{}

	// IP channels. A Turbo HD DVR answers this with an empty list, not an error.
	var proxies proxyChannelList
	err := getXML(ctx, c, t, "/ISAPI/ContentMgmt/InputProxy/channels", &proxies)
	recorder := err == nil
	switch {
	case err == nil:
		for _, p := range proxies.Channels {
			if p.ID < 1 || p.ID > maxChannel {
				continue
			}
			byIdx[p.ID] = &model.Channel{Index: p.ID, Name: strings.TrimSpace(p.Name)}
		}
		if len(byIdx) > 0 {
			var st proxyStatusList
			if err := getXML(ctx, c, t, "/ISAPI/ContentMgmt/InputProxy/channels/status", &st); err == nil {
				for _, s := range st.Status {
					if ch := byIdx[s.ID]; ch != nil {
						ch.Online = isTrue(s.Online) || strings.EqualFold(s.Detect, "connect")
					}
				}
			} else if !errors.Is(err, drivers.ErrUnsupported) {
				return nil, err
			} else {
				for _, ch := range byIdx {
					ch.Online = true // state unknown: let go2rtc try
				}
			}
		}
	case errors.Is(err, drivers.ErrUnsupported):
	default:
		return nil, err
	}

	// Local inputs: a camera, or the analog/TVI ports of a DVR. Hybrid
	// recorders number these with the same ids as the IP channels.
	hasIP := len(byIdx) > 0
	unproven := map[int]bool{} // inputs beside IP channels, until a stream shows they are real
	var vi videoInputList
	err = getXML(ctx, c, t, "/ISAPI/System/Video/inputs/channels", &vi)
	if err != nil && !errors.Is(err, drivers.ErrUnsupported) && len(byIdx) == 0 {
		return nil, err
	}
	if err == nil {
		for _, in := range vi.Inputs {
			if in.ID < 1 || in.ID > maxChannel || byIdx[in.ID] != nil {
				continue
			}
			online := (in.Enabled == "" || isTrue(in.Enabled)) && !noVideo(in.ResDesc)
			byIdx[in.ID] = &model.Channel{Index: in.ID, Name: strings.TrimSpace(in.Name), Online: online}
			if hasIP {
				unproven[in.ID] = true
			}
		}
	}
	listed := len(byIdx) > 0 // a channel list was read; otherwise streams may name the channels

	// Codecs and resolutions of <ch>01 (main) and <ch>02 (sub).
	var sc streamingChannelList
	err = getXML(ctx, c, t, "/ISAPI/Streaming/channels", &sc)
	if err != nil && !errors.Is(err, drivers.ErrUnsupported) {
		return nil, err
	}
	for _, s := range sc.Channels {
		idx, kind := s.ID/100, s.ID%100
		delete(unproven, idx)
		ch := byIdx[idx]
		if ch == nil {
			if listed || idx < 1 || idx > maxChannel {
				continue
			}
			ch = &model.Channel{Index: idx, Name: strings.TrimSpace(s.Name), Online: true}
			byIdx[idx] = ch
		}
		info := model.StreamInfo{Codec: codec(s.Video.Codec), Width: s.Video.Width, Height: s.Video.Height}
		switch kind {
		case 1:
			ch.Main = info
			ch.HasAudio = isTrue(s.Audio.Enabled)
			if ch.Name == "" {
				ch.Name = strings.TrimSpace(s.Name)
			}
		case 2:
			ch.Sub = info
		}
	}

	// A recorder may list all its slots as inputs: one without a stream is empty.
	for idx := range unproven {
		delete(byIdx, idx)
	}

	if len(byIdx) == 0 && !recorder {
		// Nothing listed at all: a camera with a minimal ISAPI. Assume one channel.
		byIdx[1] = &model.Channel{Index: 1, Online: true}
	}

	out := make([]model.Channel, 0, len(byIdx))
	for _, ch := range byIdx {
		if ch.Name == "" {
			ch.Name = fmt.Sprintf("Camera %d", ch.Index)
		}
		out = append(out, *ch)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Index < out[j].Index })
	return out, nil
}

// LiveSource returns rtsp://user:pass@host:554/Streaming/Channels/<ch>01 (main)
// or <ch>02 (sub).
func (Driver) LiveSource(t drivers.Target, channel int, kind model.StreamKind) (string, error) {
	id, err := streamID(channel, kind)
	if err != nil {
		return "", err
	}
	u := rtsp.URL(t.Host, rtsp.DefaultPort, "/Streaming/Channels/"+id, nil)
	return rtsp.WithCredentials(u, t.Creds), nil
}

// Snapshot returns a JPEG from /ISAPI/Streaming/channels/<ch>01/picture.
func (Driver) Snapshot(ctx context.Context, t drivers.Target, channel int) ([]byte, error) {
	id, err := streamID(channel, model.StreamMain)
	if err != nil {
		return nil, err
	}
	r, err := httpauth.Get(ctx, httpauth.Client(t), httpauth.BaseURL(t, 80)+"/ISAPI/Streaming/channels/"+id+"/picture")
	if err != nil {
		return nil, err
	}
	if r.Status == http.StatusNotFound {
		return nil, drivers.ErrNoChannel
	}
	if err := check(r); err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(r.Body, []byte{0xFF, 0xD8}) {
		return nil, fmt.Errorf("hikvision: snapshot is not a JPEG")
	}
	return r.Body, nil
}

func streamID(channel int, kind model.StreamKind) (string, error) {
	if channel < 1 || channel > maxChannel {
		return "", drivers.ErrNoChannel
	}
	switch kind {
	case model.StreamMain, "":
		return strconv.Itoa(channel*100 + 1), nil
	case model.StreamSub:
		return strconv.Itoa(channel*100 + 2), nil
	}
	return "", fmt.Errorf("hikvision: unknown stream kind %q", kind)
}

func getXML(ctx context.Context, c *http.Client, t drivers.Target, path string, v any) error {
	r, err := httpauth.Get(ctx, c, httpauth.BaseURL(t, 80)+path)
	if err != nil {
		return err
	}
	if err := check(r); err != nil {
		return err
	}
	if err := xml.Unmarshal(r.Body, v); err != nil {
		return fmt.Errorf("hikvision: bad XML from %s: %w", path, err)
	}
	return nil
}

// responseStatus is ISAPI's error body; userCheck is what newer firmware sends
// with a 401 when the account is locked.
type responseStatus struct {
	XMLName       xml.Name
	StatusCode    int    `xml:"statusCode"`
	StatusString  string `xml:"statusString"`
	SubStatusCode string `xml:"subStatusCode"`
	LockStatus    string `xml:"lockStatus"`
	UnlockTime    int    `xml:"unlockTime"`
}

// reason is the device's own word for a refusal, safe to log.
func (rs responseStatus) reason() string {
	s := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, rs.SubStatusCode)
	if s == "" {
		return "no reason given"
	}
	return s[:min(len(s), 40)]
}

// check maps an ISAPI HTTP status to the driver errors.
func check(r *httpauth.Response) error {
	if r.Status >= 200 && r.Status < 300 {
		return nil
	}
	var rs responseStatus
	_ = xml.Unmarshal(r.Body, &rs)
	locked := strings.EqualFold(rs.LockStatus, "lock") || strings.Contains(strings.ToLower(rs.SubStatusCode), "lock")
	switch r.Status {
	case http.StatusUnauthorized:
		if locked {
			return drivers.ErrLocked
		}
		return drivers.ErrAuth
	case http.StatusForbidden:
		if locked {
			return drivers.ErrLocked
		}
		switch strings.ToLower(rs.SubStatusCode) {
		case "lowprivilege", "nopermission":
			return fmt.Errorf("%w: user lacks permission", drivers.ErrAuth)
		}
		return drivers.ErrUnsupported
	case http.StatusNotFound, http.StatusNotImplemented, http.StatusMethodNotAllowed:
		return drivers.ErrUnsupported
	case http.StatusBadRequest:
		if strings.EqualFold(rs.SubStatusCode, "notSupport") {
			return drivers.ErrUnsupported
		}
	}
	return fmt.Errorf("hikvision: %w: HTTP status %d, %s", drivers.ErrRefused, r.Status, rs.reason())
}

func isTrue(s string) bool { return strings.EqualFold(strings.TrimSpace(s), "true") }

func noVideo(res string) bool {
	return strings.EqualFold(strings.TrimSpace(res), "NO VIDEO")
}

func codec(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	switch {
	case strings.Contains(s, "265") || strings.Contains(s, "HEVC"):
		return "h265"
	case strings.Contains(s, "264") || strings.Contains(s, "AVC"):
		return "h264"
	}
	return ""
}
