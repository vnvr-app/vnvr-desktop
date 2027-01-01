// Package outage watches what peace of mind rests on: devices that stop
// answering, cameras a recorder no longer gets a picture from, recording on
// this computer that stops and its disk. It runs on this computer alone.
//
// It waits before it says anything (Config.WaitSec), puts what was lost
// together into one message, says so when it is back and for how long it was
// away, and goes quiet about something that keeps dropping. Every outage is a
// row in the store, so a restart in the middle of one neither repeats the
// message nor forgets the return.
package outage

import (
	"errors"
	"regexp"
	"slices"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// Kinds of outages (store.Outage.Kind).
const (
	KindDevice    = "device"    // a device does not answer
	KindCamera    = "camera"    // a recorder gets no picture from a camera
	KindRecording = "recording" // a camera is not recorded on this computer
	KindDiskFull  = "diskFull"  // recording stopped for lack of space
	KindDiskAway  = "diskAway"  // the recording folder cannot be reached
	KindVNVR      = "vnvr"      // VNVR itself was not running
)

// Reasons an outage ended other than by coming back, and why VNVR was away.
const (
	ReasonRemoved = "removed" // the user removed the device or camera
	ReasonOff     = "off"     // the user stopped watching it
	ReasonStopped = "stopped" // VNVR was closed in order
	ReasonSleep   = "sleep"   // the computer slept
)

const (
	// SettingKey holds Config.
	SettingKey = "outages.config"
	seenKey    = "outages.seen"
	aliveKey   = "outages.alive"

	DefaultWait = 120
	minWait     = 60
	maxWait     = 3600
)

// ErrInvalid: settings out of range.
var ErrInvalid = errors.New("invalid outage settings")

// Ref names a camera of a device.
type Ref struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
}

// Target is one chat of an account (a notify identity). The account "webhook"
// has no chat.
type Target struct {
	Account string `json:"account"`
	Chat    string `json:"chat,omitempty"`
}

// webhook is notify.WebhookID.
const webhook = "webhook"

// Config is what the user chose. What is not watched is listed, so a device
// added later is watched.
type Config struct {
	Enabled bool `json:"enabled"`
	// WaitSec is how long something must be lost before it counts.
	WaitSec int `json:"waitSec"`
	// Send sends messages; the history and the notification centre work
	// without.
	Send bool `json:"send"`
	// To are the chats that get them. Nobody is chosen for the user: with
	// Send there is at least one, and a chat linked later is not added.
	To []Target `json:"to"`
	// Quiet hours hold messages back; one message at the end sums them up.
	QuietStart string `json:"quietStart,omitempty"`
	QuietEnd   string `json:"quietEnd,omitempty"`
	// OffDevices and OffCameras are not watched.
	OffDevices []string `json:"offDevices"`
	OffCameras []Ref    `json:"offCameras"`
}

// Default watches everything and sends no messages until the user says so.
func Default() Config {
	return Config{Enabled: true, WaitSec: DefaultWait, To: []Target{}, OffDevices: []string{}, OffCameras: []Ref{}}
}

var clockRE = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// Normalize checks c.
func (c *Config) Normalize() error {
	if c.WaitSec == 0 {
		c.WaitSec = DefaultWait
	}
	if c.WaitSec < minWait || c.WaitSec > maxWait || len(c.To) > 100 || len(c.OffDevices) > 5000 || len(c.OffCameras) > 20000 {
		return ErrInvalid
	}
	if (c.QuietStart == "") != (c.QuietEnd == "") || c.QuietStart != "" && (!clockRE.MatchString(c.QuietStart) || !clockRE.MatchString(c.QuietEnd)) {
		return ErrInvalid
	}
	if c.To == nil {
		c.To = []Target{}
	}
	for i, x := range c.To {
		if x.Account == "" || (x.Chat == "") != (x.Account == webhook) || slices.Contains(c.To[:i], x) {
			return ErrInvalid
		}
	}
	if c.Send && len(c.To) == 0 {
		return ErrInvalid
	}
	if c.OffDevices == nil {
		c.OffDevices = []string{}
	}
	if c.OffCameras == nil {
		c.OffCameras = []Ref{}
	}
	return nil
}

func (c Config) offDevice(id string) bool { return slices.Contains(c.OffDevices, id) }

func (c Config) offCamera(id string, ch int) bool {
	return slices.Contains(c.OffCameras, Ref{id, ch})
}

func (c Config) quiet(t time.Time) bool {
	a, b := c.QuietStart, c.QuietEnd
	if a == "" || a == b {
		return false
	}
	cur := t.Format("15:04")
	if a < b {
		return cur >= a && cur < b
	}
	return cur >= a || cur < b
}

// What a batch tells.
const (
	TellLost     = "lost"
	TellBack     = "back"
	TellUnstable = "unstable" // keeps dropping: nothing more until it is steady
	TellSteady   = "steady"
)

// Batch is one message: everything lost, or back, at about the same time.
type Batch struct {
	Tell  string
	Items []store.Outage
	// All: no device answers, so the cause is likely close to this computer.
	All     bool
	Machine string // this computer's name
	Wait    time.Duration
}
