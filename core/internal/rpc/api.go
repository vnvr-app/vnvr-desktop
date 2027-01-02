// Package rpc is the local JSON-RPC 2.0 API between vnvr-core and its clients
// (the desktop UI today, remote clients over DataChannel from v0.3).
// The wire contract is documented in docs/reference/local-rpc.md; keep them in sync.
package rpc

import (
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
)

const ProtocolVersion = 1

// Method names.
const (
	MethodHello       = "hello"
	MethodDevicesList = "devices.list"
	MethodDevicesAdd  = "devices.add"
	MethodWebcamsList = "webcams.list" // cameras of this computer
	// A paired phone used as a camera (remote only, PermDevices).
	MethodPhonecamOpen   = "phonecam.open"
	MethodPhonecamData   = "phonecam.data"
	MethodPhonecamClose  = "phonecam.close"
	MethodDevicesRemove  = "devices.remove"
	MethodDevicesRefresh = "devices.refresh"
	// MethodDevicesChannelsSet takes channels out of a recorder, or brings
	// them all back.
	MethodDevicesChannelsSet = "devices.channels.set"
	// MethodDevicesEventsGet tells whether VNVR takes the device's own events
	// and what relies on them; MethodDevicesEventsSet turns them off or on.
	MethodDevicesEventsGet = "devices.events.get"
	MethodDevicesEventsSet = "devices.events.set"
	// MethodDevicesExportQR draws a recorder's login as the code a phone app
	// scans to add it. This computer only.
	MethodDevicesExportQR = "devices.exportQr"
	// MethodDevicesOrderSet saves how the user arranged a recorder's or group's cameras.
	MethodDevicesOrderSet = "devices.order.set"
	MethodDiscoveryScan   = "discovery.scan"
	MethodLiveOpen        = "live.open"
	MethodLiveClose       = "live.close"
	MethodSnapshotGet     = "snapshot.get"
	MethodSettingsGet     = "settings.get"
	MethodSettingsSet     = "settings.set"
	MethodPTZMove         = "ptz.move"
	MethodPTZStop         = "ptz.stop"
	MethodPTZPresetGoto   = "ptz.preset.goto"
	MethodTalkOpen        = "talk.open"
	MethodTalkData        = "talk.data"
	MethodTalkClose       = "talk.close"
	MethodRecordingsFind  = "recordings.search"
	MethodPlaybackOpen    = "playback.open"
	MethodClipStart       = "clip.start"
	MethodClipStop        = "clip.stop"
	MethodClipBoxesCancel = "clip.boxes.cancel"
	NotifyClipBoxes       = "clip.boxes"
	MethodImageSave       = "image.save"
	MethodEventsList      = "events.list"
	MethodEventsSnapshot  = "events.snapshot"
	// The camera report and debug mode. This computer only.
	MethodDiagReport   = "diag.report"
	MethodDiagDebugGet = "diag.debug.get"
	MethodDiagDebugSet = "diag.debug.set"

	// Notifications sent by vnvr-core (no id).
	NotifyDevicesChanged = "devices.changed"
	NotifyStreamState    = "stream.state"
	NotifyEventsNew      = "events.new"
)

// Error codes (JSON-RPC reserves -32768..-32000; ours are positive).
const (
	CodeUnauthorized = 1001 // bad or missing local token
	CodeForbidden    = 1002 // ACL denies this call
	CodeNotFound     = 1003
	// CodeConfirm: the web interface must have the password typed again
	// before this call; then it repeats the call.
	CodeConfirm      = 1004
	CodeDeviceAuth   = 1101 // wrong device username or password
	CodeDeviceLocked = 1102
	CodeUnreachable  = 1103
	CodeUnsupported  = 1104
	CodeVideoKey     = 1105 // the video is encrypted: its password is missing or wrong
	CodeInvalid      = 1200 // bad parameters
)

type HelloParams struct {
	Proto  int    `json:"proto"`
	Client string `json:"client"` // e.g. "vnvr-desktop/0.1.0"
	Token  string `json:"token"`  // local token from the token file
}
type HelloResult struct {
	Proto       int    `json:"proto"`
	CoreVersion string `json:"coreVersion"`
	Role        string `json:"role"` // "standalone" | "hub" | "client"
}

type DevicesListResult struct {
	Devices []model.Device `json:"devices"`
	// Groups are this computer's camera groups. A paired client gets only
	// those with a camera it may see (missing from an older Hub's list).
	Groups []model.Group `json:"groups,omitempty"`
	// Order is how the user arranged the cameras of a recorder (by device id)
	// or group (by "g:" + group id): "<device id>:<channel>" keys. Cameras it
	// does not name follow, as listed. Optional: older cores do not send it.
	Order map[string][]string `json:"order,omitempty"`
}

// DevicesOrderSetParams saves the order of one recorder's or group's cameras
// (devices.order.set); no keys: back to the order they were added in.
type DevicesOrderSetParams struct {
	UnitID string   `json:"unitId"`
	Keys   []string `json:"keys"`
}

type DevicesAddParams struct {
	Host     string       `json:"host"`
	Port     int          `json:"port,omitempty"`
	Vendor   model.Vendor `json:"vendor,omitempty"` // empty: try each driver
	Username string       `json:"username"`
	Password string       `json:"password"` // stored in the vault, never returned
	Name     string       `json:"name,omitempty"`
	RTSPURL  string       `json:"rtspUrl,omitempty"` // for vendor "rtsp"
	// Link "dahua-p2p" adds the device through Dahua's P2P service by
	// Serial; Host and Port are then not used.
	Link   model.Link `json:"link,omitempty"`
	Serial string     `json:"serial,omitempty"` // for vendor "webcam": the id from webcams.list
	// GroupID puts the new camera straight into a camera group.
	GroupID string `json:"groupId,omitempty"`
	// Source says how the form was filled, for the camera report: "scan",
	// "manual", "qr" or "bulk". Optional.
	Source string `json:"source,omitempty"`
	// VideoKey is the password of the device's stream encryption (stored in
	// the vault, never returned). A wrong one answers CodeVideoKey. A missing
	// one does so only with AskVideoKey, set by a client that can ask for it;
	// otherwise the device is added and its video stays shut.
	VideoKey    string `json:"videoKey,omitempty"`
	AskVideoKey bool   `json:"askVideoKey,omitempty"`
}

// PhonecamOpenParams turns the calling phone into a camera of this Hub
// (phonecam.open). The first time adds it to the device list under Name.
type PhonecamOpenParams struct {
	Name string `json:"name"`
}

// PhonecamOpenResult names the feed for phonecam.data.
type PhonecamOpenResult struct {
	CamID    string `json:"camId"`
	DeviceID string `json:"deviceId"`
	Name     string `json:"name"` // as the Hub shows it; the owner may have renamed it
}

// PhonecamDataParams carry the next pictures. The phone calls at least every
// 5 s, without frames while the last answer said wanted false.
type PhonecamDataParams struct {
	CamID  string          `json:"camId"`
	Frames []PhonecamFrame `json:"frames,omitempty"`
}

// PhonecamFrame is one H.264 picture with start codes; a picture that stands
// on its own carries its parameter sets.
type PhonecamFrame struct {
	T    int64  `json:"t"` // ms on a steady clock of the phone
	Data []byte `json:"d"`
}

// PhonecamDataResult tells the phone what to send next.
type PhonecamDataResult struct {
	Wanted bool `json:"wanted"` // somebody is watching or recording
	Key    bool `json:"key"`    // the next picture must stand on its own
}

// PhonecamCloseParams end the feed.
type PhonecamCloseParams struct {
	CamID string `json:"camId"`
}

// WebcamsListResult lists the cameras of this computer (webcams.list).
type WebcamsListResult struct {
	// Supported is false where VNVR cannot use them (Linux).
	Supported bool     `json:"supported"`
	Webcams   []Webcam `json:"webcams"`
}

// Webcam is one camera of this computer.
type Webcam struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// DeviceID is the VNVR device it was added as, "" if it was not.
	DeviceID string `json:"deviceId,omitempty"`
}

// DiagReportParams asks for a camera report (diag.report): of the device
// DeviceID, of a report made earlier (ReportID, to add notes without asking
// the device again), or else of the last devices.add that failed.
type DiagReportParams struct {
	DeviceID   string `json:"deviceId,omitempty"`
	ReportID   string `json:"reportId,omitempty"`
	LabelModel string `json:"labelModel,omitempty"` // as printed on the device
	Symptom    string `json:"symptom,omitempty"`
	AppVersion string `json:"appVersion,omitempty"`
}

// DiagReportResult is the report as it is to be copied: English plain text.
type DiagReportResult struct {
	ReportID string `json:"reportId"`
	Text     string `json:"text"`
}

// DiagDebugResult is debug mode: on until Until (RFC 3339), then off by itself.
type DiagDebugResult struct {
	On    bool   `json:"on"`
	Until string `json:"until,omitempty"`
}

type DiagDebugSetParams struct {
	On bool `json:"on"`
}
type DeviceResult struct {
	Device model.Device `json:"device"`
}
type DeviceIDParams struct {
	DeviceID string `json:"deviceId"`
}

// DevicesChannelsSetParams removes channels of a recorder (by number), or
// with Restore brings back every removed one.
type DevicesChannelsSetParams struct {
	DeviceID string `json:"deviceId"`
	Remove   []int  `json:"remove,omitempty"`
	Restore  bool   `json:"restore,omitempty"`
}

// DevicesEventsSetParams turns a device's own events on or off.
type DevicesEventsSetParams struct {
	DeviceID string `json:"deviceId"`
	On       bool   `json:"on"`
}

// DeviceEventsInfo is what stops working without the device's own events.
type DeviceEventsInfo struct {
	On bool `json:"on"`
	// Recording are the channels recorded only around events, at least part
	// of the week.
	Recording []DeviceEventsChannel `json:"recording"`
	// Alerts are the channels whose camera alert rule is on; 0 is the
	// recorder itself, listed when none of its channels is.
	Alerts []int `json:"alerts"`
	// Flows are the scenarios that are on and start with what it reports.
	Flows []DeviceEventsFlow `json:"flows"`
	// Clips are the channels whose event clips go to the user's storage.
	Clips []int `json:"clips"`
}

type DeviceEventsChannel struct {
	Channel int `json:"channel"`
	// AI: VNVR's AI watches it for a chosen kind, so it still records then.
	AI bool `json:"ai"`
}

type DeviceEventsFlow struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type DiscoveryScanParams struct {
	TimeoutMs int `json:"timeoutMs,omitempty"` // default 3000, max 10000
}
type DiscoveryScanResult struct {
	Found []model.Found `json:"found"`
}

type LiveOpenParams struct {
	DeviceID string           `json:"deviceId"`
	Channel  int              `json:"channel"`
	Stream   model.StreamKind `json:"stream"`
	// Check asks the core to log in to the device first, so a refused login
	// is answered as CodeDeviceAuth or CodeDeviceLocked instead of a stream
	// that never starts. The UI sets it when it reopens after a failure.
	Check bool `json:"check,omitempty"`
	// Again says why the UI opens this video a second time (English, for the
	// log only). Empty on a first open.
	Again string `json:"again,omitempty"`
	// Transcode asks for H.265 converted to H.264: this webview cannot decode it.
	Transcode bool `json:"transcode,omitempty"`
	// Repair asks for H.264 the webview failed to decode to be put right: 1
	// how the camera packs it, 2 (that did not help) its pictures, which are
	// decoded and encoded afresh.
	Repair int `json:"repair,omitempty"`
	// Compat asks for JPEG pictures instead of video (compatibility mode).
	Compat bool `json:"compat,omitempty"`
}
type LiveOpenResult struct {
	stream.Ticket
	Codec string `json:"codec"` // "h264" | "h265" | ""
	// Quality is "standard" when a remote Hub sent the sub stream in place
	// of the main one: the video goes through its relay and the Hub is over
	// a relay limit of its plan (docs/reference/relay-licence.md). Empty otherwise.
	Quality string `json:"quality,omitempty"`
	// Converted says the video comes as H.264 converted from H.265.
	Converted bool `json:"converted,omitempty"`
	// Compat says JPEG pictures come instead of video.
	Compat bool `json:"compat,omitempty"`
}

// RecordingsSearchParams asks for recordings that overlap [From, To).
type RecordingsSearchParams struct {
	DeviceID string    `json:"deviceId"`
	Channel  int       `json:"channel"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	// Source is SourceRecorder (default) or SourceComputer.
	Source string `json:"source,omitempty"`
}

// Where recordings are kept: on the recorder or camera itself, or on the
// computer VNVR runs on (its disk or the NAS it records to).
const (
	SourceRecorder = "recorder"
	SourceComputer = "computer"
)

type RecordingsSearchResult struct {
	Recordings []model.Recording `json:"recordings"`
}

// PlaybackOpenParams plays recordings from Start. The track is closed with
// live.close; seeking is a new playback.open.
type PlaybackOpenParams struct {
	DeviceID string           `json:"deviceId"`
	Channel  int              `json:"channel"`
	Start    time.Time        `json:"start"`
	Stream   model.StreamKind `json:"stream"`
	// Speed is 1, 2, 4 or 8 (0 means 1).
	Speed int `json:"speed,omitempty"`
	// Transcode is LiveOpenParams.Transcode.
	Transcode bool `json:"transcode,omitempty"`
	// Repair is LiveOpenParams.Repair.
	Repair int `json:"repair,omitempty"`
	// Compat is LiveOpenParams.Compat.
	Compat bool `json:"compat,omitempty"`
	// Source is RecordingsSearchParams.Source. What this computer recorded
	// has one quality, so Stream is not looked at.
	Source string `json:"source,omitempty"`
	// Check asks whether the recording is encrypted before playing it. Set
	// when it is opened again after it gave no picture.
	Check bool `json:"check,omitempty"`
}

// ClipStartParams records what a track is playing into an MP4 file.
type ClipStartParams struct {
	TrackID string `json:"trackId"`
	// Boxes asks for a second file once the clip is stopped: a copy with what
	// the AI sees drawn on the picture. Only for a live track of a camera of
	// this computer; clip.boxes notices follow.
	Boxes *ClipBoxes `json:"boxes,omitempty"`
}

// ClipBoxes is what to draw on the copy, as on the live picture.
type ClipBoxes struct {
	People   bool       `json:"people"`
	Vehicles bool       `json:"vehicles"`
	Others   bool       `json:"others"`
	Zones    []ClipZone `json:"zones,omitempty"`
	// TrimMs moves the boxes later (+) or earlier (-).
	TrimMs int `json:"trimMs,omitempty"`
	// Labels (by class) and Glyphs (by character) are PNGs of the words, of
	// which the opacity is used: the app has the fonts and the language.
	Labels map[string][]byte `json:"labels,omitempty"`
	Glyphs map[string][]byte `json:"glyphs,omitempty"`
	// Plates floats the plates read up at the bottom left, each after the icon
	// of its class; Badge, at the top right, says that the AI is on;
	// Brand is at the bottom in the middle. PNGs in their own colours.
	Plates bool              `json:"plates,omitempty"`
	Icons  map[string][]byte `json:"icons,omitempty"`
	Badge  []byte            `json:"badge,omitempty"`
	Brand  []byte            `json:"brand,omitempty"`
}

// ClipZone is a counting line or an area, its points normalised.
type ClipZone struct {
	Line   bool         `json:"line,omitempty"`
	Points [][2]float32 `json:"points"`
}

type ClipStartResult struct {
	ClipID string `json:"clipId"`
	Path   string `json:"path"`
}

// States of the copy with boxes (NotifyClipBoxes).
const (
	ClipBoxesRunning   = "running"
	ClipBoxesDone      = "done"
	ClipBoxesEmpty     = "empty" // the AI saw nothing: no copy
	ClipBoxesFailed    = "failed"
	ClipBoxesCancelled = "cancelled"
)

// ClipBoxesState is the clip.boxes notice, sent to the session that recorded.
type ClipBoxesState struct {
	ClipID   string  `json:"clipId"`
	State    string  `json:"state"`
	Progress float64 `json:"progress"` // 0..1
	Path     string  `json:"path,omitempty"`
	Bytes    int64   `json:"bytes,omitempty"`
}
type ClipStopParams struct {
	ClipID string `json:"clipId"`
}
type ClipStopResult struct {
	Path   string `json:"path"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"` // also recorded in the audit log
	// Boxes: the copy with boxes is being made (clip.boxes).
	Boxes bool `json:"boxes,omitempty"`
}

// ImageSaveParams saves a picture taken in the UI (JPEG or PNG, base64).
type ImageSaveParams struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
	Data     []byte `json:"data"`
}
type ImageSaveResult struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type LiveCloseParams struct {
	TrackID string `json:"trackId"`
}

type SnapshotParams struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
}
type SnapshotResult struct {
	Mime string `json:"mime"`
	Data []byte `json:"data"` // base64 in JSON
}

type SettingsGetParams struct {
	Key string `json:"key"`
}
type SettingsSetParams struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}
type SettingResult struct {
	Value string `json:"value"`
}

// PTZParams moves a camera. Pan, tilt and zoom are speeds in -1..1 (0 = no motion
// on that axis). The core stops the camera itself if no new move or stop arrives
// within 500 ms (dead-man), so a lost connection never leaves it turning.
type PTZParams struct {
	DeviceID string  `json:"deviceId"`
	Channel  int     `json:"channel"`
	Pan      float64 `json:"pan"`
	Tilt     float64 `json:"tilt"`
	Zoom     float64 `json:"zoom"`
}
type PTZChannelParams struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
}
type PTZPresetParams struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
	Preset   int    `json:"preset"` // 1-based
}

// TalkOpenResult: send 16-bit little-endian mono PCM at SampleRate with
// talk.data, one call at a time (calls run concurrently and would reorder).
type TalkOpenResult struct {
	TalkID     string `json:"talkId"`
	SampleRate int    `json:"sampleRate"`
	Path       string `json:"path,omitempty"` // how the sound reaches the device, for logs
}
type TalkDataParams struct {
	TalkID string `json:"talkId"`
	Data   []byte `json:"data"` // base64 in JSON
}
type TalkCloseParams struct {
	TalkID string `json:"talkId"`
}

type StreamStateNotice struct {
	TrackID string `json:"trackId"`
	State   string `json:"state"` // "playing" | "reconnecting" | "offline" | "closed"
	Reason  string `json:"reason,omitempty"`
}

// EventsListParams asks for events that started in [From, To), newest first.
type EventsListParams struct {
	DeviceID string          `json:"deviceId,omitempty"`
	Channel  int             `json:"channel,omitempty"` // needs DeviceID
	Kind     model.EventKind `json:"kind,omitempty"`
	Source   string          `json:"source,omitempty"` // "ai" or "device"; empty: both
	From     time.Time       `json:"from"`
	To       time.Time       `json:"to"`
	Limit    int             `json:"limit,omitempty"` // default 200, max 1000
}
type EventsListResult struct {
	Events []model.Event `json:"events"`
}

// EventsSnapshotParams asks for the picture stored for an event.
type EventsSnapshotParams struct {
	ID int64 `json:"id"`
}

// EventNotice is sent as events.new when an event starts and again, with the
// same id, when it ends.
type EventNotice struct {
	Event model.Event `json:"event"`
}

// DeviceExportQR is a device's export code as SVG path data, one unit per
// module.
type DeviceExportQR struct {
	QR     string `json:"qr"`
	QRSize int    `json:"qrSize"`
	Serial string `json:"serial"`
	Name   string `json:"name"`
}
