package model

import "time"

// SecuritySeverity ranks a security finding. Warn and critical are kept for
// risks nobody chooses on purpose (UPnP opening ports, default or weak
// passwords, firmware with known vulnerabilities); a setting the user may
// want, such as the vendor's P2P cloud, is info.
type SecuritySeverity string

const (
	SeverityInfo     SecuritySeverity = "info"
	SeverityWarn     SecuritySeverity = "warn"
	SeverityCritical SecuritySeverity = "critical"
)

// Rank orders severities: info 1, warn 2, critical 3, anything else 0.
func (s SecuritySeverity) Rank() int {
	switch s {
	case SeverityInfo:
		return 1
	case SeverityWarn:
		return 2
	case SeverityCritical:
		return 3
	}
	return 0
}

// SecurityAction is a change the core can make on the device when the user
// asks for it (one click and a confirmation in the UI). Never run without one.
type SecurityAction string

const (
	ActionUPnPOff SecurityAction = "upnp.off" // stop UPnP port mapping on the router
	ActionP2POff  SecurityAction = "p2p.off"  // turn the vendor P2P/cloud service off ("LAN only")
)

// SecurityLink is a source for a finding (vendor advisory, NVD entry).
type SecurityLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// SecurityFinding is one result of a security check. Title, Detail and Fix
// are English sentences that the UI uses as t() keys; {name} placeholders
// are filled from Params.
type SecurityFinding struct {
	// ID is stable per kind of finding: "p2p", "upnp", "password.default",
	// "password.weak", "firmware.<CVE id>", "http", "onvif.anonymous",
	// "telnet", "ssh".
	ID       string            `json:"id"`
	Severity SecuritySeverity  `json:"severity"`
	Title    string            `json:"title"`
	Detail   string            `json:"detail,omitempty"`
	Fix      string            `json:"fix"`
	Params   map[string]string `json:"params,omitempty"`
	Links    []SecurityLink    `json:"links,omitempty"`
	// Action is the fix the core can apply on the user's click.
	Action SecurityAction `json:"action,omitempty"`
	// Uncertain: the match is a best estimate (e.g. a firmware range the
	// vendor lists per model); the UI says "may be affected".
	Uncertain bool `json:"uncertain,omitempty"`
	// Acknowledged: the user chose "Keep as is" for this exact finding. It
	// is not counted on Home and raises no notification until it changes.
	Acknowledged bool `json:"acknowledged,omitempty"`
}

// DeviceSecurity is the last security check of one device.
type DeviceSecurity struct {
	DeviceID  string            `json:"deviceId"`
	CheckedAt time.Time         `json:"checkedAt"`
	Findings  []SecurityFinding `json:"findings"`
	// Checked lists what could be checked: "p2p", "upnp", "password",
	// "firmware", "ports", "onvif".
	Checked []string `json:"checked"`
	// Error is set when the device could not be checked at all (English,
	// a t() key). Findings may still hold what was learnt before.
	Error string `json:"error,omitempty"`
}
