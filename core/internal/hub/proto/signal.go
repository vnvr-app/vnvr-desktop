package proto

import "encoding/json"

// Signal is the payload inside a sealed Packet.
//
//	client → hub  connect   (session, ts, client)
//	hub → client  accept | reject (reason)
//	client → hub  offer     (sdp: complete ICE gathering, no trickle)
//	hub → client  answer    (sdp)
//
// The DTLS fingerprints are inside the signed SDPs, so a relay or TURN server
// cannot sit in the middle of the WebRTC connection either.
type Signal struct {
	Type    string `json:"type"`
	Session string `json:"session"` // random, chosen by the client (B64 of 16 bytes)
	TS      int64  `json:"ts"`      // sender's unix time, checked with CheckTime
	SDP     string `json:"sdp,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Client  string `json:"client,omitempty"` // e.g. "vnvr-desktop/0.3.0"
	// OwnTURN in a connect: this client takes ICE servers from the accept.
	OwnTURN bool `json:"ownTurn,omitempty"`
	// ICE in an accept: the Hub owner's own TURN, used by both ends instead
	// of the relay's. Sealed, so the relay cannot read or change it.
	ICE []ICEServer `json:"ice,omitempty"`
}

// Signal types.
const (
	SigConnect = "connect"
	SigAccept  = "accept"
	SigReject  = "reject"
	SigOffer   = "offer"
	SigAnswer  = "answer"
)

// Reject reasons (also used as session close reasons).
const (
	ReasonNotPaired = "not_paired" // unknown or revoked client: pair again in the LAN
	ReasonClock     = "clock"      // clocks differ by more than 60 s
	ReasonBusy      = "busy"       // too many sessions on the Hub
	ReasonDisabled  = "disabled"   // the machine is no longer a Hub
	ReasonRevoked   = "revoked"    // the owner revoked this client (session close)
	ReasonClosed    = "closed"     // the owner ended the session (session close)
	ReasonBad       = "bad_request"
)

// ---- relay WebSocket messages (JSON text frames) ----

// Relay endpoint and version.
const (
	RelayPath = "/v1/ws"
)

// RelayMsg is every message on the relay WebSocket; T says which fields are set.
//
//	relay → any     challenge {nonce, proto, relay}
//	hub → relay     auth      {pk, sig}              sig = Ed25519(RelayAuthSigned(nonce))
//	client → relay  client    {}
//	relay → any     ready     {hub | conn}
//	client → relay  signal    {to: hub_id, session, packet}
//	relay → hub     signal    {from: conn, session, packet}
//	hub → relay     signal    {to: conn, session, accept?, packet}
//	relay → client  signal    {from: hub_id, session, packet, ice?}
//	relay → hub     ice       {session, ice, limit?}  after an accept
//	hub → relay     usage     {}                      ask for plan and TURN usage
//	relay → hub     usage     {usage}                 also in the hub's ready
//	relay → any     error     {code, session?}
//
// auth may carry a VNVR Cloud licence; signal to a client and ice to a hub
// carry limit when the Hub is over a TURN cap of its plan. TURN is still
// given; the Hub sends relayed video at standard quality (docs/reference/relay-licence.md). Relays before this change gave STUN only instead.
type RelayMsg struct {
	T       string          `json:"t"`
	Nonce   string          `json:"nonce,omitempty"`
	Proto   int             `json:"proto,omitempty"`
	Relay   string          `json:"relay,omitempty"` // relay software/version
	PK      string          `json:"pk,omitempty"`
	Sig     string          `json:"sig,omitempty"`
	Hub     string          `json:"hub,omitempty"`
	Conn    string          `json:"conn,omitempty"`
	To      string          `json:"to,omitempty"`
	From    string          `json:"from,omitempty"`
	Session string          `json:"session,omitempty"`
	Accept  bool            `json:"accept,omitempty"`
	Packet  json.RawMessage `json:"packet,omitempty"` // a Packet, opaque to the relay
	ICE     []ICEServer     `json:"ice,omitempty"`
	Code    string          `json:"code,omitempty"`
	Licence string          `json:"licence,omitempty"` // hub → relay auth
	Limit   string          `json:"limit,omitempty"`   // RelayLimitQuota, RelayLimitSessions
	Usage   *RelayUsage     `json:"usage,omitempty"`
}

// RelayUsage is a Hub's plan, caps and TURN usage this month, as the relay
// counts them (docs/reference/relay-licence.md). Older relays send none.
type RelayUsage struct {
	Plan            string `json:"plan"` // RelayPlanFree, RelayPlanCloud, RelayPlanUnlimited
	Licence         string `json:"licence,omitempty"`
	LicenceID       string `json:"licenceId,omitempty"`
	LicenceExp      int64  `json:"licenceExp,omitempty"`
	Metered         bool   `json:"metered"`
	TURNBytesUsed   int64  `json:"turnBytesUsed"`
	TURNBytesCap    int64  `json:"turnBytesCap"`
	TURNSessions    int    `json:"turnSessions"`
	TURNSessionsCap int    `json:"turnSessionsCap"`
	PeriodStart     int64  `json:"periodStart"`
	ResetAt         int64  `json:"resetAt"`
}

// Relay plans and limits.
const (
	RelayPlanFree      = "free"
	RelayPlanCloud     = "cloud"
	RelayPlanUnlimited = "unlimited"

	RelayLimitQuota    = "turn_quota"    // the Hub's monthly TURN bytes are used up
	RelayLimitSessions = "turn_sessions" // more TURN sessions at once than the plan has
)

// QualityStandard in a live.open or playback.open result: the Hub sent the
// sub stream because the video goes through TURN and the Hub is over a TURN
// cap of its plan.
const QualityStandard = "standard"

// Relay message types.
const (
	RelayChallenge = "challenge"
	RelayAuth      = "auth"
	RelayClient    = "client"
	RelayReady     = "ready"
	RelaySignal    = "signal"
	RelayICE       = "ice"
	RelayError     = "error"
	RelayUsageMsg  = "usage"
)

// Relay error codes. "unavailable" is the same for an unknown and an offline
// hub, so the relay cannot be used to probe which hub ids exist.
const (
	RelayErrUnavailable = "unavailable"
	RelayErrRate        = "rate_limited"
	RelayErrBad         = "bad_request"
	RelayErrAuth        = "auth"
	RelayErrReplaced    = "replaced" // another connection authenticated as this hub
)

// RelayAuthSigned is what a Hub signs to prove it holds the key of its id.
func RelayAuthSigned(nonce []byte) []byte {
	return append([]byte("vnvr-relay-auth-v1\n"), nonce...)
}

// ICEServer is a STUN/TURN server as WebRTC takes it.
type ICEServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

// MaxPacket bounds one relay message (an SDP with many candidates fits easily).
const MaxPacket = 64 << 10
