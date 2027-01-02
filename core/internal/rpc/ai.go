package rpc

import (
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/rules"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/violations"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

// AI methods. Phase A1 has only the per-channel
// on/off switch; search, scan jobs and watchlists come in later phases.
const (
	MethodAISettingsGet = "ai.settings.get"
	MethodAISettingsSet = "ai.settings.set"
	// MethodAIDownload starts (or retries) fetching the models and ONNX
	// Runtime; ai.settings.set with enabled: true does it too.
	MethodAIDownload = "ai.download"
	// NotifyAIDownload reports download progress (AIDownload).
	NotifyAIDownload = "ai.download"
)

// AIDownload is the state of the one-time download of the AI files.
type AIDownload struct {
	// State is "idle" (not started), "downloading", "done" or "failed".
	State    string `json:"state"`
	Received int64  `json:"received"`
	Total    int64  `json:"total"`
	Error    string `json:"error,omitempty"`
}

// AIChannelParams names one channel.
type AIChannelParams struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
}

// AISettingsSetParams turns VNVR's detection on or off for one channel
// (ai.settings.setMany items).
type AISettingsSetParams struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
	Enabled  bool   `json:"enabled"`
}

// AISettingsPatch is ai.settings.set: every field but the channel is
// optional, and a missing one keeps its value.
type AISettingsPatch struct {
	DeviceID    string       `json:"deviceId"`
	Channel     int          `json:"channel"`
	Enabled     *bool        `json:"enabled,omitempty"`
	Kinds       *[]string    `json:"kinds,omitempty"`
	Sensitivity *string      `json:"sensitivity,omitempty"`
	Zones       *[]zone.Zone `json:"zones,omitempty"`
	CooldownSec *int         `json:"cooldownSec,omitempty"`
	// Rules replace the channel's rules. When Zones
	// change and Rules are missing, rules whose zone is gone are dropped.
	Rules  *[]rules.Spec `json:"rules,omitempty"`
	Plates *bool         `json:"plates,omitempty"`
	People *bool         `json:"people,omitempty"`
	// Models replace the channel's detectors ([]: the default one). When
	// Zones change and Models are missing, zones that are gone are dropped,
	// with the models that worked only there.
	Models *[]AIModelUse `json:"models,omitempty"`
	Detail *bool         `json:"detail,omitempty"`
}

// AIModelUse is a detector of a channel and the areas it works in (none: the
// whole picture).
type AIModelUse struct {
	ID    string   `json:"id"`
	Zones []string `json:"zones"`
}

// AIModelState is how one detector of a channel does.
type AIModelState struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Provider string  `json:"provider,omitempty"`
	Model    string  `json:"model,omitempty"`
	Ms       float64 `json:"ms,omitempty"`
	Loading  bool    `json:"loading,omitempty"`
	Error    string  `json:"error,omitempty"`
}

// AIChannelConfig is a channel's detection filter.
type AIChannelConfig struct {
	Kinds       []string     `json:"kinds"`
	Sensitivity string       `json:"sensitivity"`
	Zones       []zone.Zone  `json:"zones"`
	CooldownSec int          `json:"cooldownSec"`
	Rules       []rules.Spec `json:"rules"`
	// Plates reads licence plates on the main stream.
	Plates bool `json:"plates"`
	// People recognises enrolled people, also on the main stream.
	People bool `json:"people"`
	// Models are the channel's own detectors; empty: the default one.
	Models []AIModelUse `json:"models"`
	// Detail analyses the main stream, for small things.
	Detail bool `json:"detail"`
}

// AISettingsResult is one channel's AI settings and the state of the
// detector on this machine.
type AISettingsResult struct {
	Enabled bool `json:"enabled"`
	// Available is false when this core has no detector (vnvr-ai, its
	// models or ONNX Runtime are missing); Enabled may still be true.
	Available bool `json:"available"`
	// Running is true while the detector process is up (it only runs when
	// at least one channel is on).
	Running  bool   `json:"running"`
	Provider string `json:"provider,omitempty"` // "coreml", "directml" or "cpu"
	Error    string `json:"error,omitempty"`    // last detector failure, English
	// Detector is the detector in use and Model the model file it runs now
	// (built-in only, empty until it runs).
	Detector AIDetector `json:"detector"`
	Model    string     `json:"model,omitempty"`
	// Download is set while the AI files are not on this machine yet.
	Download *AIDownload     `json:"download,omitempty"`
	Config   AIChannelConfig `json:"config"`
	// Classes are what the active detector reports, for the kind choices.
	Classes []string `json:"classes"`
	// Detectors are the ones this channel uses, in its order.
	Detectors []AIDetector `json:"detectors"`
}

// AI page and detectors (docs/reference/ai-detectors.md).
const (
	MethodAIStatus           = "ai.status"
	NotifyAIStatus           = "ai.status"
	MethodAISettingsSetMany  = "ai.settings.setMany"
	MethodAIDetectorsList    = "ai.detectors.list"
	MethodAIDetectorsAddPack = "ai.detectors.addPack"
	MethodAIDetectorsAddHTTP = "ai.detectors.addHttp"
	MethodAIDetectorsTest    = "ai.detectors.test"
	MethodAIDetectorsSelect  = "ai.detectors.select"
	MethodAIDetectorsRemove  = "ai.detectors.remove"

	// A user's own model is one ONNX file: opened as a draft, tried on a
	// picture, then added.
	MethodAIDraftOpen   = "ai.detectors.draft"
	MethodAIDraftDrop   = "ai.detectors.draftDrop"
	MethodAIDraftTry    = "ai.detectors.draftTry"
	MethodAIDraftAdd    = "ai.detectors.draftAdd"
	MethodAIModelExport = "ai.detectors.export"

	// Models from the market (vnvr-app/vnvr-market).
	MethodAIMarketList    = "ai.market.list"
	MethodAIMarketInstall = "ai.market.install"
	// MethodAIAddCancel stops the model being added or installed.
	MethodAIAddCancel = "ai.detectors.addCancel"
	// NotifyAIAdd tells how much of a model is downloaded (AIAddProgress).
	NotifyAIAdd = "ai.detectors.addProgress"

	// Cloud AI services asked about a camera's picture. Pictures leave the
	// computer: nothing is sent before a service and a check were added.
	MethodAICloudList          = "ai.cloud.list"
	MethodAICloudServiceSet    = "ai.cloud.service.set"
	MethodAICloudServiceRemove = "ai.cloud.service.remove"
	MethodAICloudChecksSet     = "ai.cloud.checks.set"
	MethodAICloudChecksTest    = "ai.cloud.checks.test"
	MethodAIFilesRemove        = "ai.files.remove"
)

// AIStatus is the state of VNVR's detection on this machine.
type AIStatus struct {
	// State is "off" (no channel on), "missing" (the AI files are not
	// downloaded), "downloading", "starting", "running" or "failed".
	State          string           `json:"state"`
	Provider       string           `json:"provider,omitempty"`
	Detector       AIDetector       `json:"detector"`
	Model          string           `json:"model,omitempty"` // as in AISettingsResult
	Download       *AIDownload      `json:"download,omitempty"`
	Channels       []AIChannelState `json:"channels"`
	RecommendedMax int              `json:"recommendedMax"`
	// Load counts what RecommendedMax bounds: a camera with two models
	// counts twice.
	Load  int    `json:"load"`
	Error string `json:"error,omitempty"`
	// Paused: AI is paused on this computer (ai.pause); State is "paused".
	Paused bool `json:"paused,omitempty"`
	// Idle counts cameras with AI on that are not analysed because nothing
	// switched on needs them.
	Idle int `json:"idle,omitempty"`
	// Background: monitoring goes on after the app is closed
	// (ai.background.set).
	Background bool `json:"background,omitempty"`
	// Off lists the kinds of monitoring switched off (ai.modules.set).
	Off []string `json:"off,omitempty"`
	// Features says what is turned on and running.
	Features []AIFeature `json:"features"`
}

// AIFeature is one AI feature: detect, count, rules, plates or gates.
// Cameras is how many cameras (gates for "gates") use it, Running how many
// of those are analysed now, Problems how many need attention.
type AIFeature struct {
	ID       string `json:"id"`
	Cameras  int    `json:"cameras"`
	Running  int    `json:"running"`
	Problems int    `json:"problems,omitempty"`
}

// MethodAIPause pauses or resumes AI on every camera; the settings stay.
const MethodAIPause = "ai.pause"

// MethodAIModulesSet switches one kind of monitoring (visits, count, rules,
// vehicle, person, people) on or off for every camera.
const MethodAIModulesSet = "ai.modules.set"

// MethodAIBackgroundSet chooses whether monitoring goes on after the app is
// closed.
const MethodAIBackgroundSet = "ai.background.set"

// AIBackgroundParams are its parameters.
type AIBackgroundParams struct {
	On bool `json:"on"`
}

type AIModuleParams struct {
	Module string `json:"module"`
	On     bool   `json:"on"`
}

type AIPauseParams struct {
	Paused bool `json:"paused"`
}

// AIChannelState is one channel with AI turned on.
type AIChannelState struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
	Enabled  bool   `json:"enabled"`
	// Lines, Rules and ReadPlates are what the channel's settings turn on.
	Lines      int  `json:"lines,omitempty"`
	Rules      int  `json:"rules,omitempty"`
	ReadPlates bool `json:"readPlates,omitempty"`
	// KnownPeople: enrolled people are looked for here. PeopleState is
	// "on", "empty" (nobody has a picture yet) or "unavailable" while it
	// runs, and FaceView how well this camera sees faces: "good", "fair"
	// or "poor" ("" until enough people walked past).
	KnownPeople bool      `json:"knownPeople,omitempty"`
	PeopleState string    `json:"peopleState,omitempty"`
	FaceView    string    `json:"faceView,omitempty"`
	Running     bool      `json:"running"`
	FPS         float64   `json:"fps,omitempty"`
	DetectMs    float64   `json:"detectMs,omitempty"`
	LastAt      time.Time `json:"lastAt,omitzero"`
	Error       string    `json:"error,omitempty"`
	// Models are the detectors the channel uses, in its order.
	Models []AIModelState `json:"models"`
}

// AIDetector is a detector VNVR can use.
type AIDetector struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"` // "builtin", "pack" or "http"
	Name    string   `json:"name"`
	Version string   `json:"version,omitempty"`
	License string   `json:"license,omitempty"`
	Source  string   `json:"source,omitempty"`
	URL     string   `json:"url,omitempty"`
	Classes []string `json:"classes"`
	Bytes   int64    `json:"bytes,omitempty"`
	Error   string   `json:"error,omitempty"`
	// Market: it came from the model library.
	Market bool `json:"market,omitempty"`
}

type AISettingsSetManyParams struct {
	Items []AISettingsSetParams `json:"items"`
}

type AIDetectorsListResult struct {
	Active    string       `json:"active"`
	Detectors []AIDetector `json:"detectors"`
}

type AIDetectorID struct {
	ID string `json:"id"`
}

type AIAddPackParams struct {
	// Path is a folder or a .zip on this computer; URL the https address of a
	// .zip. One of the two.
	Path string `json:"path,omitempty"`
	URL  string `json:"url,omitempty"`
	// Replace takes the place of the pack with the same id.
	Replace bool `json:"replace,omitempty"`
	// Accept: the user takes responsibility for the model, its licence and
	// what it detects. Required.
	Accept bool `json:"accept"`
}

// AIDraftOpenParams names an .onnx file on this computer, or its https address.
type AIDraftOpenParams struct {
	Path string `json:"path,omitempty"`
	URL  string `json:"url,omitempty"`
}

// AIDraft is an ONNX file being added and what it says about itself.
type AIDraft struct {
	ID    string `json:"id"`
	File  string `json:"file"`
	Bytes int64  `json:"bytes"`
	Name  string `json:"name,omitempty"`
	// Formats the output can be, the likeliest first; Counts is how many
	// classes each would have, 0 when not known.
	Formats []string       `json:"formats"`
	Counts  map[string]int `json:"counts"`
	Width   int            `json:"width,omitempty"`
	Height  int            `json:"height,omitempty"`
	// Fixed: the model takes no other size.
	Fixed  bool     `json:"fixed,omitempty"`
	Labels []string `json:"labels,omitempty"`
}

// AIOwnModel is what the user says about a draft. Empty Color, Letterbox and
// Scale take what the format usually has.
type AIOwnModel struct {
	Draft     string   `json:"draft"`
	Name      string   `json:"name"`
	Format    string   `json:"format"`
	Width     int      `json:"width"`
	Height    int      `json:"height"`
	Labels    []string `json:"labels"`
	Detect    []string `json:"detect,omitempty"` // empty: all labels
	Color     string   `json:"color,omitempty"`
	Letterbox string   `json:"letterbox,omitempty"`
	Scale     int      `json:"scale,omitempty"`
	Threshold float64  `json:"threshold,omitempty"`
}

// AIDraftTryParams runs the draft on Picture (a JPEG or PNG), else on a
// picture taken from the camera now.
type AIDraftTryParams struct {
	Model    AIOwnModel `json:"model"`
	DeviceID string     `json:"deviceId,omitempty"`
	Channel  int        `json:"channel,omitempty"`
	Picture  []byte     `json:"picture,omitempty"`
}

// AIDraftTryResult is what the model saw. Boxes are x1, y1, x2, y2 as shares
// of the picture; scores are the model's own, from 0.05.
type AIDraftTryResult struct {
	Picture []byte   `json:"picture"` // JPEG
	Seen    []AISeen `json:"seen"`
	Ms      float64  `json:"ms"`
}

type AISeen struct {
	Class string     `json:"class"`
	Score float32    `json:"score"`
	Box   [4]float32 `json:"box"`
}

type AIDraftAddParams struct {
	Model  AIOwnModel `json:"model"`
	Accept bool       `json:"accept"` // as in AIAddPackParams
}

// AIModelExportParams saves a model as a pack (.zip) in Folder.
type AIModelExportParams struct {
	ID     string `json:"id"`
	Folder string `json:"folder"`
}

type AIModelExportResult struct {
	Path string `json:"path"`
}

type AIAddHTTPParams struct {
	Name          string            `json:"name"`
	URL           string            `json:"url"`
	Classes       map[string]string `json:"classes,omitempty"`
	MinConfidence float64           `json:"minConfidence,omitempty"`
	TimeoutMs     int               `json:"timeoutMs,omitempty"`
	Accept        bool              `json:"accept"` // as in AIAddPackParams
}

// AITestResult is the outcome of loading a detector or sending it a test
// frame.
type AITestResult struct {
	OK    bool    `json:"ok"`
	Ms    float64 `json:"ms,omitempty"`
	Error string  `json:"error,omitempty"`
}

// Searching recordings (package ai/scan).
// Local only: not offered to remote sessions through the Hub.
const (
	MethodAISearch            = "ai.search"
	MethodAIScanStatus        = "ai.scan.status"
	MethodAIScanList          = "ai.scan.list"
	MethodAIScanCancel        = "ai.scan.cancel"
	MethodAIScanNotify        = "ai.scan.notify"
	MethodAIAppearancePicture = "ai.appearance.picture"

	// Notifications.
	NotifyAIResult       = "ai.result"        // scan.ResultNotice
	NotifyAIScanProgress = "ai.scan.progress" // scan.Progress, at most 1/s per job
)

type AISearchChannel struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
}

// AISearchParams: kinds "person", "vehicle", "other" (empty: all).
type AISearchParams struct {
	Channels []AISearchChannel `json:"channels"`
	From     time.Time         `json:"from"`
	To       time.Time         `json:"to"`
	Kinds    []string          `json:"kinds,omitempty"`
}

type AIScanJobParams struct {
	JobID string `json:"jobId"`
}

// AIScanNotifyParams asks for (or no longer wants) one Telegram/Zalo/webhook
// message when the scan ends.
type AIScanNotifyParams struct {
	JobID  string `json:"jobId"`
	Notify bool   `json:"notify"`
}

// AIScanNotifyResult: Sent is true when the scan had already ended and the
// message went out at once.
type AIScanNotifyResult struct {
	Sent bool `json:"sent"`
}

type AIScanListResult struct {
	Jobs any `json:"jobs"`
}

type AIAppearanceParams struct {
	ID int64 `json:"id"`
}

// Live search on the Live wall: the core
// analyses the channels from now until the watch stops or the connection
// closes. Results are the ordinary AI events (events.new, source "ai"); the
// client picks those of its channels and kinds. Local only.
const (
	MethodAILiveStart = "ai.live.start"
	MethodAILiveStop  = "ai.live.stop"
	MethodAILiveList  = "ai.live.list"
)

// AILiveStartParams: at most MaxLiveChannels channels.
type AILiveStartParams struct {
	Channels []AISearchChannel `json:"channels"`
	// Kinds are what the search looks for ("person", "vehicle"); empty: both.
	Kinds []string `json:"kinds,omitempty"`
	// Notify sends each match to the notification channels (Telegram, Zalo,
	// webhook) like an alert rule, at most once per LiveNotifyCooldown per
	// camera and kind.
	Notify bool `json:"notify,omitempty"`
}

// MaxLiveChannels bounds one live search: each channel is a stream decoded
// and analysed several times a second.
const MaxLiveChannels = 64

type AILiveStartResult struct {
	WatchID string    `json:"watchId"`
	Since   time.Time `json:"since"`
}

type AILiveStopParams struct {
	WatchID string `json:"watchId"`
}

// AILiveListResult lists the live searches this connection started that are
// still running: a client finds out that one ended (the core restarted).
type AILiveListResult struct {
	WatchIDs []string `json:"watchIds"`
}

// Counts and the overview (package ai/stats). Also
// offered to paired phones with the view permission: it is totals, no
// pictures.
const (
	MethodAIStats = "ai.stats"
	// MethodAICountsAdjust corrects today's in/out counts by hand. This
	// computer only.
	MethodAICountsAdjust = "ai.counts.adjust"
)

// Objects: the people and vehicles that went
// past, newest first, with colours and a thumb each. A search: offered to
// paired phones with the search permission and written to the audit log.
const MethodAIObjectsList = "ai.objects.list"

// AIObjectsListParams: objects first seen between From and To (at most 31
// days, 64 channels). Kinds "person", "vehicle", "object"; Classes "car",
// "motorbike", ...; Colors match a vehicle's body or a person's upper
// clothes, Colors2 a person's lower clothes ("white", "black", "grey",
// "red", "orange", "yellow", "green", "blue", "brown", "purple",
// "unknown"); Dirs "in", "out", "pass"; Confidence the least kept ("high",
// "medium", "low"). Cursor is the Next of the previous page; Limit 1..100
// (default 50).
type AIObjectsListParams struct {
	Channels []AISearchChannel `json:"channels"`
	From     time.Time         `json:"from"`
	To       time.Time         `json:"to"`
	Kinds    []string          `json:"kinds,omitempty"`
	Classes  []string          `json:"classes,omitempty"`
	Colors   []string          `json:"colors,omitempty"`
	Colors2  []string          `json:"colors2,omitempty"`
	// ExactColor: no near colours (by default white also finds silver
	// vehicles and the other way round, marked near).
	ExactColor bool     `json:"exactColor,omitempty"`
	Dirs       []string `json:"dirs,omitempty"`
	Confidence string   `json:"confidence,omitempty"`
	Cursor     string   `json:"cursor,omitempty"`
	Limit      int      `json:"limit,omitempty"`
}

// AIStatsParams asks for counts between From and To. Bucket is "hour"
// (default) or "day"; UTCOffsetMin puts day buckets on the viewer's midnight
// (420 for Vietnam). Classes keeps only these ("person", "car", "motorbike",
// "bus", "truck", "bicycle" or a custom class); empty: all. At most 64
// channels and 400 days.
type AIStatsParams struct {
	Channels     []AISearchChannel `json:"channels"`
	From         time.Time         `json:"from"`
	To           time.Time         `json:"to"`
	Bucket       string            `json:"bucket,omitempty"`
	UTCOffsetMin int               `json:"utcOffsetMin,omitempty"`
	Classes      []string          `json:"classes,omitempty"`
}

// AICountTarget is the number a group should show.
type AICountTarget struct {
	In  int `json:"in"`
	Out int `json:"out"`
}

// AICountsAdjustParams makes a camera show Vehicle and Person (each left
// alone when absent) for the counts since From, the viewer's midnight. Clear
// takes back the corrections made since From instead.
type AICountsAdjustParams struct {
	DeviceID string         `json:"deviceId"`
	Channel  int            `json:"channel"`
	From     time.Time      `json:"from"`
	Vehicle  *AICountTarget `json:"vehicle,omitempty"`
	Person   *AICountTarget `json:"person,omitempty"`
	Clear    bool           `json:"clear,omitempty"`
}

// Rules and violations. Rules are set with
// ai.settings.set (rules), on the Hub's own machine only. Reviewing needs the
// search permission remotely, like other AI results with pictures.
const (
	MethodAIRulesTypes        = "ai.rules.types"
	MethodAIViolationsList    = "ai.violations.list"
	MethodAIViolationsReview  = "ai.violations.review"
	MethodAIViolationsPicture = "ai.violations.picture"
)

// AIRulesTypesResult is the table of rule types: ready ones and the ones
// announced for later (ready false), so the UI builds forms from it.
type AIRulesTypesResult struct {
	Types []rules.Type `json:"types"`
}

// AIViolationsListParams selects violations, newest first. Empty fields
// select everything; Before (an id) pages; Limit is at most 200.
type AIViolationsListParams struct {
	Channels []AISearchChannel `json:"channels,omitempty"`
	From     time.Time         `json:"from,omitzero"`
	To       time.Time         `json:"to,omitzero"`
	Status   string            `json:"status,omitempty"` // "new", "confirmed", "dismissed"
	Types    []string          `json:"types,omitempty"`
	Before   int64             `json:"before,omitempty"`
	Limit    int               `json:"limit,omitempty"`
}

// AIViolationsListResult: Unreviewed counts the rows of the query (all
// pages, any status filter aside) still "new".
type AIViolationsListResult struct {
	Violations []violations.Violation `json:"violations"`
	Unreviewed int                    `json:"unreviewed"`
}

// AIViolationsReviewParams confirms or dismisses one violation ("new" puts
// it back). Note is at most 500 characters.
type AIViolationsReviewParams struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
	Note   string `json:"note,omitempty"`
}

// AIViolationsPictureParams asks for a violation's picture (the answer is a
// SnapshotResult, like events.snapshot).
type AIViolationsPictureParams struct {
	ID int64 `json:"id"`
}

// AI video lab (package ai/lab): the user gives a
// video file or a stream URL and sees what VNVR AI finds in it. Local only:
// it reads files on this computer, so it is never offered to paired phones
// through the Hub.
const (
	MethodAILabOpen    = "ai.lab.open"
	MethodAILabPreview = "ai.lab.preview"
	MethodAILabStart   = "ai.lab.start"
	MethodAILabStop    = "ai.lab.stop"
	MethodAILabStatus  = "ai.lab.status"
	MethodAILabList    = "ai.lab.list"
	MethodAILabCancel  = "ai.lab.cancel"
	MethodAILabClose   = "ai.lab.close"
	MethodAILabResult  = "ai.lab.result"
	MethodAILabFrames  = "ai.lab.frames"
	MethodAILabPicture = "ai.lab.picture"
	MethodAILabSave    = "ai.lab.save"

	// NotifyAILabProgress carries a lab.Status, at most 4/s per job and at
	// every change of state.
	NotifyAILabProgress = "ai.lab.progress"
)

type AILabJobParams struct {
	ID string `json:"id"`
}

// AILabFramesParams: frames between From and To seconds (To 0: the end).
type AILabFramesParams struct {
	ID   string  `json:"id"`
	From float64 `json:"from,omitempty"`
	To   float64 `json:"to,omitempty"`
}

// AILabPictureParams: picture N (0 first sighting, then best, then last)
// of an object.
type AILabPictureParams struct {
	ID     string `json:"id"`
	Object uint64 `json:"object"`
	N      int    `json:"n"`
}

// AILabSaveParams save an export of the lab (CSV or JSON the UI built:
// results, totals, ground truth) as Name in the VNVR media folder's
// "AI lab" folder.
type AILabSaveParams struct {
	Name string `json:"name"` // a file name ending in .csv, .json or .xlsx, or .xml for "devices"
	Text string `json:"text,omitempty"`
	// Data is the file in base64 (an .xlsx workbook).
	Data string `json:"data,omitempty"`
	// Folder: "" for "AI lab", "gates" for "Vehicle log",
	// "scenarios" for "Scenarios", "devices" for "Device lists".
	Folder string `json:"folder,omitempty"`
}

// MaxLabSave bounds one saved export.
const MaxLabSave = 64 << 20

// What is in view on one camera, to draw over its live picture: ai.watch is
// repeated while looking (ai.WatchFor), and ai.tracks notices follow for
// every analysed frame. Only on this computer, not through a Hub.
const (
	MethodAIWatch  = "ai.watch"
	NotifyAITracks = "ai.tracks"
)

// AIWatchParams starts (On) or stops watching one camera.
type AIWatchParams struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
	On       bool   `json:"on"`
}

// AITrackBox is one tracked object, its box normalised x1, y1, x2, y2.
type AITrackBox struct {
	ID    uint64     `json:"id"`
	Class string     `json:"class"`
	Box   [4]float32 `json:"box"`
	// Plate is what its plate reads so far, on a channel that reads plates.
	Plate string `json:"plate,omitempty"`
}

// AITracks is the ai.tracks notice.
type AITracks struct {
	DeviceID string       `json:"deviceId"`
	Channel  int          `json:"channel"`
	Boxes    []AITrackBox `json:"boxes"`
	// At is when the analysed picture reached this computer, in ms since
	// 1970 (package mediaclock); 0: not known.
	At int64 `json:"at,omitempty"`
}
