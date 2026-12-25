package stream

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"

	redactpkg "github.com/vnvr-app/vnvr-desktop/core/internal/redact"
)

// apiPaths are the only go2rtc HTTP paths the sidecar serves (api.allow_paths).
// /api/stream.mp4 copies a stream to a file for clip recording (vnvr-core
// only: the gateway does not forward it). Everything else (web UI, /api/config, /api/exit, /api/restart, the
// unauthenticated /onvif/ server, HLS, MJPEG...) is not registered at all.
var apiPaths = []string{"/api", "/api/streams", "/api/webrtc", "/api/ws", "/api/stream.mp4"}

// sidecarConfig is what one go2rtc process is started with.
type sidecarConfig struct {
	APIAddr    string // 127.0.0.1:port, TCP
	WebRTCAddr string // 127.0.0.1:port, UDP only
	Username   string
	Password   string
	Debug      bool // debug mode: go2rtc logs more
}

func (c sidecarConfig) logLevel() string {
	if c.Debug {
		return "debug"
	}
	return "warn"
}

// render returns the go2rtc config as a single-line JSON document. go2rtc
// treats a -config argument starting with '{' as inline config: no config
// file path is set, so the API cannot write streams back to disk.
func (c sidecarConfig) render() string {
	off := map[string]string{"listen": ""}
	cfg := map[string]any{
		"api": map[string]any{
			"listen":      c.APIAddr,
			"username":    c.Username,
			"password":    c.Password,
			"local_auth":  true, // go2rtc skips auth for loopback clients unless set
			"origin":      "",   // same-origin WebSocket only
			"allow_paths": apiPaths,
		},
		"rtsp": off, // no restreaming to the network
		"rtmp": off,
		"srtp": off, // HomeKit SRTP server, default :8443
		"webrtc": map[string]any{
			"listen":      c.WebRTCAddr + "/udp",
			"candidates":  []string{}, // the gateway writes the only candidate
			"ice_servers": []any{},    // no STUN: nothing leaves the machine
			"filters": map[string]any{
				"loopback": true,
				"ips":      []string{"127.0.0.1"},
				"networks": []string{"udp4"},
			},
		},
		"log": map[string]any{"level": c.logLevel(), "format": "text"},
	}
	b, _ := json.Marshal(cfg)
	return string(b)
}

func newSidecarConfig() (sidecarConfig, error) {
	api, err := freeTCPPort()
	if err != nil {
		return sidecarConfig{}, err
	}
	rtc, err := freeUDPPort()
	if err != nil {
		return sidecarConfig{}, err
	}
	return sidecarConfig{
		APIAddr:    api,
		WebRTCAddr: rtc,
		Username:   randomHex(16),
		Password:   randomHex(16),
	}, nil
}

var randRead = rand.Read

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := randRead(b); err != nil {
		panic("stream: crypto/rand failed: " + err.Error())
	}
	return hex.EncodeToString(b)
}

func freeTCPPort() (string, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer ln.Close()
	return ln.Addr().String(), nil
}

func freeUDPPort() (string, error) {
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer c.Close()
	return c.LocalAddr().String(), nil
}

var reStreamName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func validName(name string) error {
	if !reStreamName.MatchString(name) {
		return fmt.Errorf("stream: invalid stream name")
	}
	return nil
}

// allowedSchemes are the go2rtc sources vnvr-core may add. Anything that
// makes go2rtc run a program (exec:, ffmpeg:, echo:, expr:) or reach a cloud
// service is refused.
var allowedSchemes = map[string]bool{
	"rtsp": true, "rtsps": true, "rtspx": true,
	"dvrip": true,
	"http":  true, "https": true,
}

// validSource checks a source without ever putting it in the error.
func validSource(source string) error {
	if source == "" || strings.ContainsAny(source, "\r\n\x00") {
		return fmt.Errorf("stream: invalid source")
	}
	u, err := url.Parse(source)
	if err != nil || u.Host == "" {
		return fmt.Errorf("stream: invalid source")
	}
	if !allowedSchemes[strings.ToLower(u.Scheme)] {
		return fmt.Errorf("stream: source scheme not allowed")
	}
	return nil
}

// redact removes URL credentials and login parameters from a go2rtc log line,
// and any of the given secrets.
func redact(line string, secrets ...string) string {
	line = redactpkg.Secrets(line)
	for _, s := range secrets {
		if s != "" {
			line = strings.ReplaceAll(line, s, "***")
		}
	}
	return line
}
