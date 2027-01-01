package proto

import "strings"

// DataChannel labels. The client opens "rpc" first; it then opens one
// "media:<trackId>" per video it plays.
const (
	ChannelRPC   = "rpc"
	MediaPrefix  = "media:"
	MediaChunk   = 16 << 10 // bytes of payload per media message
	RPCChunk     = 16 << 10 // the rpc channel is a byte stream cut into ≤16 KiB messages
	MediaMaxSize = 32 << 20 // one fMP4 fragment, reassembled
)

// MediaLabel is the DataChannel label for a track.
func MediaLabel(trackID string) string { return MediaPrefix + trackID }

// MediaTrack returns the track id of a media label.
func MediaTrack(label string) (string, bool) {
	if !strings.HasPrefix(label, MediaPrefix) || len(label) == len(MediaPrefix) {
		return "", false
	}
	return label[len(MediaPrefix):], true
}

// Media framing. Each DataChannel message starts with one header byte:
//
//	'o' open    client → hub  JSON MediaOpen (first and only client message)
//	'm' mime    hub → client  the MSE mime string, before any data
//	'c' chunk   hub → client  part of a fragment, more follows
//	'e' end     hub → client  last part of a fragment (or a whole one)
//	'x' error   hub → client  UTF-8 reason; the hub closes the channel
//
// The first fragment is the init segment (ftyp+moov); later ones are
// moof+mdat pairs. When the channel backs up the hub drops whole fragments
// until the next keyframe, so the client never sees a partial GOP.
const (
	MediaOpenByte  = 'o'
	MediaMimeByte  = 'm'
	MediaChunkByte = 'c'
	MediaEndByte   = 'e'
	MediaErrByte   = 'x'
)

// MediaOpen is the client's first message on a media channel.
type MediaOpen struct {
	// Codecs the client can play, as the webview's MSE probe gives them
	// (go2rtc's list, e.g. "avc1.640029,hvc1.1.6.L153.B0,mp4a.40.2").
	Codecs string `json:"codecs"`
}

// Hello is the first call on the rpc channel ("hello" method).
type Hello struct {
	Proto  int      `json:"proto"`
	Client string   `json:"client"`
	Caps   []string `json:"caps,omitempty"`
}

// HelloResult is the Hub's answer.
type HelloResult struct {
	Proto    int      `json:"proto"`
	HubID    string   `json:"hubId"`
	HubName  string   `json:"hubName"`
	Version  string   `json:"version"`
	ClientID string   `json:"clientId"`
	Role     Role     `json:"role"`
	Channels []Chan   `json:"channels,omitempty"`
	Perms    []Perm   `json:"perms"`
	Caps     []string `json:"caps,omitempty"`
	// Direct lists the Hub's direct signaling addresses ("ip:port") on its
	// local networks, for the next connection (docs/reference/hub-discovery.md).
	Direct []string `json:"direct,omitempty"`
}

// Capabilities.
const (
	CapMSE = "media-fmp4" // media channels carry fMP4 for MSE
	// CapAISearch: the Hub offers AI search to remote clients that have
	// PermSearch (ai.live.*, ai.search, ai.scan.*, ai.appearance.picture).
	CapAISearch = "ai-search"
	// CapAIStats: the Hub answers ai.stats (counts for the overview) to
	// remote clients with PermView, for the channels they are granted.
	CapAIStats = "ai-stats"
	// CapAIViolations: the Hub lists AI rule violations and takes reviews
	// (ai.rules.types, ai.violations.*) from clients with PermSearch, for
	// the channels they are granted. Rules themselves are set on the Hub.
	CapAIViolations = "ai-violations"
	// CapAIObjects: the Hub answers ai.objects.list (people and vehicles
	// with colours and thumbs) to remote clients with PermSearch.
	CapAIObjects = "ai-objects"
	// CapPhoneCamera: a phone with PermDevices can send its own camera to the
	// Hub (phonecam.*).
	CapPhoneCamera = "phone-camera"
	// CapComputerRecordings: recordings.search and playback.open take
	// source "computer", what the Hub itself recorded on its disk or NAS.
	CapComputerRecordings = "computer-recordings"
)

// Remote notifications sent by the Hub on the rpc channel, besides the
// local ones it forwards (events.new, stream.state, devices.changed).
const (
	// NotifySessionClosed is sent right before the Hub closes a session.
	NotifySessionClosed = "session.closed" // {reason}
)

// SessionClosed is the params of session.closed.
type SessionClosed struct {
	Reason string `json:"reason"`
}
