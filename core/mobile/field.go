package vnvrmobile

// The installer's checks in the field: "check before leaving" and the
// step-by-step camera diagnostics (Direct.Call, so vendor P2P works as it does
// for video), and ping and port tests (Installer). The checks themselves are
// internal/field, shared with the desktop; this file keeps the phone's JSON
// surface.

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/field"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

const (
	methodCheck    = "installer.check"
	methodDiagnose = "installer.diagnose"
	methodPing     = "net.ping"
	methodPorts    = "net.ports"
	methodAudit    = "installer.audit"
)

// Statuses of a diagnostics step.
const (
	stepOK   = field.StepOK
	stepWarn = field.StepWarn
	stepFail = field.StepFail
)

type (
	checkResult = field.CheckResult
	diagResult  = field.Diagnosis
)

type fieldParams struct {
	directInput
	// OffsetSec is the phone's UTC offset in seconds (east positive).
	OffsetSec int `json:"offsetSec"`
}

func (d *Direct) fieldDevice(raw json.RawMessage) (*fieldParams, *directDevice, error) {
	var p fieldParams
	if json.Unmarshal(raw, &p) != nil || p.OffsetSec < -12*3600 || p.OffsetSec > 14*3600 {
		return nil, nil, invalidf("parameters")
	}
	dd, err := normalize(&p.directInput)
	if err != nil {
		return nil, nil, err
	}
	return &p, dd, nil
}

func errorCodeOf(err error) string {
	if c := ErrorCode(err.Error()); c != "" {
		return c
	}
	return "failed"
}

// subject hands one device to the shared checks.
func (d *Direct) subject(dd *directDevice) field.Subject {
	return field.Subject{
		ByAddress: dd.dev.Link == model.LinkDirect,
		Host:      dd.dev.Host, Port: dd.dev.Port, RTSPPort: dd.rtspPort,
		Creds: dd.creds,
		Login: func() (*field.Session, string) {
			if err := d.probe(dd); err != nil {
				return nil, errorCodeOf(err)
			}
			return &field.Session{
				Info: dd.dev.Info, Channels: dd.dev.Channels, Driver: dd.drv,
				Target: func() (drivers.Target, string) {
					t, err := d.target(dd)
					if err != nil {
						return t, errorCodeOf(directErr(err))
					}
					return t, ""
				},
			}, ""
		},
	}
}

func (d *Direct) fieldCheck(raw json.RawMessage) (any, error) {
	p, dd, err := d.fieldDevice(raw)
	if err != nil {
		return nil, err
	}
	return field.Check(context.Background(), d.subject(dd), func() time.Time { return phoneNow(p.OffsetSec) }), nil
}

func (d *Direct) fieldDiagnose(raw json.RawMessage) (any, error) {
	p, dd, err := d.fieldDevice(raw)
	if err != nil {
		return nil, err
	}
	now := func() time.Time { return phoneNow(p.OffsetSec) }
	return field.Diagnose(context.Background(), d.subject(dd), now, toolLocalNets()), nil
}

// fieldAudit is the desktop's security check of one device. It changes nothing.
func (d *Direct) fieldAudit(raw json.RawMessage) (any, error) {
	_, dd, err := d.fieldDevice(raw)
	if err != nil {
		return nil, err
	}
	return field.Audit(context.Background(), d.subject(dd)), nil
}

// netTool runs net.ping and net.ports: {"host": "...", "ports": [..]}.
func netTool(method, paramsJSON string) (string, error) {
	var p struct {
		Host  string `json:"host"`
		Ports []int  `json:"ports"`
	}
	if json.Unmarshal([]byte(paramsJSON), &p) != nil {
		return "", invalidf("parameters")
	}
	var res any
	var err error
	switch method {
	case methodPing:
		res, err = field.PingHost(context.Background(), p.Host, p.Ports)
	default:
		var ports []field.PortResult
		ports, err = field.ScanHost(context.Background(), p.Host, p.Ports)
		res = struct {
			Ports []field.PortResult `json:"ports"`
		}{ports}
	}
	if err != nil {
		return "", netErr(err)
	}
	b, err := json.Marshal(res)
	return string(b), err
}

func netErr(err error) error {
	if errors.Is(err, field.ErrBadHost) {
		return invalidf("parameters")
	}
	return ErrUnreachable
}
