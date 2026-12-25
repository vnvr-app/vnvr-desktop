package app

// The installer's site book (customers, projects, devices) on the desktop: the
// same internal/installer service the phone uses, behind "site.*" methods.
// ("installer.*" is Hub installer mode, another thing.) All are for apps on
// this computer only: none is in proto.RemoteMethods. The store key stays in
// the vault and no answer carries a device password.

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/installer"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

const (
	sitePrefix   = "site."
	vaultSiteKey = "site/key"
)

// errSiteRetype refuses to move a stored password to another address or user.
var errSiteRetype = rpc.NewError(rpc.CodeInvalid, "Type the password again: the address or user name changed")

// siteBook opens the store on first use.
type siteBook struct {
	mu   sync.Mutex
	svc  installer.Service
	open bool
}

// sitePassthrough are the service methods the desktop offers as they are.
var sitePassthrough = []string{
	installer.MethodSnapshot,
	installer.MethodCustomerSave, installer.MethodCustomerDel,
	installer.MethodProjectSave, installer.MethodProjectDel, installer.MethodProjectActive,
	installer.MethodDeviceSave, installer.MethodDeviceDel, installer.MethodDeviceAssign,
	installer.MethodPriceSave, installer.MethodPriceDel,
	installer.MethodModelSave, installer.MethodModelDel,
	installer.MethodListSave, installer.MethodListDel,
	installer.MethodDocSave, installer.MethodDocList, installer.MethodDocDel,
	installer.MethodReadCode, installer.MethodBuild, installer.MethodDelivered,
}

func (a *App) registerSite(s *rpc.Server) {
	for _, m := range sitePassthrough {
		s.Handle(sitePrefix+m, a.local(func(_ context.Context, _ *rpc.Session, p json.RawMessage) (any, error) {
			return a.siteCall(m, p)
		}))
	}
	a.registerSiteDevices(s)
	a.registerSiteField(s)
	a.registerSiteHandover(s)
}

// siteCall runs one service method and removes passwords from the answer.
func (a *App) siteCall(method string, params json.RawMessage) (any, error) {
	if err := a.openSite(); err != nil {
		return nil, siteError(err)
	}
	if method == installer.MethodDeviceSave {
		var err error
		if params, err = a.keepSitePassword(params); err != nil {
			return nil, siteError(err)
		}
	}
	out, err := a.site.svc.Call(method, string(params))
	if err != nil {
		return nil, siteError(err)
	}
	var v any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		return nil, siteError(err)
	}
	redactPasswords(v)
	return v, nil
}

func (a *App) openSite() error {
	a.site.mu.Lock()
	defer a.site.mu.Unlock()
	if a.site.open {
		return nil
	}
	if a.d.SiteDir == "" {
		return installer.ErrNotOpen
	}
	key, err := a.d.Vault.Get(vaultSiteKey)
	if errors.Is(err, vault.ErrNotFound) {
		key = make([]byte, 32)
		rand.Read(key)
		err = a.d.Vault.Put(vaultSiteKey, key)
	}
	if err != nil {
		return err
	}
	p, err := json.Marshal(map[string]string{"dir": a.d.SiteDir, "key": proto.B64(key)})
	if err != nil {
		return err
	}
	if _, err := a.site.svc.Call(installer.MethodOpen, string(p)); err != nil {
		return err
	}
	a.site.open = true
	return nil
}

// keepSitePassword fills in the stored password when a saved device sends
// none, since the UI never has it. "clearPassword": true removes it.
func (a *App) keepSitePassword(params json.RawMessage) (json.RawMessage, error) {
	var d map[string]any
	if json.Unmarshal(params, &d) != nil || d == nil {
		return params, nil // the service reports it
	}
	clearIt := d["clearPassword"] == true
	delete(d, "clearPassword")
	delete(d, "hasPassword")
	// Read the device as the service will: Go matches keys in any case, so
	// "Host" must count as much as "host".
	var next installer.Device
	b, err := json.Marshal(d)
	if err != nil || json.Unmarshal(b, &next) != nil {
		return params, nil // the service reports it
	}
	if next.Password == "" && next.ID != "" && !clearIt {
		out, err := a.site.svc.Call(installer.MethodSnapshot, "")
		if err != nil {
			return nil, err
		}
		var snap struct {
			Devices []installer.Device `json:"devices"`
		}
		if err := json.Unmarshal([]byte(out), &snap); err != nil {
			return nil, err
		}
		for _, old := range snap.Devices {
			if old.ID != next.ID || old.Password == "" {
				continue
			}
			// A stored password goes only where it already went.
			if siteLogin(old) != siteLogin(next) {
				return nil, errSiteRetype
			}
			for k := range d {
				if strings.EqualFold(k, "password") {
					delete(d, k)
				}
			}
			d["password"] = old.Password
		}
	}
	return json.Marshal(d)
}

// siteLogin is where a device's password is sent, and for whom.
func siteLogin(d installer.Device) string {
	port := d.Port
	if d.Link == "address" && port == 0 {
		port = 80
	}
	serial := strings.ToUpper(strings.Join(strings.Fields(d.Serial), ""))
	return strings.Join([]string{d.Link, strings.ToLower(strings.TrimSpace(d.Host)), strconv.Itoa(port), strconv.Itoa(d.RTSPPort), serial, d.User}, "\x00")
}

// redactPasswords replaces every "password" in v with "hasPassword".
func redactPasswords(v any) {
	switch v := v.(type) {
	case map[string]any:
		if pw, ok := v["password"]; ok {
			delete(v, "password")
			v["hasPassword"] = pw != ""
		}
		for _, c := range v {
			redactPasswords(c)
		}
	case []any:
		for _, c := range v {
			redactPasswords(c)
		}
	}
}

// siteError keeps the service's message, which is an English key the UI
// translates and never holds a parameter value.
func siteError(err error) error {
	if errors.Is(err, errSiteRetype) {
		return errSiteRetype
	}
	code := rpc.CodeInternal
	if errors.Is(err, installer.ErrInvalid) {
		code = rpc.CodeInvalid
	}
	return rpc.NewError(code, err.Error())
}
