// Package model holds the data types shared by every part of vnvr-core.
// Changing a type here is a contract change: update docs/reference/local-rpc.md too.
package model

import "time"

// Vendor identifies which driver talks to a device.
type Vendor string

const (
	VendorHikvision Vendor = "hikvision" // Hikvision, HiLook (ISAPI)
	VendorDahua     Vendor = "dahua"     // Dahua, KBVision, Imou with LAN access (CGI)
	VendorONVIF     Vendor = "onvif"     // any ONVIF Profile S device
	VendorRTSP      Vendor = "rtsp"      // a plain RTSP URL added by hand
	VendorWebcam    Vendor = "webcam"    // a camera of this computer; Info.Serial is its id
	VendorPhone     Vendor = "phone"     // a paired phone's own camera; Info.Serial is its client id
)

// Attached reports a camera that is part of this computer or of a paired
// phone: it has no address and no login.
func (v Vendor) Attached() bool { return v == VendorWebcam || v == VendorPhone }

// StreamKind is the main (full resolution) or sub (low bitrate) stream of a channel.
type StreamKind string

const (
	StreamMain StreamKind = "main"
	StreamSub  StreamKind = "sub"
)

// Link says how the core reaches a device. Empty means directly by host and
// port (LAN, VPN or DDNS).
type Link string

const (
	LinkDirect   Link = ""
	LinkDahuaP2P Link = "dahua-p2p" // Dahua Easy4IP P2P by serial number
)

// Credentials never leave vnvr-core: they are not serialised and never sent over RPC.
type Credentials struct {
	Username string `json:"-"`
	Password string `json:"-"`
	// VideoKey is the password of the device's stream encryption; empty for none.
	VideoKey string `json:"-"`
}

// DeviceInfo is what a driver learns from Probe.
type DeviceInfo struct {
	Vendor       Vendor `json:"vendor"`
	Model        string `json:"model,omitempty"`
	Serial       string `json:"serial,omitempty"`
	Firmware     string `json:"firmware,omitempty"`
	ChannelCount int    `json:"channelCount"`
	// NoAPI: the device's HTTP API did not answer, so what is known comes from
	// its video port alone (no model, names or events; perhaps not every
	// channel).
	NoAPI bool `json:"noApi,omitempty"`
	// Removed are the channels the user took out of the device: its channel
	// list leaves them out, also after it is read again.
	Removed []int `json:"removed,omitempty"`
	// VideoLock tells whether the device encrypts its video.
	VideoLock VideoLock `json:"videoLock,omitempty"`
}

// VideoLock is what is known of a device's stream encryption.
type VideoLock string

const (
	VideoLockNone    VideoLock = ""        // not encrypted, or not known to be
	VideoLockOpen    VideoLock = "open"    // encrypted, and the password opens it
	VideoLockNeeded  VideoLock = "needed"  // encrypted, no password given
	VideoLockWrong   VideoLock = "wrong"   // encrypted, the password does not open it
	VideoLockForeign VideoLock = "foreign" // encrypted in a way VNVR cannot open
)

// Shut reports that the video cannot be shown.
func (l VideoLock) Shut() bool {
	return l == VideoLockNeeded || l == VideoLockWrong || l == VideoLockForeign
}

// StreamInfo describes one stream of a channel, when the device reports it.
type StreamInfo struct {
	Codec  string `json:"codec,omitempty"` // "h264" | "h265" | ""
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// Channel is one camera input of a recorder, or the single input of an IP camera.
// Index is 1-based, as printed on the recorder.
type Channel struct {
	Index    int        `json:"index"`
	Name     string     `json:"name"`
	Online   bool       `json:"online"`
	Main     StreamInfo `json:"main"`
	Sub      StreamInfo `json:"sub"`
	HasPTZ   bool       `json:"hasPtz"`
	HasAudio bool       `json:"hasAudio"`
}

// Device is a recorder or camera the user has added.
type Device struct {
	ID       string     `json:"id"` // opaque, short, stable: used in stream names
	Name     string     `json:"name"`
	Host     string     `json:"host"`
	Port     int        `json:"port"` // HTTP port of the device API (80 if unset)
	Info     DeviceInfo `json:"info"`
	Channels []Channel  `json:"channels"`
	// RTSPURL is only set for VendorRTSP devices, without credentials.
	RTSPURL string `json:"rtspUrl,omitempty"`
	// Link is how the device is reached; Host and Port are empty for a
	// vendor cloud link.
	Link Link `json:"link,omitempty"`
	// CloudSerial is the serial number the vendor cloud knows the device by.
	CloudSerial string `json:"cloudSerial,omitempty"`
	// Capabilities are what the device's driver can do beyond live view
	// ("playback", "ptz"). Filled in by the core on every answer, not stored.
	Capabilities []string `json:"capabilities"`
	// GroupID is the camera group the device sits in ("" for none). Only a
	// device with one channel (a camera) joins a group.
	GroupID string `json:"groupId,omitempty"`
	// EventsOff: the user turned the device's own events off. VNVR then does
	// not listen to them at all; its AI's events go on. Changed only with
	// Store.SetDeviceEventsOff.
	EventsOff bool `json:"eventsOff,omitempty"`
	// Remote is set on a device of another Hub, seen through it (role
	// "client"). Its ID then starts with "r-" and Host/Port are empty.
	Remote *RemoteRef `json:"remote,omitempty"`
}

// Group is a user-made group of cameras, shown like a recorder. A separate
// camera names its one group in Device.GroupID. Channels are those of
// recorders: they stay in their recorder too, and may be in several groups.
type Group struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Channels []GroupChannel `json:"channels,omitempty"`
}

// GroupChannel is one channel of a recorder in a group.
type GroupChannel struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
}

// RemoteRef names the Hub a remote device belongs to.
type RemoteRef struct {
	HubID   string `json:"hubId"`
	HubName string `json:"hubName"`
}

// Found is a device seen on the network by discovery, not yet added.
type Found struct {
	Via       string `json:"via"` // "onvif" | "sadp" | "dhip" | "port" | "vnvr"
	Vendor    Vendor `json:"vendor,omitempty"`
	Host      string `json:"host"`
	Port      int    `json:"port,omitempty"`
	MAC       string `json:"mac,omitempty"`
	Model     string `json:"model,omitempty"`
	Serial    string `json:"serial,omitempty"`
	Interface string `json:"interface"` // network interface it was found on
	// Activated is false for a factory-new Hikvision or Dahua device that still needs a password.
	Activated *bool `json:"activated,omitempty"`
	// Brand is a hint from a brand-specific service port when the vendor is
	// unknown or generic: "xmeye" (34567), "tapo" (2020).
	// The UI uses it to prefill the brand picker (docs/reference/camera-brands.md).
	Brand string `json:"brand,omitempty"`
	// Server is the SSDP SERVER header (Tools scan only), e.g.
	// "Linux/3.x UPnP/1.0 IpBridge/1.26": tells routers, TVs and NAS apart.
	Server string `json:"server,omitempty"`
	// Hub is set when the record is a VNVR Hub, not a camera or recorder
	// (docs/reference/hub-discovery.md).
	Hub *FoundHub `json:"hub,omitempty"`
}

// FoundHub is a VNVR Hub found on the local network.
type FoundHub struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Verified is true when the Hub answered the signed discovery query, so
	// ID is proven to be the ID of PK. A Hub seen only through mDNS is not
	// verified: its ID is only a hint until the client checks the key.
	Verified bool   `json:"verified"`
	PK       string `json:"pk,omitempty"`
	// Headscale is true when the Hub is a Headscale server.
	Headscale bool `json:"hs,omitempty"`
}

// Host is anything seen on the local network by the Tools scan: a camera or recorder found by a vendor
// protocol, or any other device seen through the neighbour table, a TCP
// connect to a common port, or SSDP.
type Host struct {
	IP       string `json:"ip"`
	MAC      string `json:"mac,omitempty"`
	Maker    string `json:"maker,omitempty"` // from the MAC prefix (OUI)
	Hostname string `json:"hostname,omitempty"`
	Kind     string `json:"kind"` // see Kind* constants
	Vendor   Vendor `json:"vendor,omitempty"`
	Brand    string `json:"brand,omitempty"`
	Model    string `json:"model,omitempty"`
	Serial   string `json:"serial,omitempty"`
	// Port is the web (CGI/ISAPI/ONVIF) port of a camera or recorder.
	Port      int      `json:"port,omitempty"`
	Ports     []int    `json:"ports,omitempty"` // open TCP ports among CommonPorts
	Activated *bool    `json:"activated,omitempty"`
	Server    string   `json:"server,omitempty"` // SSDP SERVER header
	Via       []string `json:"via"`              // "onvif", "sadp", "dhip", "port", "ssdp", "tcp", "arp", "self"
	Interface string   `json:"interface,omitempty"`
	Self      bool     `json:"self,omitempty"` // this computer
}

// Host kinds (Host.Kind).
const (
	KindCamera   = "camera"
	KindRecorder = "recorder"
	KindRouter   = "router"
	KindComputer = "computer"
	KindPrinter  = "printer"
	KindPhone    = "phone"
	KindOther    = "other"
)

// Recording is one stretch of recorded video on a device.
type Recording struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	// Event is true when the device recorded it for an alarm or motion
	// rather than on schedule.
	Event bool `json:"event"`
}

// Device capabilities beyond live view and snapshots.
const (
	CapPlayback = "playback"
	CapPTZ      = "ptz"
	CapTalk     = "talk"
	// CapEvents: the device sends its own events (EventsOff turns them off).
	CapEvents = "events"
	// CapSpeed: playback.open accepts speed 2, 4 and 8.
	CapSpeed = "speed"
	// CapComputerRecordings: a Hub's device whose recordings on the Hub's
	// computer can be searched and played too (source "computer").
	CapComputerRecordings = "computer-recordings"
)

// EventKind is what a device reported. Vendors' many codes are folded into
// these; the vendor's own code stays in Event.Raw.
type EventKind string

const (
	EventMotion    EventKind = "motion"
	EventLine      EventKind = "line"      // line crossing (tripwire)
	EventIntrusion EventKind = "intrusion" // region entrance, exit or intrusion
	EventVideoLoss EventKind = "videoloss"
	EventTamper    EventKind = "tamper"  // camera covered or moved
	EventPerson    EventKind = "person"  // a person, from the device's own AI or VNVR's
	EventVehicle   EventKind = "vehicle" // a car, motorbike, bus or truck
	EventOther     EventKind = "other"
	// EventViolation is a finding of an AI rule:
	// Raw is the rule type ("loiter", "parked"...), Zones its zone.
	EventViolation EventKind = "violation"
)

// EventKinds lists every kind, for validating requests.
var EventKinds = []EventKind{EventMotion, EventLine, EventIntrusion, EventVideoLoss, EventTamper, EventPerson, EventVehicle, EventOther, EventViolation}

// Event sources: the device that raised it, or VNVR's own detection.
const (
	SourceDevice = ""
	SourceAI     = "ai"
)

// Event is one alarm or detection on a channel. Start and End are when vnvr-core
// received the start and the end (device clocks are often wrong). End is zero
// while the event is still active.
type Event struct {
	ID       int64     `json:"id,omitempty"` // set by the store
	DeviceID string    `json:"deviceId"`
	Channel  int       `json:"channel"` // 1-based; 0 when the event is for the device itself
	Kind     EventKind `json:"kind"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end,omitzero"`
	Raw      string    `json:"raw,omitempty"` // vendor event code, e.g. "VideoMotion"
	// Source is SourceDevice (empty) or SourceAI.
	Source string `json:"source,omitempty"`
	// Snapshot is true once a picture of the event is stored (events.snapshot).
	Snapshot bool `json:"snapshot,omitempty"`
	// Resumed is set when an event that had ended goes on: when. It keeps its
	// id and start. Not stored.
	Resumed time.Time `json:"-"`
	// Cut: End is when the connection to the device broke, so nobody knows
	// whether it is over. Not stored.
	Cut bool `json:"-"`
	// Zones are the ids of the channel's AI zones an AI event began in. Not stored: alert rules read it
	// when the event first appears.
	Zones []string `json:"zones,omitempty"`
	// People are the enrolled people recognised in an AI person event. Filled in by the app when it lists or
	// announces events on this computer; never sent to paired devices.
	People []PersonRef `json:"people,omitempty"`
}

// PersonRef is somebody recognised in an event.
type PersonRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
