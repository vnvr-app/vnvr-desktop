package rpc

import "time"

// Recording on this computer, in parallel with the recorder (NVR).
const (
	MethodRecordingConfigGet   = "recording.config.get"
	MethodRecordingConfigSet   = "recording.config.set"
	MethodRecordingSettingsGet = "recording.settings.get"
	MethodRecordingSettingsSet = "recording.settings.set"
	MethodRecordingList        = "recording.list"
	MethodRecordingOpen        = "recording.open"
)

// RecordingConfig is the recording folder, the disk policy and the disk.
type RecordingConfig struct {
	// Enabled is the master switch, off by default.
	Enabled        bool   `json:"enabled"`
	Dir            string `json:"dir"`
	RetentionDays  int    `json:"retentionDays"`
	MinFreePercent int    `json:"minFreePercent"`
	// Read-only: the disk holding Dir and VNVR's use of it.
	Free   uint64 `json:"free"`
	Total  uint64 `json:"total"`
	Used   int64  `json:"used"`
	Paused bool   `json:"paused,omitempty"`
	// Channels is how many channels are set to record.
	Channels int `json:"channels"`
	// KeepAwake: the computer is being kept from sleeping (a channel records).
	KeepAwake bool `json:"keepAwake"`
	// Background says how the core keeps running: "service" (Windows
	// service), "login" (starts at login on macOS) or "app" (while the app
	// is open; it is left running when the app quits while Enabled).
	Background string `json:"background"`
}

// RecordingConfigSetParams changes the folder or policy; omitted fields keep
// their value.
type RecordingConfigSetParams struct {
	Enabled        *bool   `json:"enabled,omitempty"`
	Dir            *string `json:"dir,omitempty"`
	RetentionDays  *int    `json:"retentionDays,omitempty"`
	MinFreePercent *int    `json:"minFreePercent,omitempty"`
}

// RecordingSettings is one channel's recording on this computer.
type RecordingSettings struct {
	Enabled bool   `json:"enabled"`
	Stream  string `json:"stream"` // "main" or "sub"
	// Mode is "continuous", "schedule" or "events".
	Mode string `json:"mode"`
	// Schedule is 168 characters, one per hour from Monday 00:00 to Sunday
	// 24:00 in the computer's local time: '-' off, 'c' continuous, 'e'
	// events only. Used when Mode is "schedule".
	Schedule string `json:"schedule"`
	// EventKinds start event recording (events.list kinds).
	EventKinds  []string `json:"eventKinds"`
	PreSeconds  int      `json:"preSeconds"`  // 0–30
	PostSeconds int      `json:"postSeconds"` // 0–120
	// State is "off", "starting", "recording", "retrying", "paused",
	// "waiting" (events only, no event now) or "idle" (off this hour by the
	// schedule).
	State   string `json:"state"`
	Error   string `json:"error,omitempty"`
	Bitrate int64  `json:"bitrate,omitempty"`
}

// RecordingSettingsSetParams turns recording on or off for a channel. The
// optional fields keep their current value when omitted.
type RecordingSettingsSetParams struct {
	DeviceID    string    `json:"deviceId"`
	Channel     int       `json:"channel"`
	Enabled     bool      `json:"enabled"`
	Stream      string    `json:"stream,omitempty"`
	Mode        string    `json:"mode,omitempty"`
	Schedule    *string   `json:"schedule,omitempty"`
	EventKinds  *[]string `json:"eventKinds,omitempty"`
	PreSeconds  *int      `json:"preSeconds,omitempty"`
	PostSeconds *int      `json:"postSeconds,omitempty"`
}

// RecordingListParams asks for the files of a channel overlapping [from, to).
type RecordingListParams struct {
	DeviceID string    `json:"deviceId"`
	Channel  int       `json:"channel"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
}

// RecordingFile is one recorded file.
type RecordingFile struct {
	ID     int64     `json:"id"`
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
	Size   int64     `json:"size"`
	Stream string    `json:"stream"`
	// Trigger is "continuous" or "event" (recorded around events).
	Trigger string `json:"trigger"`
}

type RecordingListResult struct {
	Files []RecordingFile `json:"files"`
}

type RecordingOpenParams struct {
	ID int64 `json:"id"`
}

// RecordingOpenResult is a URL the webview's video element can play (Range
// requests, valid for an hour).
type RecordingOpenResult struct {
	URL  string `json:"url"`
	Mime string `json:"mime"`
}
