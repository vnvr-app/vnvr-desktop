package rpc

import (
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/people"
)

// Recognising enrolled people. Only on this
// computer: none of these is in the remote method table. Vectors are never
// part of any answer. Audited, without pictures.
const (
	MethodAIPeopleList       = "ai.people.list"
	MethodAIPeopleAdd        = "ai.people.add"
	MethodAIPeopleRename     = "ai.people.rename"
	MethodAIPeopleRemove     = "ai.people.remove"
	MethodAIPeopleFaceAdd    = "ai.people.face.add"
	MethodAIPeopleFaceRemove = "ai.people.face.remove"
	MethodAIPeopleSeen       = "ai.people.seen"
	MethodAIPeopleReview     = "ai.people.review"

	// MethodAIPeopleRecent lists people who walked past a moment ago and were
	// not recognised, with why; MethodAIPeopleLearn says who one of them was.
	MethodAIPeopleRecent = "ai.people.recent"
	MethodAIPeopleLearn  = "ai.people.learn"

	// MethodAIPeopleActions sets what happens when a person is recognised;
	// MethodAIPeopleActionsTest sends the message once, now.
	MethodAIPeopleActions     = "ai.people.actions.set"
	MethodAIPeopleActionsTest = "ai.people.actions.test"

	// MethodAIPeopleAutoLearn toggles the temporary Home Auto-Learn window
	// (hours 1..72 with agreed=true; 0 locks and stops auto-discovery).
	MethodAIPeopleAutoLearn = "ai.people.autolearn.set"

	// NotifyAIPeople: somebody was seen, or the memory changed; the UI
	// loads again.
	NotifyAIPeople = "ai.people.changed"
)

// AIPeopleList is the memory. Available is false without the face models.
type AIPeopleList struct {
	People         []people.Person `json:"people"`
	Review         int             `json:"review"` // sightings waiting for an answer
	Available      bool            `json:"available"`
	MaxPeople      int             `json:"maxPeople"`
	MaxFaces       int             `json:"maxFaces"`
	GoodFaces      int             `json:"goodFaces"`
	AutoLearnUntil string          `json:"autoLearnUntil,omitempty"`
	BodyProfiles   int             `json:"bodyProfiles,omitempty"`
}

// AIPeopleAutoLearnParams starts (hours 1..72, agreed=true) or locks (hours=0)
// automatic family discovery from cameras with Known People enabled.
type AIPeopleAutoLearnParams struct {
	Hours  int  `json:"hours"`
	Agreed bool `json:"agreed,omitempty"`
}

// AIPeopleAddParams: Agreed says the person, or a child's parent, agreed to
// be recognised; it must be true.
type AIPeopleAddParams struct {
	Name   string `json:"name"`
	Agreed bool   `json:"agreed"`
}

// AIPersonParams names a person.
type AIPersonParams struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// AIFaceAddParams adds a picture (JPEG or PNG, base64).
type AIFaceAddParams struct {
	PersonID string `json:"personId"`
	Data     []byte `json:"data"`
}

// AIFaceAddResult: Face is set when the picture was kept. Otherwise Reason
// says why not: "no_face", "many_faces", "small", "turned", "dark",
// "bright" or "blurred". Like names another enrolled person this one looks
// alike (the likely mix-up); the picture is kept all the same.
type AIFaceAddResult struct {
	Face   *people.Face `json:"face,omitempty"`
	Reason string       `json:"reason,omitempty"`
	Like   string       `json:"like,omitempty"`
	// Unlike: far from the person's other pictures; maybe somebody else.
	Unlike bool `json:"unlike,omitempty"`
}

// AIFaceIDParams names an enrolled picture.
type AIFaceIDParams struct {
	ID int64 `json:"id"`
}

// AIPeopleSeenParams filters the log: Review only what waits for an answer.
type AIPeopleSeenParams struct {
	Review   bool   `json:"review,omitempty"`
	PersonID string `json:"personId,omitempty"`
	Before   int64  `json:"before,omitempty"`
	Limit    int    `json:"limit,omitempty"`
}

// AIPeopleSeen is the log, newest first.
type AIPeopleSeen struct {
	Seen   []people.Seen `json:"seen"`
	Review int           `json:"review"`
}

// AIPeopleReviewParams answers a sighting. Learn also adds its picture to
// the person's memory (only with Right).
type AIPeopleReviewParams struct {
	ID    int64 `json:"id"`
	Right bool  `json:"right"`
	Learn bool  `json:"learn,omitempty"`
}

// AIPasser is somebody who walked past without being recognised. It is kept
// in memory only, for AIRecentMinutes at most. Why is "no_face", "small",
// "turned", "near" (a little like Like, not enough) or "nobody".
type AIPasser struct {
	ID       int64     `json:"id"`
	DeviceID string    `json:"deviceId"`
	Channel  int       `json:"channel"`
	At       time.Time `json:"at"`
	Picture  []byte    `json:"picture,omitempty"`
	Why      string    `json:"why"`
	LikeID   string    `json:"likeId,omitempty"`
	Score    float64   `json:"score,omitempty"`
	Looks    int       `json:"looks"`
	Found    int       `json:"found"`
	Eyes     float64   `json:"eyes,omitempty"`
	Turn     float64   `json:"turn,omitempty"`
}

// AIRecentMinutes is how long an AIPasser is kept.
const AIRecentMinutes = 30

// AIPeopleRecent is newest first.
type AIPeopleRecent struct {
	Recent  []AIPasser `json:"recent"`
	Minutes int        `json:"minutes"`
}

// AIPeopleLearnParams: the passer ID is PersonID; their face is remembered.
type AIPeopleLearnParams struct {
	ID       int64  `json:"id"`
	PersonID string `json:"personId"`
}

// AIPeopleActionsParams: the test uses Actions as given, not as stored.
type AIPeopleActionsParams struct {
	ID      string         `json:"id"`
	Actions people.Actions `json:"actions"`
}

// AIPeopleActionsTestResult names the providers the test went to ("telegram",
// "zalo", "webhook"); empty: none is set up.
type AIPeopleActionsTestResult struct {
	Sent []string `json:"sent"`
}
