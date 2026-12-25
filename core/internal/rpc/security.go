package rpc

import (
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Device security health check. Local only: none of
// these is in the remote ACL (hub/proto.RemoteMethods).
const (
	MethodSecurityReport = "security.report"
	MethodSecurityAudit  = "security.audit"
	MethodSecurityFix    = "security.fix"
	MethodSecurityAck    = "security.ack"

	// NotifySecurityChanged is sent after any check with the new results.
	NotifySecurityChanged = "security.changed"
	// NotifySecurityAlert is sent when the daily check finds a new warn or
	// critical finding.
	NotifySecurityAlert = "security.alert"
)

// SecurityParams picks one device; empty means every device.
type SecurityParams struct {
	DeviceID string `json:"deviceId,omitempty"`
}

// SecurityResult is the last check of the devices asked for.
type SecurityResult struct {
	Devices []model.DeviceSecurity `json:"devices"`
	// LastRunAt is when every device was last checked (zero: never).
	LastRunAt *time.Time `json:"lastRunAt,omitempty"`
	// NextRunAt is when the daily check runs next.
	NextRunAt *time.Time `json:"nextRunAt,omitempty"`
}

type SecurityFixParams struct {
	DeviceID string               `json:"deviceId"`
	Action   model.SecurityAction `json:"action"`
}

type SecurityAckParams struct {
	DeviceID  string `json:"deviceId"`
	FindingID string `json:"findingId"`
	// Ack true: "Keep as is". False takes it back.
	Ack bool `json:"ack"`
}

// SecurityDeviceResult is the check of one device after a fix or ack.
type SecurityDeviceResult struct {
	Device model.DeviceSecurity `json:"device"`
}

// SecurityAlert is one new finding of the daily check.
type SecurityAlert struct {
	DeviceID   string                `json:"deviceId"`
	DeviceName string                `json:"deviceName"`
	Finding    model.SecurityFinding `json:"finding"`
}
