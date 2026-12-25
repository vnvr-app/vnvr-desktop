package fakes

import (
	"context"
	"sync"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// SecureDriver is a Driver that also reports security facts and records
// fixes instead of changing anything.
type SecureDriver struct {
	*Driver
	mu     sync.Mutex
	report drivers.SecurityReport
	fixes  []model.SecurityAction
}

// NewSecureDriver wraps d with a starting report.
func NewSecureDriver(d *Driver, r drivers.SecurityReport) *SecureDriver {
	return &SecureDriver{Driver: d, report: r}
}

// SetReport replaces what the next check reads.
func (d *SecureDriver) SetReport(r drivers.SecurityReport) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.report = r
}

// Security implements drivers.SecurityAuditor.
func (d *SecureDriver) Security(_ context.Context, t drivers.Target) (*drivers.SecurityReport, error) {
	if err := d.check(t); err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	r := d.report
	if r.P2P != nil {
		p := *r.P2P
		r.P2P = &p
	}
	if r.UPnP != nil {
		u := *r.UPnP
		u.Mappings = append([]drivers.PortMapping(nil), u.Mappings...)
		r.UPnP = &u
	}
	return &r, nil
}

// SecurityFix implements drivers.SecurityFixer on the fake state.
func (d *SecureDriver) SecurityFix(_ context.Context, t drivers.Target, a model.SecurityAction) error {
	if err := d.check(t); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	switch a {
	case model.ActionUPnPOff:
		if d.report.UPnP != nil {
			d.report.UPnP = &drivers.UPnPState{}
		}
	case model.ActionP2POff:
		if d.report.P2P != nil {
			p := *d.report.P2P
			p.Enabled = false
			d.report.P2P = &p
		}
	default:
		return drivers.ErrUnsupported
	}
	d.fixes = append(d.fixes, a)
	return nil
}

// Fixes lists the fixes applied so far.
func (d *SecureDriver) Fixes() []model.SecurityAction {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]model.SecurityAction(nil), d.fixes...)
}
