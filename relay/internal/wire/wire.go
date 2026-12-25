// Package wire is the part of the Hub protocol the relay speaks
// (docs/reference/hub-protocol.md). It mirrors core/internal/hub/proto
// (signal.go, proto.go) so this module stays standalone and can move to its
// own repository; wire_test.go checks it against the core's test vectors.
package wire

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"strings"
)

// Version is the protocol version.
const Version = 1

// Path is the WebSocket endpoint.
const Path = "/v1/ws"

// MaxMessage bounds one message.
const MaxMessage = 64 << 10

// Msg is every relay message; T says which fields are set.
type Msg struct {
	T       string          `json:"t"`
	Nonce   string          `json:"nonce,omitempty"`
	Proto   int             `json:"proto,omitempty"`
	Relay   string          `json:"relay,omitempty"`
	PK      string          `json:"pk,omitempty"`
	Sig     string          `json:"sig,omitempty"`
	Hub     string          `json:"hub,omitempty"`
	Conn    string          `json:"conn,omitempty"`
	To      string          `json:"to,omitempty"`
	From    string          `json:"from,omitempty"`
	Session string          `json:"session,omitempty"`
	Accept  bool            `json:"accept,omitempty"`
	Packet  json.RawMessage `json:"packet,omitempty"`
	ICE     []ICEServer     `json:"ice,omitempty"`
	Code    string          `json:"code,omitempty"`
	// Licence is a VNVR Cloud licence token a Hub may add to auth.
	Licence string `json:"licence,omitempty"`
	// Limit says the Hub is over a TURN cap of its plan (LimitQuota,
	// LimitSessions): TURN is still given, and the Hub sends relayed video
	// at standard quality.
	Limit string `json:"limit,omitempty"`
	// Usage is the Hub's plan and TURN usage (ready and usage to a Hub).
	Usage *Usage `json:"usage,omitempty"`
}

// Usage is a Hub's plan, caps and TURN usage this month (docs/reference/relay-licence.md).
type Usage struct {
	Plan string `json:"plan"` // PlanFree, PlanCloud, PlanUnlimited
	// Licence is the state of the licence the Hub presented: "" (none),
	// "ok", "invalid", "expired", "wrong_hub", "revoked", or "unsupported" (this relay
	// does not take licences).
	Licence    string `json:"licence,omitempty"`
	LicenceID  string `json:"licenceId,omitempty"`
	LicenceExp int64  `json:"licenceExp,omitempty"`
	// Metered is false when this relay cannot count TURN bytes.
	Metered         bool  `json:"metered"`
	TURNBytesUsed   int64 `json:"turnBytesUsed"`
	TURNBytesCap    int64 `json:"turnBytesCap"` // 0 = unlimited
	TURNSessions    int   `json:"turnSessions"`
	TURNSessionsCap int   `json:"turnSessionsCap"` // 0 = unlimited
	PeriodStart     int64 `json:"periodStart"`     // unix, UTC month start
	ResetAt         int64 `json:"resetAt"`         // unix, next UTC month start
}

// Plans.
const (
	PlanFree      = "free"
	PlanCloud     = "cloud"
	PlanUnlimited = "unlimited"
)

// Limits: the Hub is over a TURN cap; relayed video at standard quality.
const (
	LimitQuota    = "turn_quota"    // monthly TURN bytes of the plan used up
	LimitSessions = "turn_sessions" // more TURN sessions at once than the plan has
)

// Message types.
const (
	Challenge = "challenge"
	Auth      = "auth"
	Client    = "client"
	Ready     = "ready"
	Signal    = "signal"
	ICE       = "ice"
	Error     = "error"
	// UsageMsg: Hub → relay asks, relay → Hub answers with Usage.
	UsageMsg = "usage"
)

// Error codes.
const (
	ErrUnavailable = "unavailable"
	ErrRate        = "rate_limited"
	ErrBad         = "bad_request"
	ErrAuth        = "auth"
	ErrReplaced    = "replaced"
)

// ICEServer is a STUN/TURN server.
type ICEServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

// AuthSigned is what a Hub signs with its key.
func AuthSigned(nonce []byte) []byte { return append([]byte("vnvr-relay-auth-v1\n"), nonce...) }

var idEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// ID is the hub id of a key.
func ID(pub ed25519.PublicKey) string {
	h := sha256.Sum256(pub)
	return strings.ToLower(idEncoding.EncodeToString(h[:]))[:16]
}

// ValidID checks the shape of an id.
func ValidID(s string) bool {
	if len(s) != 16 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z') && !(c >= '2' && c <= '7') {
			return false
		}
	}
	return true
}

// B64 and UnB64 are base64url without padding.
func B64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// UnB64 decodes and checks the length (n > 0).
func UnB64(s string, n int) ([]byte, bool) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || (n > 0 && len(b) != n) {
		return nil, false
	}
	return b, true
}

// ValidSession accepts the client's session id: B64 of 16 bytes.
func ValidSession(s string) bool {
	_, ok := UnB64(s, 16)
	return ok
}
