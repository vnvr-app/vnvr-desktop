package installer

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/installer/handover"
)

const (
	maxName   = 100
	maxText   = 2000
	maxPlan   = 512 << 10
	maxCached = 256 << 10
	maxSite   = 4 << 10
	maxImport = 10000
)

func (st *state) customer(id string) *Customer {
	for i := range st.Customers {
		if st.Customers[i].ID == id {
			return &st.Customers[i]
		}
	}
	return nil
}

func (st *state) project(id string) *Project {
	for i := range st.Projects {
		if st.Projects[i].ID == id {
			return &st.Projects[i]
		}
	}
	return nil
}

func (st *state) device(id string) *Device {
	for i := range st.Devices {
		if st.Devices[i].ID == id {
			return &st.Devices[i]
		}
	}
	return nil
}

func (st *state) record(projectID string) *record {
	if st.Records == nil {
		st.Records = map[string]*record{}
	}
	r := st.Records[projectID]
	if r == nil {
		r = &record{}
		st.Records[projectID] = r
	}
	return r
}

// ---- snapshot ----

type snapshot struct {
	Customers       []Customer  `json:"customers"`
	Projects        []Project   `json:"projects"`
	Devices         []Device    `json:"devices"`
	ActiveProjectID *string     `json:"activeProjectId"`
	Prices          []Price     `json:"prices"`
	Models          []Model     `json:"models"`
	Checklists      []Checklist `json:"checklists"`
}

func (s *Service) snapshot() snapshot {
	out := snapshot{
		Customers:  append([]Customer{}, s.state.Customers...),
		Projects:   []Project{},
		Devices:    append([]Device{}, s.state.Devices...),
		Prices:     append([]Price{}, s.state.Prices...),
		Models:     append([]Model{}, s.state.Models...),
		Checklists: append([]Checklist{}, s.state.Checklists...),
	}
	for _, p := range s.state.Projects {
		out.Projects = append(out.Projects, s.state.view(p))
	}
	if id := s.state.ActiveProject; id != "" {
		out.ActiveProjectID = &id
	}
	return out
}

// view fills the derived fields of a project.
func (st *state) view(p Project) Project {
	r := st.Records[p.ID]
	p.Dirty = r != nil && r.FirstDelivered != 0 && !maps.Equal(r.Delivered, st.deviceHashes(p.ID))
	p.Pending = nil
	if r != nil && r.Pending != nil {
		p.Pending = &PendingInfo{At: r.Pending.At, ReceiverName: r.Pending.ReceiverName, Devices: len(r.Pending.DeviceIDs)}
	}
	return p
}

// deviceHashes is what a delivered project is compared by: per device of the
// project, its address, ports, login and channel names.
func (st *state) deviceHashes(projectID string) map[string]string {
	out := map[string]string{}
	for _, d := range st.Devices {
		if d.ProjectID != projectID || d.RemovedAt != 0 || d.Mine || d.Vendor == vendorRTSP {
			continue
		}
		out[d.ID] = hashOf([]any{d.Link, d.Vendor, d.Serial, d.Host, httpPort(d), d.RTSPPort, d.User, d.Password, channels(d.Cached)})
	}
	return out
}

func hashOf(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return proto.B64(h[:])
}

// ---- customers ----

func (s *Service) saveCustomer(c Customer) (any, error) {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		return nil, invalid("A customer needs a name")
	}
	if tooLong(maxName, c.Name, c.Phone) || tooLong(maxText, c.Address, c.Note) {
		return nil, invalid("customer")
	}
	err := s.update(func(st *state) error {
		if c.ID == "" {
			c.ID, c.CreatedAt = newID(), s.now().UnixMilli()
			st.Customers = append(st.Customers, c)
			return nil
		}
		old := st.customer(c.ID)
		if old == nil {
			return ErrNotFound
		}
		c.CreatedAt = old.CreatedAt
		*old = c
		return nil
	})
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (s *Service) deleteCustomer(p idParams) (any, error) {
	return nil, s.update(func(st *state) error {
		if st.customer(p.ID) == nil {
			return ErrNotFound
		}
		if slices.ContainsFunc(st.Projects, func(pr Project) bool { return pr.CustomerID == p.ID }) {
			return invalid("The customer still has projects")
		}
		st.Customers = slices.DeleteFunc(st.Customers, func(c Customer) bool { return c.ID == p.ID })
		return nil
	})
}

// ---- projects ----

type saveProjectParams struct {
	Project
	// Pointer so that "not sent" differs from 0.
	WarrantyMonths *int `json:"warrantyMonths"`
}

const defaultWarrantyMonths = 12

func validStatus(s string) bool {
	switch s {
	case StatusQuote, StatusBooked, StatusDoing, StatusDone:
		return true
	}
	return false
}

func (s *Service) saveProject(in saveProjectParams) (any, error) {
	p := in.Project
	p.Pending = nil
	p.Name = strings.TrimSpace(p.Name)
	p.Plan, p.ScheduledAt = notNull(p.Plan), notNull(p.ScheduledAt)
	if p.Name == "" {
		return nil, invalid("A project needs a name")
	}
	err := s.update(func(st *state) error {
		if st.customer(p.CustomerID) == nil {
			return invalid("customer")
		}
		old := st.project(p.ID)
		if p.ID != "" && old == nil {
			return ErrNotFound
		}
		// What a caller leaves out keeps its value: status, warranty and plan.
		status, months := StatusDoing, defaultWarrantyMonths
		p.Revision, p.Dirty = 0, false
		if old != nil {
			status, months = old.Status, old.WarrantyMonths
			p.CreatedAt, p.Revision = old.CreatedAt, old.Revision
			if p.Plan == nil {
				p.Plan = old.Plan
			}
		} else {
			p.ID, p.CreatedAt = newID(), s.now().UnixMilli()
		}
		if p.Status == "" {
			p.Status = status
		}
		p.WarrantyMonths = months
		if in.WarrantyMonths != nil {
			p.WarrantyMonths = *in.WarrantyMonths
		}
		if tooLong(maxName, p.Name) || tooLong(maxText, p.Address) || len(p.HubID) > 64 ||
			!validStatus(p.Status) ||
			p.WarrantyMonths < 0 || p.WarrantyMonths > 240 || len(p.Plan) > maxPlan || len(p.ScheduledAt) > 64 {
			return invalid("project")
		}
		if old != nil {
			*old = p
		} else {
			st.Projects = append(st.Projects, p)
		}
		// One Hub belongs to one project.
		if p.HubID != "" {
			for i := range st.Projects {
				if st.Projects[i].ID != p.ID && st.Projects[i].HubID == p.HubID {
					st.Projects[i].HubID = ""
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.state.view(p), nil
}

// deleteProject returns its devices to unassigned, logins and all.
func (s *Service) deleteProject(p idParams) (any, error) {
	return nil, s.update(func(st *state) error {
		if st.project(p.ID) == nil {
			return ErrNotFound
		}
		st.Projects = slices.DeleteFunc(st.Projects, func(pr Project) bool { return pr.ID == p.ID })
		// What was already taken out goes with the project.
		st.Devices = slices.DeleteFunc(st.Devices, func(d Device) bool { return d.ProjectID == p.ID && d.RemovedAt != 0 })
		for i := range st.Devices {
			if st.Devices[i].ProjectID == p.ID {
				st.Devices[i].ProjectID = ""
			}
		}
		delete(st.Records, p.ID)
		st.Documents = slices.DeleteFunc(st.Documents, func(d Document) bool { return d.ProjectID == p.ID })
		st.Handovers = slices.DeleteFunc(st.Handovers, func(h Handover) bool { return h.ProjectID == p.ID })
		if st.ActiveProject == p.ID {
			st.ActiveProject = ""
		}
		return nil
	})
}

func (s *Service) setActive(p idParams) (any, error) {
	return nil, s.update(func(st *state) error {
		if p.ID != "" && st.project(p.ID) == nil {
			return ErrNotFound
		}
		st.ActiveProject = p.ID
		return nil
	})
}

// ---- devices ----

type saveDeviceParams struct {
	Device
	Force bool `json:"force,omitempty"`
}

type duplicate struct {
	ID        string  `json:"id"`
	ProjectID *string `json:"projectId"`
}

type saveDeviceResult struct {
	Device    Device     `json:"device"`
	Duplicate *duplicate `json:"duplicate,omitempty"`
}

func (s *Service) saveDevice(p saveDeviceParams) (any, error) {
	d := p.Device
	d.Name, d.Host = strings.TrimSpace(d.Name), strings.TrimSpace(d.Host)
	d.Serial = cleanSerial(d.Serial)
	d.Cached = notNull(d.Cached)
	d.Site = notNull(d.Site)
	if err := checkDevice(&d); err != nil {
		return nil, err
	}
	var dup *duplicate
	if old := s.state.device(d.ID); d.ID == "" || old == nil || identity(*old) != identity(d) {
		if other := s.state.duplicateOf(d); other != nil {
			dup = &duplicate{ID: other.ID}
			if other.ProjectID != "" {
				id := other.ProjectID
				dup.ProjectID = &id
			}
		}
	}
	// "duplicate" in the answer means nothing was saved.
	if dup != nil && !p.Force {
		return saveDeviceResult{Device: d, Duplicate: dup}, nil
	}
	err := s.update(func(st *state) error {
		if d.ProjectID != "" && st.project(d.ProjectID) == nil {
			return invalid("project")
		}
		if d.ID == "" {
			d.ID = newID()
		}
		old := st.device(d.ID)
		if old == nil {
			if d.AddedAt == 0 {
				d.AddedAt = s.now().UnixMilli()
			}
			st.Devices = append(st.Devices, d)
			return nil
		}
		if d.AddedAt == 0 {
			d.AddedAt = old.AddedAt
		}
		if d.Site == nil {
			d.Site = old.Site
		}
		if d.Cached == nil {
			d.Cached = old.Cached
		}
		*old = d
		return nil
	})
	if err != nil {
		return nil, err
	}
	return saveDeviceResult{Device: d}, nil
}

// vendorRTSP is a camera known only by its stream address. Handover packages
// cannot carry one: an app from before it existed refuses the whole package.
const vendorRTSP = "rtsp"

func checkDevice(d *Device) error {
	switch {
	case d.ID != "" && !handover.ValidID(d.ID), tooLong(maxName, d.Name, d.Model):
		return invalid("parameters")
	case d.Link != "p2p" && d.Link != "address":
		return invalid("link")
	case d.Vendor != "dahua" && d.Vendor != "hikvision" && d.Vendor != "onvif" && d.Vendor != "xmeye" && d.Vendor != vendorRTSP:
		return invalid("vendor")
	case (d.Vendor == vendorRTSP) != (d.RTSPURL != ""), len(d.RTSPURL) > 2048, d.Vendor == vendorRTSP && d.Link != "address":
		return invalid("stream address")
	case d.Link == "p2p" && d.Serial == "":
		return invalid("serial number")
	case d.Link == "address" && d.Host == "", len(d.Host) > 253:
		return invalid("host")
	case d.Port < 0 || d.Port > 65535 || d.RTSPPort < 0 || d.RTSPPort > 65535:
		return invalid("port")
	case len(d.Serial) > 64, len(d.MAC) > 32, len(d.User) > 128, len(d.Password) > 256, len(d.Cached) > maxCached, len(d.Site) > maxSite:
		return invalid("parameters")
	case d.Mine && d.ProjectID != "":
		return invalid("A camera of your own cannot be in a project")
	}
	return nil
}

func cleanSerial(s string) string { return strings.ToUpper(strings.Join(strings.Fields(s), "")) }

func cleanMAC(s string) string {
	return strings.ToLower(strings.NewReplacer(":", "", "-", "", ".", "", " ", "").Replace(s))
}

func httpPort(d Device) int {
	if d.Link == "address" && d.Port == 0 {
		return 80
	}
	return d.Port
}

// identity is what the duplicate rules look at.
func identity(d Device) string {
	return strings.Join([]string{cleanSerial(d.Serial), cleanMAC(d.MAC), strings.ToLower(d.Host), strconv.Itoa(httpPort(d)), d.RTSPURL, d.ProjectID}, "\x00")
}

// duplicateOf finds another device that is the same one: by serial number,
// then MAC (anywhere), then address and port within the same project. The
// same LAN address at two sites is not a duplicate.
func (st *state) duplicateOf(d Device) *Device {
	find := func(match func(*Device) bool) *Device {
		for i := range st.Devices {
			o := &st.Devices[i]
			if o.ID != d.ID && o.RemovedAt == 0 && match(o) {
				return o
			}
		}
		return nil
	}
	if d.RemovedAt != 0 {
		return nil
	}
	if sn := cleanSerial(d.Serial); sn != "" {
		if o := find(func(o *Device) bool { return cleanSerial(o.Serial) == sn }); o != nil {
			return o
		}
	}
	if mac := cleanMAC(d.MAC); mac != "" {
		if o := find(func(o *Device) bool { return cleanMAC(o.MAC) == mac }); o != nil {
			return o
		}
	}
	if d.Host == "" {
		return nil
	}
	return find(func(o *Device) bool {
		return o.ProjectID == d.ProjectID && strings.EqualFold(o.Host, d.Host) && httpPort(*o) == httpPort(d) &&
			o.RTSPURL == d.RTSPURL // a recorder has one link per camera
	})
}

// deleteDevice drops a device. One in a project that has been packaged stays
// as a removed entry, without its login, until deleted again.
func (s *Service) deleteDevice(p idParams) (any, error) {
	return nil, s.update(func(st *state) error {
		d := st.device(p.ID)
		if d == nil {
			return ErrNotFound
		}
		if pr := st.project(d.ProjectID); pr != nil && pr.Revision > 0 && d.RemovedAt == 0 {
			d.RemovedAt, d.Password, d.Cached = s.now().UnixMilli(), "", nil
			return nil
		}
		st.Devices = slices.DeleteFunc(st.Devices, func(d Device) bool { return d.ID == p.ID })
		return nil
	})
}

type assignParams struct {
	IDs       []string `json:"ids"`
	ProjectID string   `json:"projectId"` // "" or null: unassigned
	Mine      *bool    `json:"mine"`      // left out: unchanged, unless assigned to a project
}

func (s *Service) assign(p assignParams) (any, error) {
	if p.Mine != nil && *p.Mine && p.ProjectID != "" {
		return nil, invalid("A camera of your own cannot be in a project")
	}
	return nil, s.update(func(st *state) error {
		if p.ProjectID != "" && st.project(p.ProjectID) == nil {
			return invalid("project")
		}
		for _, id := range p.IDs {
			d := st.device(id)
			if d == nil {
				return ErrNotFound
			}
			d.ProjectID = p.ProjectID
			switch {
			case p.ProjectID != "":
				d.Mine = false
			case p.Mine != nil:
				d.Mine = *p.Mine
			}
		}
		return nil
	})
}

// ---- legacy import ----

type importParams struct {
	Devices []Device `json:"devices"`
}

type importResult struct {
	Imported int `json:"imported"`
}

// importLegacy takes the app's old device list as unassigned devices. Nothing
// is refused for its content: the app drops the old list afterwards, so every
// entry must arrive. Run again, it adds nothing twice.
func (s *Service) importLegacy(p importParams) (any, error) {
	if len(p.Devices) > maxImport {
		return nil, invalid("parameters")
	}
	n := 0
	err := s.update(func(st *state) error {
		n = 0
		for _, d := range p.Devices {
			d.Cached = notNull(d.Cached)
			d.Site = notNull(d.Site)
			mark := d.ID
			if mark == "" {
				mark = "#" + hashOf([]any{d.Link, d.Serial, d.Host, d.Port, d.RTSPPort, d.User, d.Name, d.AddedAt})
			}
			if slices.Contains(st.Legacy, mark) || (d.ID != "" && st.device(d.ID) != nil) {
				continue
			}
			st.Legacy = append(st.Legacy, mark)
			// An id no package could carry is replaced.
			if !handover.ValidID(d.ID) {
				d.ID = newID()
			}
			d.ProjectID, d.Mine, d.RemovedAt = "", false, 0
			st.Devices = append(st.Devices, d)
			n++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return importResult{Imported: n}, nil
}

// ---- helpers ----

func tooLong(max int, values ...string) bool {
	return slices.ContainsFunc(values, func(v string) bool { return utf8.RuneCountInString(v) > max })
}

// notNull turns a JSON null into "not sent".
func notNull(m json.RawMessage) json.RawMessage {
	if string(bytes.TrimSpace(m)) == "null" {
		return nil
	}
	return m
}
