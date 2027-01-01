package rpc

import "time"

// Local hub.* methods: the desktop UI manages remote access through these
// (docs/reference/hub-protocol.md). None of them is reachable remotely.
const (
	MethodHubStatus         = "hub.status"
	MethodHubConfigSet      = "hub.config.set"
	MethodHubTURNSet        = "hub.turn.set"
	MethodHubPairStart      = "hub.pair.start"
	MethodHubPairConfirm    = "hub.pair.confirm"
	MethodHubPairCancel     = "hub.pair.cancel"
	MethodHubClientsList    = "hub.clients.list"
	MethodHubClientsUpdate  = "hub.clients.update"
	MethodHubClientsRevoke  = "hub.clients.revoke"
	MethodHubSessionsList   = "hub.sessions.list"
	MethodHubSessionsClose  = "hub.sessions.close"
	MethodHubConnectPreview = "hub.connect.preview"
	MethodHubConnectPair    = "hub.connect.pair"
	MethodHubConnectForget  = "hub.connect.forget"
	MethodHubCloud          = "hub.cloud"
	MethodHubCloudLicence   = "hub.cloud.licence"

	MethodHubCloudLogin       = "hub.cloud.login"
	MethodHubCloudLoginCancel = "hub.cloud.login.cancel"
	MethodHubCloudSignOut     = "hub.cloud.signout"

	// NotifyHubChanged carries a HubStatus whenever any part of it changes.
	NotifyHubChanged = "hub.changed"
	// NotifyHubClients carries HubClientsResult when the paired list changes.
	NotifyHubClients = "hub.clients.changed"
	// NotifyHubSessions carries HubSessionsResult when remote sessions change.
	NotifyHubSessions = "hub.sessions.changed"
	// NotifyHubCloud carries HubCloud when plan, usage or licence change.
	NotifyHubCloud = "hub.cloud.changed"
)

// Machine roles.
const (
	RoleStandalone = "standalone"
	RoleHub        = "hub"
	RoleClient     = "client" // "Connect to another Hub"
)

// Relay modes.
const (
	RelayCloud = "cloud" // VNVR Cloud (wss://relay.vnvr.app)
	RelaySelf  = "self"  // self-hosted, URL given
	RelayLAN   = "lan"   // no relay: remote access off
)

// HubStatus is the whole remote-access state of this machine.
type HubStatus struct {
	Role string `json:"role"`
	// Name is how this Hub appears on paired devices.
	Name  string      `json:"name"`
	HubID string      `json:"hubId,omitempty"` // set once the Hub key exists
	Relay RelayConfig `json:"relay"`
	// RelayState: "off" | "connecting" | "online" | "error".
	RelayState string `json:"relayState"`
	RelayError string `json:"relayError,omitempty"`
	// Pairing is set while a pairing is open on this Hub.
	Pairing *PairingState `json:"pairing,omitempty"`
	// Remote is the Hub this machine connects to (role "client").
	Remote *RemoteHub `json:"remote,omitempty"`
	// Discoverable: other VNVR on the local network can find this Hub
	// (setting hub.discoverable, on unless turned off).
	Discoverable bool `json:"discoverable"`
	// OwnTURN is set when the owner saved their own Cloudflare TURN key.
	OwnTURN *OwnTURN `json:"ownTurn,omitempty"`
}

// OwnTURN is the owner's own Cloudflare TURN key; its token is never returned.
type OwnTURN struct {
	KeyID string `json:"keyId"`
	// State is how the last request to Cloudflare went: OwnTURNOK, or
	// OwnTURNRefused or OwnTURNUnreachable (the relay's TURN is used).
	// "" until the first request after a start.
	State string `json:"state,omitempty"`
}

// OwnTURN states.
const (
	OwnTURNOK          = "ok"
	OwnTURNRefused     = "refused"
	OwnTURNUnreachable = "unreachable"
)

// HubTURNSetParams saves the owner's own TURN key; both empty removes it.
type HubTURNSetParams struct {
	KeyID string `json:"keyId"`
	Token string `json:"token"`
}

// RelayConfig is the chosen relay.
type RelayConfig struct {
	Mode string `json:"mode"` // RelayCloud | RelaySelf | RelayLAN
	URL  string `json:"url"`  // effective URL ("" for lan)
}

// PairingState is an open pairing.
type PairingState struct {
	Link      string     `json:"link"`
	QR        string     `json:"qr"` // SVG path data of the link's QR code, 1 unit per module
	QRSize    int        `json:"qrSize"`
	ExpiresAt time.Time  `json:"expiresAt"`
	Role      string     `json:"role"`
	Channels  []HubChan  `json:"channels,omitempty"`
	Request   *PairAsk   `json:"request,omitempty"` // a client waiting for confirmation
	Done      *HubClient `json:"done,omitempty"`    // the client just paired
	// Handover is set for an installer handover (hub.handover.start).
	Handover *HandoverState `json:"handover,omitempty"`
}

// HandoverState is an open or finished handover.
type HandoverState struct {
	MaintenanceDays int    `json:"maintenanceDays"`
	Installer       string `json:"installer,omitempty"`
	// MaintenanceAllowed is the customer's answer, once a device asks.
	MaintenanceAllowed *bool `json:"maintenanceAllowed,omitempty"`
	Done               bool  `json:"done,omitempty"`
	Removed            int   `json:"removed,omitempty"`
	// MaintenanceUntil is when the installer's access ends (zero: removed).
	MaintenanceUntil time.Time `json:"maintenanceUntil,omitzero"`
}

// PairAsk is a client asking to pair: compare SAS with its screen.
type PairAsk struct {
	Name     string `json:"name"`
	Platform string `json:"platform"`
	SAS      string `json:"sas"`
}

// HubChan is a channel in an ACL.
type HubChan struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
}

// HubClient is a paired device.
type HubClient struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Platform string    `json:"platform"`
	Role     string    `json:"role"`
	Channels []HubChan `json:"channels,omitempty"` // empty: all
	PairedAt time.Time `json:"pairedAt"`
	LastSeen time.Time `json:"lastSeen,omitzero"`
	Online   bool      `json:"online"`
	// Access is "" (normal), "installer" or "maintenance".
	Access    string    `json:"access,omitempty"`
	ExpiresAt time.Time `json:"expiresAt,omitzero"` // zero: no expiry
}

// HubSession is one live remote session on this Hub.
type HubSession struct {
	ID       string          `json:"id"`
	ClientID string          `json:"clientId"`
	Name     string          `json:"name"`
	Path     string          `json:"path"` // "lan" | "p2p" | "relay" | "" while connecting
	RTTMs    int             `json:"rttMs,omitempty"`
	Since    time.Time       `json:"since"`
	Tracks   []HubSessionTrk `json:"tracks"`
}

// HubSessionTrk is a video a remote session plays.
type HubSessionTrk struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
	Kind     string `json:"kind"` // "live" | "playback"
}

// RemoteHub.Manage.
const (
	ManageOK      = "ok"
	ManageRole    = "role"    // not an owner
	ManageCameras = "cameras" // an owner limited to some cameras
	ManageVersion = "version" // the Hub's VNVR is too old
)

// RemoteHub is the Hub a client-role machine is paired with.
type RemoteHub struct {
	HubID string `json:"hubId"`
	Name  string `json:"name"`
	// State: "connecting" | "online" | "offline" | "revoked", or "off" when
	// paired but this computer is not in the client role.
	State string   `json:"state"`
	Path  string   `json:"path,omitempty"`
	Error string   `json:"error,omitempty"`
	Role  string   `json:"role"`
	Perms []string `json:"perms,omitempty"`
	// Manage says whether this computer can add, edit and remove the Hub's
	// devices, or why not (Manage…); empty while the Hub is not connected.
	Manage string `json:"manage,omitempty"`
	// Handover is set when this computer became the owner in a handover.
	Handover *RemoteHandover `json:"handover,omitempty"`
}

// RemoteHandover is what the customer's computer keeps of a handover.
type RemoteHandover struct {
	At               time.Time `json:"at"`
	Installer        string    `json:"installer,omitempty"`
	MaintenanceUntil time.Time `json:"maintenanceUntil,omitzero"`
}

type HubConfigSetParams struct {
	Role      *string `json:"role,omitempty"`
	RelayMode *string `json:"relayMode,omitempty"`
	RelayURL  *string `json:"relayUrl,omitempty"`
	Name      *string `json:"name,omitempty"`
	// Discoverable lets other VNVR on the local network find this Hub
	// (docs/reference/hub-discovery.md).
	Discoverable *bool `json:"discoverable,omitempty"`
}

type HubPairStartParams struct {
	Role     string    `json:"role"` // owner | operator | viewer
	Channels []HubChan `json:"channels,omitempty"`
}

type HubPairConfirmParams struct {
	Accept bool `json:"accept"`
}

type HubClientsResult struct {
	Clients []HubClient `json:"clients"`
}

type HubClientUpdateParams struct {
	ID       string    `json:"id"`
	Role     string    `json:"role"`
	Channels []HubChan `json:"channels"`
}

type HubIDParams struct {
	ID string `json:"id"`
}

type HubSessionsResult struct {
	Sessions []HubSession `json:"sessions"`
}

type HubLinkParams struct {
	Link string `json:"link"`
	// AllowMaintenance answers a handover link's maintenance request.
	AllowMaintenance bool `json:"allowMaintenance,omitempty"`
}

type HubPreviewResult struct {
	HubID   string `json:"hubId"`
	HubName string `json:"hubName"`
	SAS     string `json:"sas"`
	// Handover is set for an installer's handover link.
	Handover *HandoverPreview `json:"handover,omitempty"`
}

// HandoverPreview is what a handover link asks of the customer.
type HandoverPreview struct {
	Installer       string `json:"installer,omitempty"`
	MaintenanceDays int    `json:"maintenanceDays"` // 0: the installer keeps no access
}

// CloudUpgradeURL is where the owner buys VNVR Cloud.
const CloudUpgradeURL = "https://vnvr.app/cloud"

// HubCloud is VNVR Cloud for this Hub (docs/reference/relay-licence.md).
type HubCloud struct {
	RelayMode  string `json:"relayMode"`  // RelayCloud | RelaySelf | RelayLAN
	RelayState string `json:"relayState"` // as in HubStatus
	// Plan as the relay reports it: "free" | "cloud" | "unlimited", or ""
	// when unknown (relay offline, older relay, or not a Hub).
	Plan  string      `json:"plan"`
	Usage *CloudUsage `json:"usage,omitempty"`
	// Licence is the licence key saved on this Hub, if any.
	Licence *CloudLicence `json:"licence,omitempty"`
	// LastLimit is the last time the relay left TURN out of a session:
	// "turn_quota" (monthly cap used up) or "turn_sessions" (too many at once).
	LastLimit   string    `json:"lastLimit,omitempty"`
	LastLimitAt time.Time `json:"lastLimitAt,omitzero"`
	UpgradeURL  string    `json:"upgradeUrl"`
	// Account is set on a Hub that uses VNVR Cloud: it needs a signed-in
	// account for the relay to serve it.
	Account *CloudAccount `json:"account,omitempty"`
}

// CloudAccount is who is signed in ("" nobody) and a sign-in under way.
type CloudAccount struct {
	Email string      `json:"email"`
	Login *CloudLogin `json:"login,omitempty"`
}

// CloudLogin is the page to finish a sign-in on, and the code it shows.
type CloudLogin struct {
	URL     string    `json:"url"`
	Code    string    `json:"code"`
	Expires time.Time `json:"expires"`
}

// HubCloudSignOutParams also deletes the account when Delete is set.
type HubCloudSignOutParams struct {
	Delete bool `json:"delete,omitempty"`
}

// CloudUsage is TURN usage this month (UTC) on the relay.
type CloudUsage struct {
	Metered         bool      `json:"metered"` // false: the relay does not count TURN bytes
	TURNBytesUsed   int64     `json:"turnBytesUsed"`
	TURNBytesCap    int64     `json:"turnBytesCap"` // 0 = unlimited
	TURNSessions    int       `json:"turnSessions"`
	TURNSessionsCap int       `json:"turnSessionsCap"` // 0 = unlimited
	PeriodStart     time.Time `json:"periodStart"`
	ResetAt         time.Time `json:"resetAt"`
}

// CloudLicence is a saved licence key (never returned whole).
type CloudLicence struct {
	ID           string    `json:"id"`
	Plan         string    `json:"plan"`
	TURNBytes    int64     `json:"turnBytes"`
	TURNSessions int       `json:"turnSessions"`
	Expires      time.Time `json:"expires"`
	// Status: "pending" (not checked by the relay yet), "ok", "invalid",
	// "expired", "wrong_hub", "revoked", or "unsupported" (the relay takes no licences).
	Status string `json:"status"`
}

// HubCloudParams asks hub.cloud to fetch fresh usage from the relay first.
type HubCloudParams struct {
	Refresh bool `json:"refresh,omitempty"`
}

// HubCloudLicenceParams saves ("" removes) the licence key.
type HubCloudLicenceParams struct {
	Licence string `json:"licence"`
}
