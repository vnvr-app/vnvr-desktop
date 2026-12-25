// Package proto is the wire protocol between vnvr-core and vnvr-ai.
//
// vnvr-ai listens on 127.0.0.1 and prints "listening <addr>" on stdout. The
// core opens one TCP connection per channel. It writes one Hello as a JSON
// line, then the channel's video as fragmented MP4 (go2rtc's stream.mp4) for
// as long as the channel is analysed. vnvr-ai answers on the same connection
// with Message JSON lines. Either side closes the connection to stop.
//
// The same protocol can later run between a Hub and a separate AI machine
// in the LAN; only the transport changes.
package proto

import (
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/rules"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

// Version is the protocol version in Hello.V.
const Version = 1

// MaxLine bounds one JSON line (a Message carries a JPEG of at most 640 px).
const MaxLine = 4 << 20

// TokenEnv is the environment variable that hands vnvr-ai the secret every
// Hello must carry, so other local programs cannot use the sidecar.
const TokenEnv = "VNVR_AI_TOKEN"

// Hello opens a channel connection.
type Hello struct {
	V       int    `json:"v"`
	Token   string `json:"token"`
	Channel string `json:"channel"` // a label for logs, e.g. the stream name
	FPS     int    `json:"fps"`     // frames analysed per second (1..15)
	// Clock "wall" stamps frames with the time they are decoded (live);
	// "media" counts from Start at FPS (files, tests).
	Clock string    `json:"clock,omitempty"`
	Start time.Time `json:"start,omitzero"`
	// Format of the video after the hello: "mp4" (default, decoded by
	// ffmpeg) or "ppm" (raw frames, for tests).
	Format string `json:"format,omitempty"`
	// Speed (scans of recordings, "media" clock): the video plays this many
	// times faster than real time and its timestamps were divided by Speed
	// (rtspscale retiming), so FPS frames per stream second are FPS/Speed
	// per second of recording. 0 or 1: real time.
	Speed int `json:"speed,omitempty"`
	// End ("media" clock): stop when the recording time reaches End; the
	// sidecar then ends every appearance and sends "done".
	End time.Time `json:"end,omitzero"`
	// Filter is the channel's detection filter; nil
	// lets every class through anywhere in the frame.
	Filter *zone.Filter `json:"filter,omitempty"`
	// Rules are the channel's rules, run after the
	// tracker; they point at Filter's zones. Older sidecars ignore them.
	Rules []rules.Spec `json:"rules,omitempty"`
	// Plates reads the plates of vehicle tracks: the
	// video should be the main stream, decoded up to 1920 px. Ignored by a
	// sidecar without the plate models (its ready line says so).
	Plates bool `json:"plates,omitempty"`
	// People are the enrolled people to recognise on this channel; like Plates it needs the main stream and
	// the face models.
	People []Person `json:"people,omitempty"`
	// Embed asks for the vector of the face in this picture (JPEG or PNG)
	// instead of analysing video: one "embedding" line is the answer.
	Embed []byte `json:"embed,omitempty"`
	// Path ("media" clock, AI video lab): the
	// sidecar decodes this local file itself, every frame kept, instead of
	// reading video from the connection. The core picks and checks it.
	Path string `json:"path,omitempty"`
	// Lab adds a "frame" line per analysed frame and pictures of each
	// object (AI video lab). Never set for a camera.
	Lab bool `json:"lab,omitempty"`
	// Tracks asks for a "tracks" line every analysed frame, to draw over
	// the live picture.
	Tracks bool `json:"tracks,omitempty"`
}

// Person is somebody enrolled. The core keeps names; the sidecar only gets
// an id and vectors.
type Person struct {
	ID      string      `json:"id"`
	Vectors [][]float32 `json:"vectors"`
	// Not are faces that are not this person (face.Person.Not).
	Not [][]float32 `json:"not,omitempty"`
}

// Embedding answers Hello.Embed. Faces is how many were found; the other
// fields describe the biggest one.
type Embedding struct {
	Model    string    `json:"model"`
	Faces    int       `json:"faces"`
	Vector   []float32 `json:"vector,omitempty"`
	Eyes     float64   `json:"eyes,omitempty"`  // pixels between the eyes
	Turn     float64   `json:"turn,omitempty"`  // 0 facing the camera, 1 profile
	Sharp    float64   `json:"sharp,omitempty"` // variance of the Laplacian
	Light    float64   `json:"light,omitempty"` // mean brightness, 0..255
	Portrait []byte    `json:"portrait,omitempty"`
}

// Message types.
const (
	TypeReady   = "ready"
	TypeStart   = "start"
	TypePicture = "picture"
	TypeEnd     = "end"
	TypeStats   = "stats"
	TypeError   = "error"
	// TypeTracks is what is in view now (Hello.Tracks): Boxes, at Start.
	TypeTracks = "tracks"
	// TypeDone ends a "media" clock channel: End is the recording time
	// reached (the last analysed frame), Frames how many were analysed.
	TypeDone = "done"
	// TypeObject is one finished track: sent
	// when the track ends, once, for counting and search. Key is the track
	// id, Start and End its first and last sighting, Dir "in", "out" or
	// "pass", Crossings the counting lines it crossed. Parked vehicles and
	// people riding a two-wheeler are not sent. Older cores ignore it.
	TypeObject = "object"
	// TypeViolation is a rule's finding: Rule, RuleType,
	// Key (the track, 0 for a crowd), Class, Start (the condition began),
	// At, Zone, Detail (the rule's measurements), Box and JPEG (the whole
	// frame at At, unaltered). Older cores ignore it.
	TypeViolation = "violation"
	// TypePerson says who a person walking past is (Hello.People): Key the
	// track, Person the enrolled id, Confidence "sure" (sent as soon as it
	// is known) or "maybe" (when they left), Score, At, JPEG the face.
	// At most one per track.
	TypePerson = "person"
	// TypePasser is somebody who left without being recognised: At, JPEG
	// the clearest face (none when no face was seen), Person and Score who
	// they were most like, and how well they were seen (FaceLooks,
	// FaceFound, FaceEyes, FaceTurn). The core keeps it in memory for a
	// short while, to tell the user why nobody was named.
	TypePasser = "passer"
	// TypeEmbedding answers Hello.Embed, in Embedding.
	TypeEmbedding = "embedding"
	// TypeFrame (Hello.Lab only) is one analysed frame's tracks, in Frame.
	TypeFrame = "frame"
)

// Directions of an object.
const (
	DirIn   = "in"
	DirOut  = "out"
	DirPass = "pass"
)

// Crossing is one counting line a track crossed.
type Crossing struct {
	Line string    `json:"line"` // the line's zone id
	Dir  string    `json:"dir"`  // DirIn or DirOut
	At   time.Time `json:"at"`
}

// PlateAlt is another read of a plate, with the share of reads that gave it.
type PlateAlt struct {
	Text  string  `json:"text"`
	Score float64 `json:"score"`
}

// TrackBox is one tracked object in view.
type TrackBox struct {
	ID    uint64     `json:"id"`
	Class string     `json:"class"`
	Box   [4]float32 `json:"box"` // normalised x1, y1, x2, y2
}

// Message is one line from vnvr-ai.
type Message struct {
	Type string `json:"type"`

	// ready
	Provider string `json:"provider,omitempty"` // "coreml", "cpu" or "http" (a plugin)
	Model    string `json:"model,omitempty"`    // the detector's name
	// PlateModel names the plate models when the sidecar can read plates
	// and the hello asked for it; empty otherwise.
	PlateModel string `json:"plateModel,omitempty"`

	// FaceModel is the same for recognising people.
	FaceModel string `json:"faceModel,omitempty"`

	// start, picture, end
	Key      uint64    `json:"key,omitempty"`
	Kind     string    `json:"kind,omitempty"`  // "person", "vehicle" or "object" (a custom class)
	Class    string    `json:"class,omitempty"` // "person", "car", "motorcycle", ... or the custom class's name
	Start    time.Time `json:"start,omitzero"`
	End      time.Time `json:"end,omitzero"`
	MaxCount int       `json:"maxCount,omitempty"`
	Score    float32   `json:"score,omitempty"`
	// Zones (start only) are the ids of the channel's zones the appearance
	// began in; empty when the channel has no zones.
	Zones []string `json:"zones,omitempty"`
	// JPEG is the event picture (the frame, unaltered), when it changed.
	JPEG []byte `json:"jpeg,omitempty"`

	// object (also Key, Kind, Class, Start, End, Score; JPEG is the
	// object's thumb, cut from its best frame)
	Dir       string     `json:"dir,omitempty"`
	Crossings []Crossing `json:"crossings,omitempty"`
	// Color is a vehicle's body or a person's upper clothes, Color2 a
	// person's lower clothes (package ai/color names; "unknown" in
	// infrared). Confidence is "high", "medium" or "low".
	Color      string `json:"color,omitempty"`
	Color2     string `json:"color2,omitempty"`
	Confidence string `json:"confidence,omitempty"`

	// violation (also Key, Class, Start, JPEG)
	Rule     string         `json:"rule,omitempty"`
	RuleType string         `json:"ruleType,omitempty"`
	RuleName string         `json:"ruleName,omitempty"`
	At       time.Time      `json:"at,omitzero"`
	Zone     string         `json:"zone,omitempty"`
	Detail   map[string]any `json:"detail,omitempty"`
	Box      []float64      `json:"box,omitempty"` // normalised x1, y1, x2, y2

	// Plate fields (a vehicle of a channel that reads plates): Plate is the voted plate, normalised ("30E23510"), empty when
	// it could not be read; PlateConfidence "high", "medium", "low" or
	// "unreadable"; PlateAlts other reads; PlateJPEG the best plate crop;
	// PlateLooks how often the plate was looked for. JPEG is then the
	// vehicle in that frame, unless another thumb is set. No plate fields:
	// the track was never looked at (too small, plates off).
	Plate           string     `json:"plate,omitempty"`
	PlateConfidence string     `json:"plateConfidence,omitempty"`
	PlateScore      float64    `json:"plateScore,omitempty"`
	PlateAlts       []PlateAlt `json:"plateAlts,omitempty"`
	PlateJPEG       []byte     `json:"plateJpeg,omitempty"`
	PlateLooks      int        `json:"plateLooks,omitempty"`
	// PlateColor is the plate's background colour (white, yellow, blue,
	// red, green, black; "unknown" in infrared).
	PlateColor string `json:"plateColor,omitempty"`

	// JPEGs (object, Hello.Lab only) are a few crops of the object: its
	// first sighting, its best one and its last one, unaltered.
	JPEGs [][]byte `json:"jpegs,omitempty"`

	// tracks (Hello.Tracks only)
	Boxes []TrackBox `json:"boxes,omitempty"`

	// frame (Hello.Lab only)
	Frame *Frame `json:"frame,omitempty"`

	// stats
	Frames   int     `json:"frames,omitempty"`   // analysed since the last stats
	Dropped  int     `json:"dropped,omitempty"`  // decoded but skipped (detector busy)
	DetectMs float64 `json:"detectMs,omitempty"` // mean detector time
	// PlateLooks plates were looked for since the last stats, PlateMs the
	// mean time of a look (detector + OCR).
	PlateMs float64 `json:"plateMs,omitempty"`

	// FaceLooks people were looked at since the last stats and FaceFound
	// usable faces seen, with their mean FaceEyes (pixels between the eyes)
	// and FaceTurn: how good this camera's view of faces is. FaceMs is the
	// mean time of a look.
	FaceLooks int     `json:"faceLooks,omitempty"`
	FaceFound int     `json:"faceFound,omitempty"`
	FaceEyes  float64 `json:"faceEyes,omitempty"`
	FaceTurn  float64 `json:"faceTurn,omitempty"`
	FaceMs    float64 `json:"faceMs,omitempty"`

	// person
	Person string `json:"person,omitempty"`

	Embedding *Embedding `json:"embedding,omitempty"`

	// error
	Message string `json:"message,omitempty"`
}

// Frame is one analysed frame of a lab run: when, its size, and the tracks
// the channel's filter kept, with boxes normalised to 0..1.
type Frame struct {
	T           time.Time    `json:"t"`
	W           int          `json:"w"`
	H           int          `json:"h"`
	Tracks      []FrameTrack `json:"tracks"`
	CameraMoved bool         `json:"cameraMoved,omitempty"`
}

// FrameTrack is one track in a Frame.
type FrameTrack struct {
	ID    uint64     `json:"id"`
	Class string     `json:"class"`
	Score float32    `json:"score"`
	Box   [4]float32 `json:"box"` // x1, y1, x2, y2 in 0..1
	Lost  bool       `json:"lost,omitempty"`
}
