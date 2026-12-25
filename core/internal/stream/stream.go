// Package stream runs go2rtc as a sidecar and exposes it to the UI through
// a token-checked media gateway. See docs/reference/media.md.
package stream

import (
	"context"
	"time"
)

// Manager owns the go2rtc process.
type Manager interface {
	// Start launches go2rtc on 127.0.0.1 with random port and credentials,
	// and restarts it with backoff if it exits, re-adding active streams.
	Start(ctx context.Context) error
	// Ensure adds or updates a stream. source is secret (it holds credentials).
	Ensure(ctx context.Context, name, source string) error
	// Remove deletes a stream from go2rtc.
	Remove(ctx context.Context, name string) error
	// Codec reports the video codec go2rtc sees on an active stream ("h264", "h265" or "").
	Codec(ctx context.Context, name string) (string, error)
	// Stop terminates go2rtc.
	Stop() error
}

// Ticket is what the UI gets to play one stream.
type Ticket struct {
	TrackID   string    `json:"trackId"`
	WebRTCURL string    `json:"webrtcUrl"` // POST SDP offer, get SDP answer (WHEP-like)
	MSEURL    string    `json:"mseUrl"`    // WebSocket, fMP4 segments
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expiresAt"` // the token must be used before this; the session then lives until closed
}

// Gateway is the localhost HTTP server the webview talks to.
// FileServer serves a local file (a recording) to the webview over the
// gateway: the URL carries a token, accepts Range requests and works until
// ttl ends, for any number of requests (a video element seeks with many).
type FileServer interface {
	ServeFile(path string, ttl time.Duration) (url string, err error)
}

type Gateway interface {
	// Issue creates a short-lived ticket bound to one stream name.
	Issue(streamName string, ttl time.Duration) (Ticket, error)
	// Close ends the playback session of a track.
	Close(trackID string)
	// Addr is the 127.0.0.1:port the gateway listens on.
	Addr() string
}
