// Package installer is the installer's side of VNVR's installer tools: the
// encrypted site store (customers, projects, devices), its rules, and the
// making of handover packages (docs/reference/handover.md). Nothing
// here talks to a network or writes a log.
package installer

import "encoding/json"

// Customer of the installer.
type Customer struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Phone     string `json:"phone,omitempty"`
	Address   string `json:"address,omitempty"`
	Note      string `json:"note,omitempty"`
	CreatedAt int64  `json:"createdAt"` // unix milliseconds
}

// Project statuses.
const (
	StatusQuote  = "quote"
	StatusBooked = "booked"
	StatusDoing  = "doing"
	StatusDone   = "done"
)

// Project is one site of a customer. Revision and Dirty are the core's: what
// a caller sends in them is ignored.
type Project struct {
	ID         string `json:"id"`
	CustomerID string `json:"customerId"`
	Name       string `json:"name"`
	Address    string `json:"address,omitempty"`
	Status     string `json:"status"`
	// ScheduledAt is kept as the app wrote it.
	ScheduledAt    json.RawMessage `json:"scheduledAt,omitempty"`
	WarrantyMonths int             `json:"warrantyMonths"`
	HubID          string          `json:"hubId,omitempty"`
	Revision       int             `json:"revision"` // of the last package built
	Dirty          bool            `json:"dirty"`    // handed over and changed since
	CreatedAt      int64           `json:"createdAt"`
	// Plan is the app's floor plan; it never goes into a package.
	Plan json.RawMessage `json:"plan,omitempty"`
	// Pending is the core's, in answers only: a package built and not yet
	// marked delivered.
	Pending *PendingInfo `json:"pending,omitempty"`
}

// PendingInfo describes a package waiting to be marked delivered.
type PendingInfo struct {
	At           int64  `json:"at"` // unix milliseconds
	ReceiverName string `json:"receiverName"`
	Devices      int    `json:"devices"`
}

// Device is the app's DirectDevice with the installer's fields.
type Device struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Link     string          `json:"link"`
	Vendor   string          `json:"vendor"`
	Serial   string          `json:"serial,omitempty"`
	Host     string          `json:"host,omitempty"`
	Port     int             `json:"port,omitempty"`
	RTSPPort int             `json:"rtspPort,omitempty"`
	RTSPURL  string          `json:"rtspUrl,omitempty"` // vendor "rtsp": its stream address, without a login
	Cached   json.RawMessage `json:"cached,omitempty"`
	User     string          `json:"user"`
	Password string          `json:"password"`
	AddedAt  int64           `json:"addedAt"`

	// Site is the app's: set on a device received from an installer. The app
	// does not sign in to such a device while its password is empty, so the
	// mark must survive a round trip. It never goes into a package.
	Site json.RawMessage `json:"site,omitempty"`

	ProjectID string `json:"projectId,omitempty"` // "" is unassigned
	Mine      bool   `json:"mine,omitempty"`      // the installer's own camera
	MAC       string `json:"mac,omitempty"`
	Model     string `json:"model,omitempty"`
	RemovedAt int64  `json:"removedAt,omitempty"`
}

// Handover is one delivery of a project.
type Handover struct {
	ProjectID           string   `json:"projectId"`
	Revision            int      `json:"revision"`
	At                  int64    `json:"at"`
	ReceiverName        string   `json:"receiverName"`
	ReceiverFingerprint string   `json:"receiverFingerprint"`
	DeviceIDs           []string `json:"deviceIds"`
	WithPassword        bool     `json:"withPassword"`
	InstallerKeeps      bool     `json:"installerKeeps"`
}

// Price is one line of the installer's own price list.
type Price struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Unit  string `json:"unit,omitempty"`
	Price int64  `json:"price"`
}

// Checklist is a named set of acceptance items the installer keeps for new
// records. A saved record holds its own copy of the items it was signed with.
type Checklist struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Items []string `json:"items"`
}

// Model is one device model the installer wrote down, from their own notes
// or the box. Nothing is bundled or downloaded.
type Model struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Brand string `json:"brand,omitempty"`
	// ResolutionMP, HFOVDeg and Watts are 0 when not written down.
	ResolutionMP float64 `json:"resolutionMp,omitempty"`
	HFOVDeg      float64 `json:"hfovDeg,omitempty"`
	Watts        float64 `json:"watts,omitempty"`
	Note         string  `json:"note,omitempty"`
}

// Kinds of Document.
const (
	DocQuote      = "quote"
	DocAcceptance = "acceptance"
	DocCheck      = "check"  // one run of "check before leaving"
	DocSurvey     = "survey" // signal measured at places of the site
)

// Document is a paper of a project. Data is the app's own; it never goes
// into a handover package and must not hold passwords.
type Document struct {
	ID        string          `json:"id"`
	ProjectID string          `json:"projectId"`
	Kind      string          `json:"kind"`
	At        int64           `json:"at"` // unix milliseconds, when last saved
	Data      json.RawMessage `json:"data"`
}

// record is what the core remembers about a project's handovers.
type record struct {
	Issued    []string `json:"issued,omitempty"`    // every device id ever packaged
	BuiltHash string   `json:"builtHash,omitempty"` // content of the last package
	// Delivered is, per device the customer received, its hash as last sent.
	Delivered      map[string]string `json:"delivered,omitempty"`
	FirstDelivered int64             `json:"firstDelivered,omitempty"`
	Pending        *pending          `json:"pending,omitempty"` // built, not yet marked delivered
}

type pending struct {
	Handover
	Hashes  map[string]string `json:"hashes"`  // of the devices sent
	Removed []string          `json:"removed"` // ids the package removes
}

// state is the whole store.
type state struct {
	V             int                `json:"v"`
	Customers     []Customer         `json:"customers"`
	Projects      []Project          `json:"projects"`
	Devices       []Device           `json:"devices"`
	ActiveProject string             `json:"activeProject,omitempty"`
	Records       map[string]*record `json:"records,omitempty"`
	Handovers     []Handover         `json:"handovers,omitempty"`
	Prices        []Price            `json:"prices,omitempty"`
	Models        []Model            `json:"models,omitempty"`
	Documents     []Document         `json:"documents,omitempty"`
	// Checklists are in the order last saved: the last one starts a new record.
	Checklists []Checklist `json:"checklists,omitempty"`
	// Key is the seed of the installer's handover key (B64), so customers
	// recognise the installer again; it is separate from Hub pairing keys.
	Key string `json:"key,omitempty"`
	// Legacy remembers what store.importLegacy took, so it never adds it twice.
	Legacy []string `json:"legacy,omitempty"`
}

const stateVersion = 1
