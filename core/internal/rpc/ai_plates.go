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
