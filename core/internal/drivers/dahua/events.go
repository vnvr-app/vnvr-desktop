package dahua

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/evstream"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

var _ drivers.EventSource = Driver{}

// eventsPath asks for every event code with a heartbeat every 5 s. The
// brackets go unescaped: that is how the device documents (and parses) it.
const eventsPath = "/cgi-bin/eventManager.cgi?action=attach&codes=[All]&heartbeat=5"

// eventsIdle is how long the stream may stay silent (heartbeats every 5 s).
const eventsIdle = 30 * time.Second

// Events implements drivers.EventSource with eventManager.cgi?action=attach,
// a multipart stream whose parts hold lines such as
// "Code=VideoMotion;action=Start;index=0" (index is the 0-based channel).
func (Driver) Events(ctx context.Context, t drivers.Target, emit func(model.Event)) error {
	resp, body, err := evstream.Open(ctx, t, httpauth.BaseURL(t, 80)+eventsPath, eventsIdle)
	if err != nil {
		return err
	}
	if body == nil {
		if err := check(resp); err != nil {
			return err
		}
		return drivers.ErrUnsupported
	}
	defer body.Close()
	tr := drivers.NewEventTracker(emit, 0)
	defer tr.Close()
	err = readEvents(body, tr)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil {
		err = errors.New("dahua: event stream ended")
	}
	return err
}

// readEvents feeds every event line of r to tr until r ends.
func readEvents(r io.Reader, tr *drivers.EventTracker) error {
	return evstream.Lines(r, func(line []byte) error {
		if !bytes.HasPrefix(line, []byte("Code=")) {
			return nil // boundaries, part headers, "Heartbeat", data={...} lines
		}
		ev, ok := parseEventLine(string(line))
		if !ok {
			return nil
		}
		switch ev.action {
		case "start":
			tr.Active(ev.channel, ev.kind, ev.code)
		case "stop":
			tr.Inactive(ev.channel, ev.kind, ev.code)
		case "pulse":
			tr.Pulse(ev.channel, ev.kind, ev.code)
		}
		return nil
	})
}

type eventLine struct {
	code    string
	action  string // "start" | "stop" | "pulse"
	channel int    // 1-based; 0 when the event has no index
	kind    model.EventKind
}

// parseEventLine reads "Code=X;action=Start;index=0[;data=...]". It skips
// codes that are bookkeeping rather than events (new file, time sync...).
func parseEventLine(s string) (eventLine, bool) {
	var ev eventLine
	ev.channel = -1
	for part := range strings.SplitSeq(s, ";") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "Code":
			ev.code = strings.TrimSpace(v)
		case "action":
			ev.action = strings.ToLower(strings.TrimSpace(v))
		case "index":
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 && n < maxChannel {
				ev.channel = n + 1
			}
		}
	}
	if ev.code == "" || ignoredCodes[ev.code] {
		return ev, false
	}
	switch ev.action {
	case "start", "stop", "pulse":
	default:
		return ev, false
	}
	if ev.channel < 0 {
		ev.channel = 0
	}
	ev.kind = eventKind(ev.code)
	return ev, true
}

// ignoredCodes are reported on the event stream but are not alarms.
var ignoredCodes = map[string]bool{
	"Heartbeat": true, "NewFile": true, "TimeChange": true, "NTPAdjustTime": true,
	"RtspSessionDisconnect": true, "InterVideoAccess": true, "RecordDelete": true,
	"SystemState": true, "SnapManual": true, "VideoMotionInfo": true, "IntelliFrame": true,
}

// eventKind folds Dahua codes into the common kinds.
func eventKind(code string) model.EventKind {
	switch code {
	case "VideoMotion", "MovingDetection":
		return model.EventMotion
	// The recorder's or camera's own AI (SMD, face and body detection).
	case "SmartMotionHuman", "HumanTrait", "FaceDetection":
		return model.EventPerson
	case "SmartMotionVehicle":
		return model.EventVehicle
	case "CrossLineDetection", "CrossLineCount":
		return model.EventLine
	case "CrossRegionDetection", "WanderDetection":
		return model.EventIntrusion
	// NetMonitorAbort: a camera of the recorder dropped off its network.
	case "VideoLoss", "NetMonitorAbort":
		return model.EventVideoLoss
	case "VideoBlind", "VideoAbnormalDetection", "SceneChange", "VideoUnFocus":
		return model.EventTamper
	}
	return model.EventOther
}
