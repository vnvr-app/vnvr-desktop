// Package onvif is a minimal ONVIF Profile S driver: device information,
// media profiles, stream and snapshot URIs, authenticated with WS-UsernameToken
// (PasswordDigest) and, when the device asks for it, HTTP Digest.
//
// v0.1 exposes one channel per device: the first video source, with the first
// media profile as main stream and the second as sub stream. For live view the
// driver asks the device for its RTSP address (ResolveLive): the video engine
// is not let loose on whatever address a device answers with.
package onvif

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/diag"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/rtsp"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func init() { drivers.Register(Driver{}) }

// DevicePath is the standard device service path.
const DevicePath = "/onvif/device_service"

// Driver implements drivers.Driver for ONVIF devices.
type Driver struct{}

// Vendor implements drivers.Driver.
func (Driver) Vendor() model.Vendor { return model.VendorONVIF }

// Probe calls GetDeviceInformation, which checks the credentials.
func (Driver) Probe(ctx context.Context, t drivers.Target) (*model.DeviceInfo, error) {
	s := newSession(ctx, t)
	var r struct {
		Info struct {
			Manufacturer string `xml:"Manufacturer"`
			Model        string `xml:"Model"`
			Firmware     string `xml:"FirmwareVersion"`
			Serial       string `xml:"SerialNumber"`
			Hardware     string `xml:"HardwareId"`
		} `xml:"Body>GetDeviceInformationResponse"`
	}
	if err := s.call(s.deviceURL, `<GetDeviceInformation xmlns="http://www.onvif.org/ver10/device/wsdl"/>`, &r); err != nil {
		return nil, err
	}
	diag.From(ctx).SetHardware(r.Info.Hardware)
	m := strings.TrimSpace(r.Info.Model)
	if mf := strings.TrimSpace(r.Info.Manufacturer); mf != "" && !strings.HasPrefix(strings.ToLower(m), strings.ToLower(mf)) {
		m = strings.TrimSpace(mf + " " + m)
	}
	return &model.DeviceInfo{
		Vendor:       model.VendorONVIF,
		Model:        m,
		Serial:       strings.TrimSpace(r.Info.Serial),
		Firmware:     strings.TrimSpace(r.Info.Firmware),
		ChannelCount: 1,
	}, nil
}

// Channels returns the single channel built from the first two profiles.
func (Driver) Channels(ctx context.Context, t drivers.Target) ([]model.Channel, error) {
	s := newSession(ctx, t)
	profiles, err := s.profiles()
	if err != nil {
		return nil, err
	}
	if len(profiles) == 0 {
		return nil, fmt.Errorf("%w: no media profile", drivers.ErrUnsupported)
	}
	main := profiles[0]
	ch := model.Channel{
		Index:    1,
		Name:     strings.TrimSpace(main.VideoSource.Name),
		Online:   true,
		Main:     main.stream(),
		HasPTZ:   main.PTZ != nil,
		HasAudio: main.Audio != nil,
	}
	if ch.Name == "" {
		ch.Name = "Camera 1"
	}
	// go2rtc's subtype=1 is the second profile; report it only when it shows
	// the same video source.
	if len(profiles) > 1 && profiles[1].VideoSource.SourceToken == main.VideoSource.SourceToken {
		ch.Sub = profiles[1].stream()
	}
	return []model.Channel{ch}, nil
}

// LiveSource returns onvif://user:pass@host:port?subtype=0 (main) or 1 (sub),
// naming the stream without a network call; ResolveLive gives what plays.
func (Driver) LiveSource(t drivers.Target, channel int, kind model.StreamKind) (string, error) {
	if channel != 1 {
		return "", drivers.ErrNoChannel
	}
	sub := "0"
	switch kind {
	case model.StreamMain, "":
	case model.StreamSub:
		sub = "1"
	default:
		return "", fmt.Errorf("onvif: unknown stream kind %q", kind)
	}
	port := t.Port
	if port == 0 {
		port = 80
		if t.HTTPS {
			port = 443
		}
	}
	u := &url.URL{Scheme: "onvif", Host: net.JoinHostPort(t.Host, strconv.Itoa(port)), RawQuery: "subtype=" + sub}
	return rtsp.WithCredentials(u, t.Creds), nil
}

// ResolveLive asks the device for the RTSP address of its stream.
func (d Driver) ResolveLive(ctx context.Context, t drivers.Target, channel int, kind model.StreamKind) (string, error) {
	if _, err := d.LiveSource(t, channel, kind); err != nil {
		return "", err
	}
	s := newSession(ctx, t)
	profiles, err := s.profiles()
	if err != nil {
		return "", err
	}
	if len(profiles) == 0 {
		return "", fmt.Errorf("%w: no media profile", drivers.ErrUnsupported)
	}
	p := profiles[0]
	if kind == model.StreamSub && len(profiles) > 1 && profiles[1].VideoSource.SourceToken == p.VideoSource.SourceToken {
		p = profiles[1]
	}
	var r struct {
		URI string `xml:"Body>GetStreamUriResponse>MediaUri>Uri"`
	}
	body := `<GetStreamUri xmlns="http://www.onvif.org/ver10/media/wsdl"><StreamSetup>` +
		`<Stream xmlns="http://www.onvif.org/ver10/schema">RTP-Unicast</Stream>` +
		`<Transport xmlns="http://www.onvif.org/ver10/schema"><Protocol>RTSP</Protocol></Transport>` +
		`</StreamSetup><ProfileToken>` + xmlEscape(p.Token) + `</ProfileToken></GetStreamUri>`
	if err := s.call(s.mediaURL, body, &r); err != nil {
		return "", err
	}
	u, err := url.Parse(strings.TrimSpace(r.URI))
	if err != nil || (u.Scheme != "rtsp" && u.Scheme != "rtsps") || u.Hostname() == "" {
		return "", fmt.Errorf("%w: the device gave no RTSP address", drivers.ErrUnsupported)
	}
	// Devices behind NAT or with several interfaces often report another
	// address than the one we reach them on. Its port is kept.
	port := u.Port()
	if port == "" {
		port = strconv.Itoa(rtsp.DefaultPort)
	}
	if t.RTSPPort > 0 {
		port = strconv.Itoa(t.RTSPPort)
	}
	u.Host = net.JoinHostPort(t.Host, port)
	u.User = nil
	return rtsp.WithCredentials(u, t.Creds), nil
}

// Snapshot fetches the JPEG at GetSnapshotUri of the main profile.
func (Driver) Snapshot(ctx context.Context, t drivers.Target, channel int) ([]byte, error) {
	if channel != 1 {
		return nil, drivers.ErrNoChannel
	}
	s := newSession(ctx, t)
	profiles, err := s.profiles()
	if err != nil {
		return nil, err
	}
	if len(profiles) == 0 {
		return nil, drivers.ErrUnsupported
	}
	var r struct {
		URI string `xml:"Body>GetSnapshotUriResponse>MediaUri>Uri"`
	}
	body := `<GetSnapshotUri xmlns="http://www.onvif.org/ver10/media/wsdl"><ProfileToken>` + xmlEscape(profiles[0].Token) + `</ProfileToken></GetSnapshotUri>`
	if err := s.call(s.mediaURL, body, &r); err != nil {
		return nil, err
	}
	snap, err := s.sameDevice(strings.TrimSpace(r.URI), false)
	if err != nil {
		return nil, err
	}
	resp, err := httpauth.Get(ctx, s.client, snap)
	if err != nil {
		return nil, err
	}
	switch {
	case resp.Status == http.StatusUnauthorized:
		return nil, drivers.ErrAuth
	case resp.Status == http.StatusNotFound || resp.Status == http.StatusNotImplemented:
		return nil, drivers.ErrUnsupported
	case resp.Status != http.StatusOK:
		return nil, fmt.Errorf("onvif: snapshot HTTP status %d", resp.Status)
	case !bytes.HasPrefix(resp.Body, []byte{0xFF, 0xD8}):
		return nil, fmt.Errorf("onvif: snapshot is not a JPEG")
	}
	return resp.Body, nil
}

type profile struct {
	Token       string `xml:"token,attr"`
	Name        string `xml:"Name"`
	VideoSource struct {
		Name        string `xml:"Name"`
		SourceToken string `xml:"SourceToken"`
	} `xml:"VideoSourceConfiguration"`
	Video *struct {
		Encoding   string `xml:"Encoding"`
		Resolution struct {
			Width  int `xml:"Width"`
			Height int `xml:"Height"`
		} `xml:"Resolution"`
	} `xml:"VideoEncoderConfiguration"`
	Audio *struct{} `xml:"AudioEncoderConfiguration"`
	PTZ   *struct{} `xml:"PTZConfiguration"`
}

func (p profile) stream() model.StreamInfo {
	if p.Video == nil {
		return model.StreamInfo{}
	}
	return model.StreamInfo{Codec: codec(p.Video.Encoding), Width: p.Video.Resolution.Width, Height: p.Video.Resolution.Height}
}

func codec(s string) string {
	s = strings.ToUpper(s)
	switch {
	case strings.Contains(s, "265") || strings.Contains(s, "HEVC"):
		return "h265"
	case strings.Contains(s, "264"):
		return "h264"
	}
	return ""
}

// session holds what one driver call learns: the clock offset and the media
// service address.
type session struct {
	ctx       context.Context
	t         drivers.Target
	client    *http.Client
	base      *url.URL
	deviceURL string
	mediaURL  string
	offset    time.Duration // device clock minus ours
	synced    bool
}

func newSession(ctx context.Context, t drivers.Target) *session {
	base, _ := url.Parse(httpauth.BaseURL(t, 80))
	return &session{ctx: ctx, t: t, client: httpauth.Client(t), base: base, deviceURL: base.String() + DevicePath}
}

// syncClock reads the device clock (no auth needed) so the WS-Security
// timestamp is within the device's tolerance.
func (s *session) syncClock() error {
	if s.synced {
		return nil
	}
	s.synced = true
	var r struct {
		UTC struct {
			Date struct{ Year, Month, Day int }     `xml:"Date"`
			Time struct{ Hour, Minute, Second int } `xml:"Time"`
		} `xml:"Body>GetSystemDateAndTimeResponse>SystemDateAndTime>UTCDateTime"`
	}
	err := s.post(s.deviceURL, `<GetSystemDateAndTime xmlns="http://www.onvif.org/ver10/device/wsdl"/>`, false, &r)
	if err != nil {
		if errors.Is(err, drivers.ErrUnreachable) || errors.Is(err, context.Canceled) {
			return err
		}
		return nil // keep our clock
	}
	d, tm := r.UTC.Date, r.UTC.Time
	if d.Year > 1970 {
		dev := time.Date(d.Year, time.Month(d.Month), d.Day, tm.Hour, tm.Minute, tm.Second, 0, time.UTC)
		s.offset = time.Until(dev)
	}
	return nil
}

// media finds the media service address via GetCapabilities.
func (s *session) media() error {
	if s.mediaURL != "" {
		return nil
	}
	var r struct {
		XAddr string `xml:"Body>GetCapabilitiesResponse>Capabilities>Media>XAddr"`
	}
	err := s.call(s.deviceURL, `<GetCapabilities xmlns="http://www.onvif.org/ver10/device/wsdl"><Category>Media</Category></GetCapabilities>`, &r)
	if err != nil && !errors.Is(err, drivers.ErrUnsupported) {
		return err
	}
	s.mediaURL = s.deviceURL
	if x := strings.TrimSpace(r.XAddr); x != "" {
		if u, err := s.sameDevice(x, true); err == nil {
			s.mediaURL = u
		}
	}
	return nil
}

func (s *session) profiles() ([]profile, error) {
	if err := s.media(); err != nil {
		return nil, err
	}
	var r struct {
		Profiles []profile `xml:"Body>GetProfilesResponse>Profiles"`
	}
	if err := s.call(s.mediaURL, `<GetProfiles xmlns="http://www.onvif.org/ver10/media/wsdl"/>`, &r); err != nil {
		return nil, err
	}
	return r.Profiles, nil
}

// sameDevice points a URL the device returned at the address we reach it on:
// devices behind NAT or with several interfaces often report another IP. The
// scheme and port of the device's URL are kept unless replacePort is set
// (service addresses, which live on the port we already talk to).
func (s *session) sameDevice(raw string, replacePort bool) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("onvif: device returned an unusable URL")
	}
	u.User = nil
	if replacePort {
		u.Scheme = s.base.Scheme
		u.Host = s.base.Host
	} else {
		port := u.Port()
		if port == "" {
			port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
		}
		u.Host = net.JoinHostPort(s.t.Host, port)
	}
	return u.String(), nil
}

// call sends an authenticated SOAP request.
func (s *session) call(endpoint, body string, out any) error {
	if err := s.syncClock(); err != nil {
		return err
	}
	return s.post(endpoint, body, true, out)
}

func (s *session) post(endpoint, body string, auth bool, out any) error {
	var env bytes.Buffer
	env.WriteString(`<?xml version="1.0" encoding="UTF-8"?><s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Header>`)
	if auth && (s.t.Creds.Username != "" || s.t.Creds.Password != "") {
		env.WriteString(usernameToken(s.t.Creds, time.Now().Add(s.offset)))
	}
	env.WriteString(`</s:Header><s:Body>`)
	env.WriteString(body)
	env.WriteString(`</s:Body></s:Envelope>`)

	req, err := http.NewRequestWithContext(s.ctx, http.MethodPost, endpoint, bytes.NewReader(env.Bytes()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", `application/soap+xml; charset=utf-8`)
	r, err := httpauth.Do(s.client, req)
	if err != nil {
		return err
	}
	if f := parseFault(r.Body); f != nil {
		return f.err()
	}
	switch {
	case r.Status == http.StatusUnauthorized:
		return drivers.ErrAuth
	case r.Status == http.StatusForbidden:
		return fmt.Errorf("%w: access denied", drivers.ErrAuth)
	case r.Status == http.StatusNotFound || r.Status == http.StatusNotImplemented || r.Status == http.StatusMethodNotAllowed:
		return drivers.ErrUnsupported
	case r.Status != http.StatusOK:
		return fmt.Errorf("onvif: unexpected HTTP status %d", r.Status)
	}
	if err := xml.Unmarshal(r.Body, out); err != nil {
		return fmt.Errorf("onvif: bad SOAP response: %w", err)
	}
	return nil
}

// usernameToken builds the WS-Security header with a PasswordDigest:
// Base64(SHA1(nonce + created + password)).
func usernameToken(c model.Credentials, now time.Time) string {
	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce)
	created := now.UTC().Format("2006-01-02T15:04:05.000Z")
	h := sha1.New()
	h.Write(nonce)
	h.Write([]byte(created))
	h.Write([]byte(c.Password))
	digest := base64.StdEncoding.EncodeToString(h.Sum(nil))
	return `<Security s:mustUnderstand="1" xmlns="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-secext-1.0.xsd">` +
		`<UsernameToken><Username>` + xmlEscape(c.Username) + `</Username>` +
		`<Password Type="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-username-token-profile-1.0#PasswordDigest">` + digest + `</Password>` +
		`<Nonce EncodingType="http://docs.oasis-open.org/wss/2004/01/oasis-200401-soap-message-security-1.0#Base64Binary">` + base64.StdEncoding.EncodeToString(nonce) + `</Nonce>` +
		`<Created xmlns="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-utility-1.0.xsd">` + created + `</Created>` +
		`</UsernameToken></Security>`
}

type fault struct {
	Code     string   `xml:"Body>Fault>Code>Value"`
	Subcodes []string `xml:"Body>Fault>Code>Subcode>Value"`
	Sub2     []string `xml:"Body>Fault>Code>Subcode>Subcode>Value"`
	Reason   string   `xml:"Body>Fault>Reason>Text"`
	// SOAP 1.1 style, sent by some firmware.
	Code11   string `xml:"Body>Fault>faultcode"`
	Reason11 string `xml:"Body>Fault>faultstring"`
}

func parseFault(b []byte) *fault {
	if !bytes.Contains(b, []byte("Fault")) {
		return nil
	}
	var f fault
	if xml.Unmarshal(b, &f) != nil || f.Code == "" && f.Code11 == "" {
		return nil
	}
	return &f
}

func (f *fault) err() error {
	codes := strings.ToLower(strings.Join(append(append([]string{f.Code, f.Code11}, f.Subcodes...), f.Sub2...), " "))
	reason := strings.ToLower(f.Reason + " " + f.Reason11)
	switch {
	case strings.Contains(reason, "lock"):
		return drivers.ErrLocked
	case strings.Contains(codes, "notauthorized") || strings.Contains(codes, "failedauthentication") ||
		strings.Contains(reason, "not authorized") || strings.Contains(reason, "authority failure"):
		return drivers.ErrAuth
	case strings.Contains(codes, "actionnotsupported") || strings.Contains(codes, "notsupported") ||
		strings.Contains(codes, "noprofile") || strings.Contains(codes, "nosuchservice"):
		return drivers.ErrUnsupported
	}
	return fmt.Errorf("onvif: device fault %s", strings.TrimSpace(codes))
}

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
