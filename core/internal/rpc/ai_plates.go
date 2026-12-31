package rpc

import (
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/plate"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/scan"
)

// Plate search. A
// search: offered to paired phones with the search permission and written
// to the audit log.
const MethodAIPlatesSearch = "ai.plates.search"

// The vehicles read live, newest first, for the Monitoring page; not offered
// to paired phones. NotifyAIPlates says there is a new one.
const (
	MethodAIPlatesRecent = "ai.plates.recent"
	NotifyAIPlates       = "ai.plates.changed"
)

// AIPlatesRecentParams: Before continues after the last id of a list;
// ReadOnly leaves out vehicles whose plate could not be read. Limit 1..200
// (default 50).
type AIPlatesRecentParams struct {
	Before   int64 `json:"before,omitempty"`
	ReadOnly bool  `json:"readOnly,omitempty"`
	Limit    int   `json:"limit,omitempty"`
}

// AIPlatesRecentResult: More says older ones follow.
type AIPlatesRecentResult struct {
	Plates []plate.Hit `json:"plates"`
	More   bool        `json:"more,omitempty"`
}

// The plate log: every vehicle kept (30 days), of all cameras, filtered and
// paged; not offered to paired phones.
const MethodAIPlatesLog = "ai.plates.log"

// AIPlatesLogParams: every field is optional and narrows the list. FromTime
// and ToTime ("HH:MM", this computer's time, ToTime included) keep one part of
// each day, over midnight when FromTime is later.
type AIPlatesLogParams struct {
	// Text is any part of the plate, or a pattern with ? and *. Near also
	// finds plates one wrong character or a few look-alikes away.
	Text string `json:"text,omitempty"`
	Near bool   `json:"near,omitempty"`
	// Status is "read" or "unread".
	Status   string    `json:"status,omitempty"`
	DeviceID string    `json:"deviceId,omitempty"`
	Channel  int       `json:"channel,omitempty"`
	Class    string    `json:"class,omitempty"`
	From     time.Time `json:"from,omitzero"`
	To       time.Time `json:"to,omitzero"`
	FromTime string    `json:"fromTime,omitempty"`
	ToTime   string    `json:"toTime,omitempty"`
	// List is "yes" (in the vehicle list) or "no"; Group is one of its groups.
	List   string `json:"list,omitempty"`
	Group  string `json:"group,omitempty"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

// AIPlatesLogResult is one page, newest first, how many match, and the counts
// of everything kept.
type AIPlatesLogResult = plate.LogPage

// Plate classes (what a background colour means: Vietnam red military,
// blue state, white private, yellow service). get is a read (remote:
// search permission); set only on this computer, audited.
const (
	MethodAIPlateClassesGet = "ai.plates.classes.get"
	MethodAIPlateClassesSet = "ai.plates.classes.set"
)

// AIPlateClassesResult is the classes in effect, the presets to pick from
// and the colours a class can use.
type AIPlateClassesResult struct {
	plate.Classes
	// Effective are the classes applied (the preset's or the custom ones).
	Effective []plate.Class  `json:"effective"`
	Presets   []plate.Preset `json:"presets"`
	Colors    []string       `json:"colors"`
}

// AIPlateQuery is the plate looked for. Mode is "exact", "prefix",
// "fuzzy" (default: weighted edit distance with look-alike characters
// cheaper) or "pattern" ("?" one character, "*" any). Text is normalised
// (upper case, A–Z 0–9, Đ→D). MaxDistance limits fuzzy matches (default 1,
// at most 2).
type AIPlateQuery struct {
	Text        string  `json:"text"`
	Mode        string  `json:"mode,omitempty"`
	MaxDistance float64 `json:"maxDistance,omitempty"`
}

// AIPlatesSearchParams: plates of vehicles first seen between From and To
// (at most 31 days, 64 channels). Confidence is the least kept ("high",
// "medium", "low"); empty also returns unreadable plates whose guesses
// match a fuzzy search, marked "unreadable". Limit 1..200 (default 50).
type AIPlatesSearchParams struct {
	Channels   []AISearchChannel `json:"channels"`
	From       time.Time         `json:"from"`
	To         time.Time         `json:"to"`
	Plate      AIPlateQuery      `json:"plate"`
	Confidence string            `json:"confidence,omitempty"`
	// Classes keeps plates of these class ids ("none": in no class);
	// Colors these background colours. With either, Plate may be
	// {"mode": "all"}: every read plate.
	Classes []string `json:"classes,omitempty"`
	Colors  []string `json:"colors,omitempty"`
	Limit   int      `json:"limit,omitempty"`
	// Scan also reads the recordings of this time that were not read yet
	// (at most 7 days and 16 cameras); JobID is its ai.scan job.
	Scan bool `json:"scan,omitempty"`
}

// AIPlatesSearchResult is what was found so far, and the reading of the
// rest.
type AIPlatesSearchResult struct {
	plate.SearchResult
	JobID    string                 `json:"jobId,omitempty"`
	Coverage []scan.ChannelCoverage `json:"coverage,omitempty"`
	// ScanError says why the recordings are not being read.
	ScanError string `json:"scanError,omitempty"`
}

// The result is plate.SearchResult: {results: [{id, objectId, deviceId,
// channel, class, first, last, plate, display, score, confidence, alts,
// match: {mode, distance, edits: [{pos, want, got, kind}], alt},
// plateJpeg, vehicleJpeg}], cameras: [{deviceId, channel, vehicles, read,
// high, readability}], truncated}.
