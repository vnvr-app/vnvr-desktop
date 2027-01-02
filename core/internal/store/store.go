// Package store persists devices and settings (SQLite, pure Go driver).
// Passwords are not stored here: they live in the vault.
package store

import (
	"context"
	"errors"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

var ErrNotFound = errors.New("not found")

type Store interface {
	ListDevices(ctx context.Context) ([]model.Device, error)
	GetDevice(ctx context.Context, id string) (*model.Device, error)
	PutDevice(ctx context.Context, d model.Device) error
	DeleteDevice(ctx context.Context, id string) error
	// SetDeviceEventsOff turns the device's own events off or on. PutDevice
	// does not change that of a device already stored.
	SetDeviceEventsOff(ctx context.Context, id string, off bool) error
	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
	Close() error

	// PutEvent stores a new event, or sets the end of the stored event with
	// the same device, channel, kind, raw code and start. It returns the
	// event as stored, with its id.
	PutEvent(ctx context.Context, e model.Event) (model.Event, error)
	// ListEvents returns the events that match q, newest first.
	ListEvents(ctx context.Context, q EventQuery) ([]model.Event, error)
	// SetEventSnapshot records that a picture of event id is stored.
	SetEventSnapshot(ctx context.Context, id int64) error
	// GetEvent returns one event, or ErrNotFound.
	GetEvent(ctx context.Context, id int64) (model.Event, error)
	// DeleteEventsBefore removes events that started before t.
	DeleteEventsBefore(ctx context.Context, t time.Time) (int64, error)
	// EndOpenEvents ends at t every event that has no end (after a restart,
	// nobody will end them otherwise).
	EndOpenEvents(ctx context.Context, t time.Time) error
	// EndDeviceEvents ends at t the events the device itself raised and that
	// have no end, and returns their ids.
	EndDeviceEvents(ctx context.Context, deviceID string, t time.Time) ([]int64, error)
}

// EventQuery filters ListEvents. Zero fields do not filter.
type EventQuery struct {
	DeviceID string
	Channel  int
	Kind     model.EventKind
	// Source is model.SourceAI, or "device" for events from devices
	// (stored with an empty source); empty does not filter.
	Source   string
	From, To time.Time // start in [From, To)
	Limit    int       // at most this many (0: no limit)
}

// Recording is one file recorded on this computer.
type Recording struct {
	ID       int64
	DeviceID string
	Channel  int
	Stream   string // "main" or "sub"
	Path     string // absolute
	Start    time.Time
	End      time.Time
	Size     int64
	// Trigger is "continuous" or "event" (recorded around events).
	Trigger string
}

// RecordingQuery selects recordings that overlap [From, To).
type RecordingQuery struct {
	DeviceID    string
	Channel     int
	From, To    time.Time
	OldestFirst bool
	Limit       int
	// Under selects files whose path starts with it.
	Under string
}

// Recordings is the index of files recorded on this computer (SQLite has it).
type Recordings interface {
	AddRecording(ctx context.Context, r Recording) (int64, error)
	UpdateRecording(ctx context.Context, id int64, end time.Time, size int64) error
	// ListRecordings returns recordings overlapping the range, oldest first.
	ListRecordings(ctx context.Context, q RecordingQuery) ([]Recording, error)
	GetRecording(ctx context.Context, id int64) (Recording, error)
	DeleteRecording(ctx context.Context, id int64) error
	RecordingsSize(ctx context.Context) (int64, error)
}

// AlertRules stores per-camera alert rules (SQLite has it).
type AlertRules interface {
	ListAlertRules(ctx context.Context) ([]AlertRule, error)
	PutAlertRule(ctx context.Context, r AlertRule) error
	DeleteAlertRule(ctx context.Context, deviceID string, channel int) error
}
