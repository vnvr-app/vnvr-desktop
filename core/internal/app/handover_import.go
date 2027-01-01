package app

// What a handover package would change on this computer, and applying it.
//
// An imported camera is known by (installer key, project id, device id), kept
// in the handover.received setting with what the installer last sent. A
// package only ever changes or removes cameras recorded there for its own
// installer and project, so it cannot touch a camera it did not create. An
// update applies what the installer changed since last time; what the owner
// changed here (a name, an address, a password) is kept otherwise.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/installer/handover"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

const (
	settingReceived = "handover.received"
	// vaultBase keeps the login the installer last sent for a camera, to
	// tell a change by the installer from a change by the owner.
	vaultBase   = "handover/base/"
	auditImport = "handover.receive"
	maxChannels = 256
)

// Actions of a camera in a preview.
const (
	ItemAdd         = "add"
	ItemChange      = "change"
	ItemRemove      = "remove"
	ItemSame        = "same"
	ItemDuplicate   = "duplicate"   // already added by other means: left out unless chosen
	ItemReadd       = "readd"       // the owner removed it: left out unless chosen
	ItemUnsupported = "unsupported" // cannot be added on this computer
)

// Notes on a camera in a preview.
const (
	NoteNoPassword  = "no_password"  // no password to use; the owner types it
	NoteRTSPPort    = "rtsp_port"    // a non-standard RTSP port this computer cannot set
	NoteKeptByOwner = "kept_by_user" // something the owner changed here stays
)

// HandoverPreview is what the pending package would do. Passwords are never
// part of it.
type HandoverPreview struct {
	ImportID string `json:"importId"`
	// Plan identifies this list; apply refuses when it no longer holds.
	Plan      string             `json:"plan"`
	Installer handover.Installer `json:"installer"`
	// Fingerprint is the installer's; ReceiverFingerprint this code's.
	Fingerprint         string `json:"fingerprint"`
	ReceiverFingerprint string `json:"receiverFingerprint"`
	// Known: a package with this installer key was accepted before.
	// KeyChanged: this installer, or one of these sites, came with another
	// key before.
	Known      bool              `json:"known"`
	KeyChanged bool              `json:"keyChanged"`
	Projects   []HandoverProject `json:"projects"`
}

// HandoverProject is one site of the package.
type HandoverProject struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Address       string `json:"address,omitempty"`
	Revision      int    `json:"revision"`
	WarrantyUntil string `json:"warrantyUntil,omitempty"`
	// State is one of handover.StateNew, StateUpdate, StateOld,
	// StateOtherInstaller. An old one changes nothing.
	State string         `json:"state"`
	Items []HandoverItem `json:"items"`
}

// HandoverItem is one camera or recorder.
type HandoverItem struct {
	Key    string `json:"key"`
	Action string `json:"action"`
	Name   string `json:"name"`
	// Vendor and Link are as this computer would store them.
	Vendor   model.Vendor `json:"vendor,omitempty"`
	Link     model.Link   `json:"link,omitempty"`
	Address  string       `json:"address,omitempty"` // host:port, or the serial number
	User     string       `json:"user,omitempty"`
	Channels int          `json:"channels,omitempty"`
	// Changes of an update.
	Changes []HandoverChange `json:"changes,omitempty"`
	// Existing names the camera already here (duplicate).
	Existing string   `json:"existing,omitempty"`
	Notes    []string `json:"notes,omitempty"`
}

// HandoverChange is one field an update changes. A password has no values.
type HandoverChange struct {
	Field string `json:"field"` // "name", "address", "user", "password", "channel"
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
}

// HandoverApplyParams accept the pending package.
type HandoverApplyParams struct {
	ImportID string `json:"importId"`
	Plan     string `json:"plan"`
	// Include are keys of duplicate or readd items to add anyway.
	Include []string `json:"include,omitempty"`
}

// HandoverApplyResult counts what was done.
type HandoverApplyResult struct {
	Added   int `json:"added"`
	Changed int `json:"changed"`
	Removed int `json:"removed"`
	// NeedPassword names the cameras whose password the owner must enter.
	NeedPassword []string `json:"needPassword"`
}

type pendingImport struct {
	id, nonce    string
	payload      *handover.Payload
	installerKey string
	fingerprint  string
	receiver     string
}

var (
	errImportChanged  = rpc.NewError(rpc.CodeInvalid, "The list changed. Check it again, then accept.")
	errAwaitsPassword = rpc.NewError(rpc.CodeDeviceAuth, "Enter the password of this device first (Edit device)")
)

// ---- what this computer received before ----

type receivedIndex struct {
	Sites []*receivedSite `json:"sites"`
}

type receivedSite struct {
	InstallerKey string `json:"installerKey"`
	ProjectID    string `json:"projectId"`
	Revision     int    `json:"revision"`
	Name         string `json:"name"`
	Address      string `json:"address,omitempty"`
	Installer    string `json:"installer"`
	Phone        string `json:"phone,omitempty"`
	Warranty     string `json:"warrantyUntil,omitempty"`
	GroupID      string `json:"groupId,omitempty"`
	At           int64  `json:"at"` // unix seconds
	// Devices by the installer's device id.
	Devices map[string]*receivedDevice `json:"devices"`
}

type receivedDevice struct {
	DeviceID string `json:"deviceId"`
	// What the installer last sent (the login is in the vault).
	Name     string         `json:"name"`
	Link     model.Link     `json:"link,omitempty"`
	Serial   string         `json:"serial,omitempty"`
	Host     string         `json:"host,omitempty"`
	Port     int            `json:"port,omitempty"`
	RTSPPort int            `json:"rtspPort,omitempty"`
	Channels map[int]string `json:"channels,omitempty"`
}

func (x *receivedIndex) site(installerKey, projectID string) *receivedSite {
	for _, s := range x.Sites {
		if s.InstallerKey == installerKey && s.ProjectID == projectID {
			return s
		}
	}
	return nil
}

func (a *App) loadReceived(ctx context.Context) (*receivedIndex, error) {
	v, err := a.d.Store.GetSetting(ctx, settingReceived)
	if errors.Is(err, store.ErrNotFound) || (err == nil && v == "") {
		return &receivedIndex{}, nil
	}
	if err != nil {
		return nil, err
	}
	var x receivedIndex
	// An index that cannot be read is never written over.
	if err := json.Unmarshal([]byte(v), &x); err != nil {
		return nil, errors.New("handover: the record of received packages is damaged")
	}
	return &x, nil
}

func (a *App) saveReceived(ctx context.Context, x *receivedIndex) error {
	b, err := json.Marshal(x)
	if err != nil {
		return err
	}
	return a.d.Store.SetSetting(ctx, settingReceived, string(b))
}

// awaitsPassword: an imported camera that came without a password and has not
// been given one. Trying it anyway would lock the account after a few tries.
func (a *App) awaitsPassword(ctx context.Context, id string, c model.Credentials) bool {
	if c.Password != "" || c.Username == "" {
		return false
	}
	x, err := a.loadReceived(ctx)
	if err != nil {
		return false
	}
	for _, s := range x.Sites {
		for _, d := range s.Devices {
			if d.DeviceID == id {
				return true
			}
		}
	}
	return false
}

// ---- the package's devices, checked ----

// incoming is a device of a package as this computer would store it.
type incoming struct {
	dev      model.Device
	creds    model.Credentials
	channels map[int]string // names, as the installer had them
	rtspPort int
	ok       bool
}

// vendorNames are the vendors a package may name.
var vendorNames = map[string]model.Vendor{
	"hikvision": model.VendorHikvision, "dahua": model.VendorDahua,
	"onvif": model.VendorONVIF, "xmeye": model.VendorONVIF,
}

func (a *App) incomingDevice(p handover.Device) incoming {
	in := incoming{
		dev:      model.Device{Name: handover.CleanText(p.Name, 100)},
		creds:    model.Credentials{Username: p.User, Password: p.Password},
		channels: map[int]string{},
	}
	for _, c := range p.Channels {
		if c.N >= 1 && c.N <= maxChannels {
			in.channels[c.N] = handover.CleanText(c.Name, 100)
		}
	}
	vendor, known := vendorNames[strings.ToLower(p.Vendor)]
	in.dev.Info.Vendor = vendor
	serial := handover.CleanText(p.Serial, 64)
	switch p.Link {
	case "p2p":
		prov, ok := a.d.Links.Get(model.LinkDahuaP2P)
		if !ok {
			return in
		}
		s, err := prov.Normalize(p.Serial)
		if err != nil {
			return in
		}
		in.dev.Link, in.dev.CloudSerial, in.dev.Info.Vendor = model.LinkDahuaP2P, s, prov.Vendor()
		known = true
	default:
		if p.Host == nil {
			return in
		}
		h := strings.TrimSpace(*p.Host)
		if !handover.ValidHost(h) || strings.EqualFold(strings.TrimSuffix(h, "."), "localhost") {
			return in
		}
		// Never this computer itself.
		if ip := net.ParseIP(h); ip != nil && (ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast()) {
			return in
		}
		in.dev.Host, in.dev.Port = h, 80
		if p.Port != nil && *p.Port > 0 {
			in.dev.Port = *p.Port
		}
		in.dev.Info.Serial = serial
	}
	if p.RTSPPort != nil {
		in.rtspPort = *p.RTSPPort
	}
	if in.dev.Name == "" {
		in.dev.Name = in.dev.Host
		if in.dev.Name == "" {
			in.dev.Name = maskSerial(in.dev.CloudSerial)
		}
	}
	in.ok = known && len(p.User) <= 128 && len(p.Password) <= 256
	return in
}

// otherRTSP: an RTSP port this computer cannot be told to use.
func otherRTSP(port int) bool { return port != 0 && port != 554 }

func address(d model.Device) string {
	if d.Link != model.LinkDirect {
		return d.CloudSerial
	}
	return net.JoinHostPort(d.Host, strconv.Itoa(d.Port))
}

func channelCount(channels map[int]string) int {
	n := 1
	for i := range channels {
		n = max(n, i)
	}
	return n
}

// ---- the plan ----

type planItem struct {
	view HandoverItem
	in   incoming
	// cur is the camera as it is here, next as the update leaves it.
	cur, next           *model.Device
	curCreds, nextCreds model.Credentials
	remote              string // the installer's device id
}

type planProject struct {
	view  HandoverProject
	pkg   *handover.Project
	items []*planItem
}

type importPlan struct {
	projects []*planProject
	preview  HandoverPreview
}

func (a *App) buildPlan(ctx context.Context, imp *pendingImport) (*importPlan, *receivedIndex, error) {
	idx, err := a.loadReceived(ctx)
	if err != nil {
		return nil, nil, err
	}
	list, err := a.d.Store.ListDevices(ctx)
	if err != nil {
		return nil, nil, err
	}
	byID := map[string]model.Device{}
	for _, d := range list {
		byID[d.ID] = d
	}
	var known []handover.Known
	for _, s := range idx.Sites {
		known = append(known, handover.Known{ProjectID: s.ProjectID, InstallerKey: s.InstallerKey, Revision: s.Revision})
	}
	states := handover.Compare(known, imp.installerKey, imp.payload)

	p := &importPlan{preview: HandoverPreview{
		ImportID: imp.id, Fingerprint: imp.fingerprint, ReceiverFingerprint: imp.receiver,
		Installer: handover.Installer{
			Name: handover.CleanText(imp.payload.Installer.Name, 64), Phone: handover.CleanText(imp.payload.Installer.Phone, 32),
			KeepsPassword: imp.payload.Installer.KeepsPassword,
		},
		Projects: []HandoverProject{},
	}}
	for _, s := range idx.Sites {
		switch {
		case s.InstallerKey == imp.installerKey:
			p.preview.Known = true
		case s.Installer == p.preview.Installer.Name:
			p.preview.KeyChanged = true
		}
	}

	// Cameras a removal takes away do not count as duplicates: a broken one
	// is often replaced at the same address.
	leaving := map[string]bool{}
	for i := range imp.payload.Projects {
		pr := &imp.payload.Projects[i]
		if site := idx.site(imp.installerKey, pr.ID); site != nil && states[i].State == handover.StateUpdate {
			for _, id := range pr.Removed {
				if d := site.Devices[id]; d != nil && !slices.ContainsFunc(pr.Devices, func(x handover.Device) bool { return x.ID == id }) {
					leaving[d.DeviceID] = true
				}
			}
		}
	}
	here := slices.DeleteFunc(slices.Clone(list), func(d model.Device) bool { return leaving[d.ID] })

	for i := range imp.payload.Projects {
		pr := &imp.payload.Projects[i]
		name := handover.CleanText(pr.Name, 100)
		if name == "" {
			name = p.preview.Installer.Name
		}
		pp := &planProject{pkg: pr, view: HandoverProject{
			ID: pr.ID, Name: name, Address: handover.CleanText(pr.Address, 200), Revision: pr.Revision,
			WarrantyUntil: handover.CleanText(pr.WarrantyUntil, 10), State: states[i].State, Items: []HandoverItem{},
		}}
		p.projects = append(p.projects, pp)
		if pp.view.State == handover.StateOtherInstaller {
			p.preview.KeyChanged = true
		}
		if pp.view.State == handover.StateOld {
			p.preview.Projects = append(p.preview.Projects, pp.view)
			continue
		}
		site := idx.site(imp.installerKey, pr.ID)
		for n, pd := range pr.Devices {
			it := &planItem{in: a.incomingDevice(pd), remote: pd.ID}
			it.view = HandoverItem{
				Key: strconv.Itoa(i) + "/" + strconv.Itoa(n), Name: it.in.dev.Name,
				Vendor: it.in.dev.Info.Vendor, Link: it.in.dev.Link,
				User: handover.CleanText(it.in.creds.Username, 128), Channels: channelCount(it.in.channels),
			}
			var was *receivedDevice
			if site != nil {
				was = site.Devices[pd.ID]
			}
			cur, exists := model.Device{}, false
			if was != nil {
				cur, exists = byID[was.DeviceID]
			}
			switch {
			case !it.in.ok:
				it.view.Action = ItemUnsupported
			case exists:
				if err := a.planChange(it, cur, was); err != nil {
					return nil, nil, err
				}
			default:
				it.view.Address = address(it.in.dev)
				it.view.Action = ItemAdd
				if was != nil {
					it.view.Action = ItemReadd
				}
				for _, d := range here {
					if duplicateOf(it.in.dev, []model.Device{d}) {
						it.view.Action, it.view.Existing = ItemDuplicate, d.Name
						break
					}
				}
				if it.in.creds.Password == "" {
					it.view.Notes = append(it.view.Notes, NoteNoPassword)
				}
				if otherRTSP(it.in.rtspPort) {
					it.view.Notes = append(it.view.Notes, NoteRTSPPort)
				}
				if it.view.Action == ItemAdd {
					here = append(here, it.in.dev)
				}
			}
			pp.items = append(pp.items, it)
		}
		if site != nil {
			for n, id := range pr.Removed {
				was := site.Devices[id]
				if was == nil || slices.ContainsFunc(pr.Devices, func(x handover.Device) bool { return x.ID == id }) {
					continue
				}
				cur, ok := byID[was.DeviceID]
				if !ok {
					continue
				}
				pp.items = append(pp.items, &planItem{remote: id, cur: &cur, view: HandoverItem{
					Key: strconv.Itoa(i) + "/r" + strconv.Itoa(n), Action: ItemRemove, Name: cur.Name,
					Vendor: cur.Info.Vendor, Link: cur.Link, Address: address(cur),
					Channels: max(len(cur.Channels), 1),
				}})
			}
		}
		for _, it := range pp.items {
			pp.view.Items = append(pp.view.Items, it.view)
		}
		p.preview.Projects = append(p.preview.Projects, pp.view)
	}
	b, err := json.Marshal(p.preview)
	if err != nil {
		return nil, nil, err
	}
	sum := sha256.Sum256(b)
	p.preview.Plan = hex.EncodeToString(sum[:16])
	return p, idx, nil
}

// planChange compares three things: what is here, what the installer sent
// last time and what they send now. Only what the installer changed applies.
func (a *App) planChange(it *planItem, cur model.Device, was *receivedDevice) error {
	curCreds, err := a.creds(cur.ID)
	if err != nil && !errors.Is(mapErr(err), errCredsNotFound) {
		return err
	}
	baseCreds := curCreds
	if b, err := a.d.Vault.Get(vaultBase + cur.ID); err == nil {
		var s secret
		if json.Unmarshal(b, &s) == nil {
			baseCreds = model.Credentials{Username: s.Username, Password: s.Password}
		}
	}
	next := cur
	next.Channels = slices.Clone(cur.Channels)
	nc := curCreds
	v := &it.view
	in := it.in
	kept := false

	if in.dev.Name != was.Name && in.dev.Name != cur.Name {
		if cur.Name == was.Name {
			v.Changes = append(v.Changes, HandoverChange{Field: "name", From: cur.Name, To: in.dev.Name})
			next.Name = in.dev.Name
		} else {
			kept = true
		}
	} else if cur.Name != in.dev.Name {
		kept = true
	}

	sent := model.Device{Link: in.dev.Link, CloudSerial: in.dev.CloudSerial, Host: in.dev.Host, Port: in.dev.Port}
	before := model.Device{Link: was.Link, CloudSerial: was.Serial, Host: was.Host, Port: was.Port}
	moved := false
	if (sent.Link != before.Link || address(sent) != address(before)) && (sent.Link != cur.Link || address(sent) != address(cur)) {
		moved = true
		v.Changes = append(v.Changes, HandoverChange{Field: "address", From: address(cur), To: address(sent)})
		next.Link, next.CloudSerial, next.Host, next.Port = sent.Link, sent.CloudSerial, sent.Host, sent.Port
		if in.dev.Info.Vendor != "" {
			next.Info.Vendor = in.dev.Info.Vendor
		}
	}

	// A password saved here is never sent to another address or account on
	// the package's word: when either changes, the login is the package's,
	// and without a password there the owner types it.
	rtspMoved := in.rtspPort != was.RTSPPort
	newUser := in.creds.Username != baseCreds.Username && in.creds.Username != curCreds.Username
	switch pw := in.creds.Password; {
	case moved || newUser || rtspMoved:
		nc = in.creds
		if !moved {
			nc.VideoKey = curCreds.VideoKey // typed here, for this device
		}
	case pw != "" && pw != baseCreds.Password:
		nc.Password = pw
	}
	if nc.Username != curCreds.Username {
		v.Changes = append(v.Changes, HandoverChange{Field: "user", From: curCreds.Username, To: handover.CleanText(nc.Username, 128)})
	}
	if nc.Password != curCreds.Password && nc.Password != "" {
		v.Changes = append(v.Changes, HandoverChange{Field: "password"})
	}
	if rtspMoved && !moved && nc != curCreds && otherRTSP(in.rtspPort) {
		v.Notes = append(v.Notes, NoteRTSPPort)
	}

	if len(next.Channels) > 1 {
		for i := range next.Channels {
			c := &next.Channels[i]
			name, old := in.channels[c.Index], was.Channels[c.Index]
			if name != "" && name != old && name != c.Name && (old == "" || c.Name == old) {
				v.Changes = append(v.Changes, HandoverChange{Field: "channel", From: c.Name, To: name})
				c.Name = name
			}
		}
	}
	soloName(&next)

	if otherRTSP(in.rtspPort) && moved {
		v.Notes = append(v.Notes, NoteRTSPPort)
	}
	if nc.Password == "" && nc.Username != "" {
		v.Notes = append(v.Notes, NoteNoPassword)
	}
	if kept {
		v.Notes = append(v.Notes, NoteKeptByOwner)
	}
	v.Name, v.Vendor, v.Link, v.Address, v.User = cur.Name, next.Info.Vendor, next.Link, address(next), handover.CleanText(nc.Username, 128)
	v.Channels = max(len(next.Channels), 1)
	v.Action = ItemSame
	if len(v.Changes) > 0 {
		v.Action = ItemChange
	}
	it.cur, it.next, it.curCreds, it.nextCreds = &cur, &next, curCreds, nc
	return nil
}

func (a *App) preview(ctx context.Context, imp *pendingImport) (*HandoverPreview, error) {
	p, _, err := a.buildPlan(ctx, imp)
	if err != nil {
		return nil, err
	}
	return &p.preview, nil
}

// ---- applying ----

func (a *App) receiveApply(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p HandoverApplyParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	a.recv.apply.Lock()
	defer a.recv.apply.Unlock()
	imp := a.pendingImport()
	if imp == nil || imp.id != p.ImportID {
		return nil, errNoPackage
	}
	res, probe, err := a.applyImport(ctx, imp, p)
	if err != nil {
		return nil, err
	}
	a.finishImport(imp)
	a.audit(ctx, x, auditImport, handover.CleanText(imp.payload.Installer.Name, 64), map[string]any{
		"fingerprint": imp.fingerprint, "added": res.Added, "changed": res.Changed, "removed": res.Removed,
	})
	a.log.Info("handover: accepted", "added", res.Added, "changed", res.Changed, "removed", res.Removed)
	a.probeImported(probe)
	return res, nil
}

// applyImport stores what the plan says. The record of what came from where
// is written after every camera, so a failure in the middle leaves nothing
// that a second try would add twice.
func (a *App) applyImport(ctx context.Context, imp *pendingImport, p HandoverApplyParams) (*HandoverApplyResult, []string, error) {
	a.addMu.Lock() // duplicates are checked against the stored list
	defer a.addMu.Unlock()
	plan, idx, err := a.buildPlan(ctx, imp)
	if err != nil {
		return nil, nil, err
	}
	if plan.preview.Plan != p.Plan {
		return nil, nil, errImportChanged
	}
	res := &HandoverApplyResult{NeedPassword: []string{}}
	var probe []string
	defer a.notify(rpc.NotifyDevicesChanged, nil)

	// Removals first: a replacement may take the address over.
	for _, pp := range plan.projects {
		for _, it := range pp.items {
			if it.view.Action != ItemRemove {
				continue
			}
			if err := a.removeDevice(ctx, it.cur.ID); err != nil {
				return nil, nil, err
			}
			delete(idx.site(imp.installerKey, pp.pkg.ID).Devices, it.remote)
			res.Removed++
			if err := a.saveReceived(ctx, idx); err != nil {
				return nil, nil, err
			}
		}
	}

	for _, pp := range plan.projects {
		if pp.view.State == handover.StateOld {
			continue
		}
		site := idx.site(imp.installerKey, pp.pkg.ID)
		if site == nil {
			site = &receivedSite{InstallerKey: imp.installerKey, ProjectID: pp.pkg.ID}
			idx.Sites = append(idx.Sites, site)
		}
		if site.Devices == nil {
			site.Devices = map[string]*receivedDevice{}
		}
		site.Name, site.Address, site.Warranty = pp.view.Name, pp.view.Address, pp.view.WarrantyUntil
		site.Installer, site.Phone = plan.preview.Installer.Name, plan.preview.Installer.Phone

		for _, it := range pp.items {
			switch {
			case it.view.Action == ItemAdd || (it.view.Action == ItemDuplicate || it.view.Action == ItemReadd) && slices.Contains(p.Include, it.view.Key):
				d, err := a.addImported(ctx, site, it)
				if err != nil {
					return nil, nil, err
				}
				res.Added++
				if it.in.creds.Password == "" && it.in.creds.Username != "" {
					res.NeedPassword = append(res.NeedPassword, d.Name)
				} else {
					probe = append(probe, d.ID)
				}
				site.Devices[it.remote] = &receivedDevice{DeviceID: d.ID}
				if err := a.remember(site.Devices[it.remote], it.in); err != nil {
					return nil, nil, err
				}
			case it.view.Action == ItemChange || it.view.Action == ItemSame:
				if it.view.Action == ItemChange {
					reconnect, err := a.changeImported(ctx, it)
					if err != nil {
						return nil, nil, err
					}
					res.Changed++
					if reconnect && it.nextCreds.Password != "" {
						probe = append(probe, it.next.ID)
					}
				}
				if it.nextCreds.Password == "" && it.nextCreds.Username != "" {
					res.NeedPassword = append(res.NeedPassword, it.next.Name)
				}
				if err := a.remember(site.Devices[it.remote], it.in); err != nil {
					return nil, nil, err
				}
			default:
				continue
			}
			if err := a.saveReceived(ctx, idx); err != nil {
				return nil, nil, err
			}
		}
		site.Revision, site.At = pp.pkg.Revision, a.now().Unix()
		if err := a.saveReceived(ctx, idx); err != nil {
			return nil, nil, err
		}
	}
	return res, probe, nil
}

// remember keeps what the installer sent, to compare the next update with.
// A package without passwords keeps the last one sent.
func (a *App) remember(r *receivedDevice, in incoming) error {
	r.Name, r.Link, r.Serial, r.Host, r.Port = in.dev.Name, in.dev.Link, in.dev.CloudSerial, in.dev.Host, in.dev.Port
	r.RTSPPort = in.rtspPort
	r.Channels = in.channels
	s := secret{Username: in.creds.Username, Password: in.creds.Password}
	if s.Password == "" {
		if b, err := a.d.Vault.Get(vaultBase + r.DeviceID); err == nil {
			var old secret
			if json.Unmarshal(b, &old) == nil {
				s.Password = old.Password
			}
		}
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return a.d.Vault.Put(vaultBase+r.DeviceID, b)
}

// addImported stores a new camera without contacting it: it may be out of
// reach from here, and the owner already confirmed it. A single camera joins
// the group of its site. Call with addMu held.
func (a *App) addImported(ctx context.Context, site *receivedSite, it *planItem) (*model.Device, error) {
	d := it.in.dev
	n := channelCount(it.in.channels)
	d.Info.ChannelCount = n
	d.Channels = defaultChannels(n)
	for i := range d.Channels {
		if name := it.in.channels[d.Channels[i].Index]; name != "" {
			d.Channels[i].Name = name
		}
	}
	if n == 1 {
		id, err := a.siteGroup(ctx, site)
		if err != nil {
			return nil, err
		}
		d.GroupID = id
	}
	soloName(&d)
	var err error
	for {
		if d.ID, err = newID(); err != nil {
			return nil, err
		}
		if _, err := a.d.Store.GetDevice(ctx, d.ID); errors.Is(err, store.ErrNotFound) {
			break
		} else if err != nil {
			return nil, err
		}
	}
	if err := a.putCreds(d.ID, it.in.creds); err != nil {
		return nil, err
	}
	if err := a.d.Store.PutDevice(ctx, d); err != nil {
		_ = a.d.Vault.Delete(vaultKey(d.ID))
		return nil, err
	}
	if it.in.creds.Password != "" || it.in.creds.Username == "" {
		a.startEvents(&d)
	}
	return &d, nil
}

// siteGroup returns the camera group of a site, making it the first time. A
// group the owner removed is not made again.
func (a *App) siteGroup(ctx context.Context, site *receivedSite) (string, error) {
	gs, err := a.groupStore()
	if err != nil {
		return "", nil // a store without groups
	}
	if site.GroupID != "" {
		if _, err := gs.GetGroup(ctx, site.GroupID); errors.Is(err, store.ErrNotFound) {
			return "", nil
		} else if err != nil {
			return "", err
		}
		return site.GroupID, nil
	}
	g := model.Group{Name: site.Name}
	for {
		if g.ID, err = newID(); err != nil {
			return "", err
		}
		if _, err := gs.GetGroup(ctx, g.ID); errors.Is(err, store.ErrNotFound) {
			break
		} else if err != nil {
			return "", err
		}
	}
	if err := gs.PutGroup(ctx, g); err != nil {
		return "", err
	}
	site.GroupID = g.ID
	return g.ID, nil
}

// changeImported stores an update of a camera that came from this installer
// and project. reconnect says its address or login changed.
func (a *App) changeImported(ctx context.Context, it *planItem) (reconnect bool, err error) {
	d := *it.next
	moved := d.Link != it.cur.Link || address(d) != address(*it.cur)
	reconnect = moved || it.nextCreds != it.curCreds
	if reconnect {
		a.closeDeviceStreams(d.ID, "Device changed")
		a.stopEvents(d.ID)
		if it.cur.Link != model.LinkDirect {
			if prov, ok := a.d.Links.Get(it.cur.Link); ok {
				prov.Forget(it.cur.CloudSerial)
			}
		}
		if err := a.putCreds(d.ID, it.nextCreds); err != nil {
			return false, err
		}
	}
	if err := a.d.Store.PutDevice(ctx, d); err != nil {
		return false, err
	}
	if reconnect && (it.nextCreds.Password != "" || it.nextCreds.Username == "") {
		a.startEvents(&d)
	}
	return reconnect, nil
}

// probeImported asks each new or moved camera what it is, in the background,
// once: the import itself never depends on reaching them.
func (a *App) probeImported(ids []string) {
	if len(ids) == 0 {
		return
	}
	a.recv.probes.Add(1)
	go func() {
		defer a.recv.probes.Done()
		for _, id := range ids {
			if a.recv.ctx.Err() != nil {
				return
			}
			a.probeOne(a.recv.ctx, id)
		}
	}()
}

func (a *App) probeOne(ctx context.Context, id string) {
	d, err := a.d.Store.GetDevice(ctx, id)
	if err != nil {
		return
	}
	creds, err := a.creds(id)
	if err != nil {
		return
	}
	// As devices.add: some firmwares turn their own API off and keep ONVIF.
	candidates := []model.Vendor{d.Info.Vendor}
	if v := d.Info.Vendor; d.Link == model.LinkDirect && (v == model.VendorHikvision || v == model.VendorDahua) {
		candidates = append(candidates, model.VendorONVIF)
	}
	t := a.target(d, creds)
	for _, v := range candidates {
		drv, ok := a.d.Drivers.Get(v)
		if !ok {
			continue
		}
		pctx, cancel := context.WithTimeout(ctx, a.probeTimeout(d))
		info, err := drv.Probe(pctx, t)
		var channels []model.Channel
		if err == nil {
			channels, err = drv.Channels(pctx, t)
			if errors.Is(err, drivers.ErrUnsupported) {
				channels, err = defaultChannels(info.ChannelCount), nil
			}
		}
		cancel()
		if err != nil {
			// One refused login settles it: more would lock the account.
			if errors.Is(err, drivers.ErrAuth) || errors.Is(err, drivers.ErrLocked) || ctx.Err() != nil {
				return
			}
			continue
		}
		a.addMu.Lock()
		defer a.addMu.Unlock()
		cur, err := a.d.Store.GetDevice(ctx, id)
		if err != nil || cur.Link != d.Link || address(*cur) != address(*d) {
			return
		}
		changedVendor := cur.Info.Vendor != v
		info.Vendor = v
		if info.Serial == "" {
			info.Serial = cur.Info.Serial
		}
		takeChannels(cur, *info, channels)
		if len(cur.Channels) != 1 {
			cur.GroupID = ""
		}
		soloName(cur)
		if err := a.d.Store.PutDevice(ctx, *cur); err != nil {
			return
		}
		if changedVendor {
			a.stopEvents(id)
			a.startEvents(cur)
		}
		a.notify(rpc.NotifyDevicesChanged, nil)
		return
	}
}
