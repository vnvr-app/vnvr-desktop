package app

import (
	"context"
	"encoding/json"

	"github.com/vnvr-app/vnvr-desktop/core/internal/installer"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

var (
	errSiteAddNoPassword = rpc.NewError(rpc.CodeInvalid, "Save the password of this device first")
	errSiteKind          = rpc.NewError(rpc.CodeUnsupported, "This kind of device cannot be added to this computer")
)

// registerSiteDevices adds the site.* methods of this area.
func (a *App) registerSiteDevices(s *rpc.Server) {
	s.Handle(sitePrefix+"device.addToComputer", a.local(a.siteAddToComputer))
}

// siteAddToComputer adds a device of the site book to this computer's own
// device list, as devices.add would. The login goes from the store to the
// vault inside the core; the caller only names the device.
func (a *App) siteAddToComputer(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p struct {
		ID string `json:"id"`
	}
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	d, err := a.siteDevice(p.ID)
	if err != nil {
		return nil, err
	}
	params, err := siteAddParams(d)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	// The registered handler, so that the audit log records the new device.
	add := a.srv.Handler(rpc.MethodDevicesAdd)
	if add == nil {
		add = a.devicesAdd
	}
	return add(ctx, x, b)
}

func siteAddParams(d installer.Device) (rpc.DevicesAddParams, error) {
	p := rpc.DevicesAddParams{Name: d.Name, Username: d.User, Password: d.Password}
	if d.Password == "" {
		// Signing in with none would count against the device's lock.
		return p, errSiteAddNoPassword
	}
	switch {
	case d.Link == "p2p" && d.Vendor == string(model.VendorDahua):
		p.Link, p.Serial, p.Vendor = model.LinkDahuaP2P, d.Serial, model.VendorDahua
	case d.Link == "address" && (d.Vendor == string(model.VendorHikvision) || d.Vendor == string(model.VendorDahua) || d.Vendor == string(model.VendorONVIF)):
		p.Host, p.Port, p.Vendor = d.Host, d.Port, model.Vendor(d.Vendor)
	default:
		return p, errSiteKind
	}
	return p, nil
}
