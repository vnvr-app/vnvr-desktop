package proto

// Role is what a paired client may do.
type Role string

// Roles in v0.3. Admin over the network (owner managing clients remotely)
// comes with remote invites in v0.4; every admin action happens on the Hub.
const (
	RoleOwner    Role = "owner"
	RoleOperator Role = "operator"
	RoleViewer   Role = "viewer"
)

// Valid reports whether r is a known role.
func (r Role) Valid() bool {
	return r == RoleOwner || r == RoleOperator || r == RoleViewer
}

// Perm is a permission a remote method needs.
type Perm string

const (
	PermView     Perm = "view"
	PermPlayback Perm = "playback"
	PermPTZ      Perm = "ptz"
	// PermTalk speaks through a camera (talk.*). Hearing one needs only
	// PermView: its sound is part of the live stream.
	PermTalk Perm = "talk"
	// PermAdmin manages the Hub's paired devices remotely (owner only):
	// list them and revoke one, e.g. the installer's maintenance access
	// after a handover.
	PermAdmin Perm = "admin"
	// PermSearch searches cameras with AI from afar (hub-remote-ai): live watches, recording scans and their pictures.
	// Owner only for now; an operator gets it when the owner allows it (later).
	PermSearch Perm = "search"
)

// Perms lists what a role grants.
func (r Role) Perms() []Perm {
	switch r {
	case RoleOwner:
		return []Perm{PermView, PermPlayback, PermPTZ, PermTalk, PermAdmin, PermSearch}
	case RoleOperator:
		return []Perm{PermView, PermPlayback, PermPTZ, PermTalk}
	case RoleViewer:
		return []Perm{PermView}
	}
	return nil
}

// Has reports whether the role grants p.
func (r Role) Has(p Perm) bool {
	for _, x := range r.Perms() {
		if x == p {
			return true
		}
	}
	return false
}

// Chan is one camera channel a client may see.
type Chan struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
}

// RemoteMethods is the whole remote API: the method and the permission it
// needs. Anything else is refused with CodeForbidden before any handler runs,
// so no remote call can reach settings, the vault, device management,
// recording or AI configuration. Methods marked channel-scoped also have
// their deviceId/channel checked against the client's channel list; a
// "channels" list (AI search) is checked the same way, every item.
//
// AI search (PermSearch) is scoped further by the remote layer: a client only
// sees, cancels and gets pictures of the scans it started, and ai.status
// answers only its state.
var RemoteMethods = map[string]Perm{
	"hello":              "",
	"devices.list":       PermView, // filtered to the client's channels; host, port and URLs removed
	"live.open":          PermView,
	"live.close":         PermView,
	"snapshot.get":       PermView,
	"events.list":        PermView, // filtered to the client's channels
	"events.snapshot":    PermView,
	"events.subscribe":   PermView,
	"events.unsubscribe": PermView,
	"recordings.search":  PermPlayback,
	"playback.open":      PermPlayback,
	"ptz.move":           PermPTZ,
	"ptz.stop":           PermPTZ,
	"ptz.preset.goto":    PermPTZ,
	"talk.open":          PermTalk, // a granted channel; one talk per device
	"talk.data":          PermTalk, // only the session that opened the talk
	"talk.close":         PermTalk,
	MethodAccessList:     PermAdmin,
	MethodAccessRevoke:   PermAdmin,

	"ai.status":             PermSearch, // {state} only
	"ai.live.start":         PermSearch, // ends with the session
	"ai.live.stop":          PermSearch,
	"ai.live.list":          PermSearch,
	"ai.search":             PermSearch,
	"ai.scan.status":        PermSearch, // the client's own scans
	"ai.scan.cancel":        PermSearch,
	"ai.scan.notify":        PermSearch,
	"ai.appearance.picture": PermSearch, // results the client was sent
	"ai.stats":              PermView,   // counts only, no pictures; channels checked
	"ai.rules.types":        PermSearch, // the table of rule types (no camera data)
	"ai.violations.list":    PermSearch, // filtered to the client's channels
	"ai.violations.review":  PermSearch, // a violation of a granted channel
	"ai.violations.picture": PermSearch, // a violation of a granted channel
	"ai.objects.list":       PermSearch, // pictures of people and vehicles; channels checked, audited
	"ai.plates.search":      PermSearch, // plate crops and vehicle pictures; channels checked
	"ai.plates.classes.get": PermSearch, // what plate colours mean (no camera data); set is local only
}

// Remote-only methods (not in the local API).
const (
	MethodEventsSubscribe   = "events.subscribe"
	MethodEventsUnsubscribe = "events.unsubscribe"
	// MethodAccessList lists the devices paired with the Hub (AccessList).
	MethodAccessList = "access.list"
	// MethodAccessRevoke unpairs one device (AccessRevoke); not the caller.
	MethodAccessRevoke = "access.revoke"
)

// AccessNow is sent with devices.changed when the owner changed what the
// client may do; a plain devices.changed has no params. Older Hubs send none,
// and the client then learns its role at the next hello.
type AccessNow struct {
	Role  Role   `json:"role"`
	Perms []Perm `json:"perms"`
}

// AccessEntry is a paired device as access.list shows it.
type AccessEntry struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Platform  string `json:"platform"`
	Role      Role   `json:"role"`
	Access    string `json:"access,omitempty"`    // "" | "installer" | "maintenance"
	ExpiresAt int64  `json:"expiresAt,omitempty"` // Unix seconds; 0: no expiry
	PairedAt  int64  `json:"pairedAt"`
	LastSeen  int64  `json:"lastSeen,omitempty"`
	Online    bool   `json:"online"`
	Self      bool   `json:"self,omitempty"` // the caller
}

// AccessList is the answer of access.list.
type AccessList struct {
	Clients []AccessEntry `json:"clients"`
}

// AccessRevoke are the params of access.revoke.
type AccessRevoke struct {
	ID string `json:"id"`
}
