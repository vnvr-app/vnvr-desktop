package rpc

import (
	"github.com/vnvr-app/vnvr-desktop/core/internal/alerts"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
)

// Per-camera alert rules. Local only, like
// notify.*: not offered to remote sessions through the Hub.
const (
	MethodAlertsRulesList = "alerts.rules.list"
	MethodAlertsRulesSet  = "alerts.rules.set"
	MethodAlertsRecent    = "alerts.recent"
)

// AlertRulesResult lists rules; channel 0 is a device's default.
type AlertRulesResult struct {
	Rules []alerts.Stored `json:"rules"`
}

// AlertRuleSetParams replaces one part (scope "camera" or "ai") of a
// device's or channel's rule; Part nil removes that part.
type AlertRuleSetParams struct {
	DeviceID string       `json:"deviceId"`
	Channel  int          `json:"channel"`
	Scope    string       `json:"scope"`
	Part     *alerts.Part `json:"part"`
}

type AlertsRecentParams struct {
	Limit int `json:"limit,omitempty"`
}

// AlertsRecentResult lists the latest checks, newest first.
type AlertsRecentResult struct {
	Items []notify.Check `json:"items"`
}
