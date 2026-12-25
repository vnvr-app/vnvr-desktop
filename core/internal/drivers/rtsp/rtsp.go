// Package rtsp is the driver for a camera added by a plain RTSP URL. It also
// exports the URL helpers the vendor drivers use to build go2rtc sources.
package rtsp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// DefaultPort is the RTSP port devices use unless configured otherwise.
const DefaultPort = 554

func init() { drivers.Register(Driver{}) }

// Driver implements drivers.Driver for a manual RTSP URL (Target.RTSPURL).
type Driver struct{}

// Vendor implements drivers.Driver.
func (Driver) Vendor() model.Vendor { return model.VendorRTSP }

// Probe checks the URL, then asks the camera for the stream (RTSP DESCRIBE)
// with the target's credentials, or those in the URL when the target has
// none. A refused login is ErrAuth, a wrong path ErrNoChannel and no answer
// ErrUnreachable, so a camera that cannot play is not added as if it could.
// An rtsps:// URL, or a server that answers DESCRIBE in a way this check does
// not understand, is accepted as before: go2rtc decides when it plays.
func (Driver) Probe(ctx context.Context, t drivers.Target) (*model.DeviceInfo, error) {
	if _, err := check(ctx, t); err != nil {
		return nil, err
	}
	return &model.DeviceInfo{Vendor: model.VendorRTSP, ChannelCount: 1}, nil
}

// Channels reports the single stream of the URL with its video codec, read
// from the camera. A login the camera refuses is an error; a camera that does
// not answer is reported offline.
func (Driver) Channels(ctx context.Context, t drivers.Target) ([]model.Channel, error) {
	u, err := Parse(t.RTSPURL)
	if err != nil {
		return nil, err
	}
	codec, err := check(ctx, t)
	if errors.Is(err, drivers.ErrAuth) || errors.Is(err, drivers.ErrLocked) {
		return nil, err
	}
	s := model.StreamInfo{Codec: codec}
	return []model.Channel{{Index: 1, Name: u.Hostname(), Online: err == nil, Main: s, Sub: s}}, nil
}

// check sends DESCRIBE for the target's URL and returns the video codec ("" if
// unknown). See Probe for what is accepted.
func check(ctx context.Context, t drivers.Target) (string, error) {
	u, err := Parse(t.RTSPURL)
	if err != nil {
		return "", err
	}
	if u.Scheme == "rtsps" {
		return "", nil
	}
	creds := t.Creds
	if creds.Username == "" && creds.Password == "" && u.User != nil {
		creds.Username = u.User.Username()
		creds.Password, _ = u.User.Password()
	}
	u.User = nil
	port := DefaultPort
	if p := u.Port(); p != "" {
		port, _ = strconv.Atoi(p)
	}
	tt := t
	tt.Host, tt.Creds = u.Hostname(), creds
	codec, err := Describe(ctx, tt, port, u.String())
	if errors.Is(err, drivers.ErrUnsupported) {
		return "", nil
	}
	return codec, err
}

// LiveSource returns the URL with the target's credentials. Main and sub are
// the same stream.
func (Driver) LiveSource(t drivers.Target, channel int, _ model.StreamKind) (string, error) {
	if channel != 1 {
		return "", drivers.ErrNoChannel
	}
	u, err := Parse(t.RTSPURL)
	if err != nil {
		return "", err
	}
	if t.Creds.Username != "" || t.Creds.Password != "" {
		u.User = nil
	}
	return WithCredentials(u, t.Creds), nil
}

// Snapshot is not available for a plain RTSP URL.
func (Driver) Snapshot(context.Context, drivers.Target, int) ([]byte, error) {
	return nil, drivers.ErrUnsupported
}

// ErrBadURL is returned for a URL that is not a usable rtsp:// or rtsps:// URL.
var ErrBadURL = errors.New("invalid RTSP URL")

// Parse checks a manual RTSP URL. Errors never include the URL, which may hold
// a password.
func Parse(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("%w: empty", ErrBadURL)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot parse", ErrBadURL)
	}
	switch strings.ToLower(u.Scheme) {
	case "rtsp", "rtsps":
		u.Scheme = strings.ToLower(u.Scheme)
	default:
		return nil, fmt.Errorf("%w: scheme must be rtsp or rtsps", ErrBadURL)
	}
	if u.Hostname() == "" {
		return nil, fmt.Errorf("%w: missing host", ErrBadURL)
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("%w: bad port", ErrBadURL)
		}
	}
	if u.Opaque != "" || strings.ContainsAny(u.Host, " \t\r\n") {
		return nil, fmt.Errorf("%w: malformed", ErrBadURL)
	}
	return u, nil
}

// URL builds rtsp://host:port/path?query without credentials.
func URL(host string, port int, path string, query url.Values) *url.URL {
	if port == 0 {
		port = DefaultPort
	}
	return &url.URL{
		Scheme:   "rtsp",
		Host:     net.JoinHostPort(host, strconv.Itoa(port)),
		Path:     path,
		RawQuery: query.Encode(),
	}
}

// WithCredentials returns u as a string with creds in the userinfo. Every byte
// outside the RFC 3986 unreserved set is percent-encoded, so passwords with
// '@', ':', '/', '#' or '%' survive any URL parser. If creds are empty the
// existing userinfo of u is kept.
func WithCredentials(u *url.URL, creds model.Credentials) string {
	c := *u
	if creds.Username == "" && creds.Password == "" {
		return c.String()
	}
	c.User = nil
	s := c.String()
	scheme, rest, _ := strings.Cut(s, "://")
	return scheme + "://" + escape(creds.Username) + ":" + escape(creds.Password) + "@" + rest
}

func escape(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}
