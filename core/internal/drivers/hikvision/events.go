package hikvision

import (
	"bytes"
	"context"
	"encoding/xml"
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

const alertStreamPath = "/ISAPI/Event/notification/alertStream"

const (
	// eventsIdle is how long the stream may stay silent. Devices send a
	// "videoloss inactive" heartbeat about every 10 s. [CẦN KIỂM CHỨNG]
	eventsIdle = 90 * time.Second
	// activeIdle ends an event that stops being repeated: ISAPI repeats
	// "active" about every second while motion goes on, and many firmwares
	// never send "inactive". [CẦN KIỂM CHỨNG]
	activeIdle = 6 * time.Second
)

// Events implements drivers.EventSource with the ISAPI alertStream, a
// multipart stream of EventNotificationAlert XML documents (and, on newer
// firmware, JPEG parts that are skipped).
func (Driver) Events(ctx context.Context, t drivers.Target, emit func(model.Event)) error {
	resp, body, err := evstream.Open(ctx, t, httpauth.BaseURL(t, 80)+alertStreamPath, eventsIdle)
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
	tr := drivers.NewEventTracker(emit, activeIdle)
	defer tr.Close()
	err = readAlerts(body, tr)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil {
		err = errors.New("hikvision: event stream ended")
	}
	return err
}

// alert is the part of EventNotificationAlert the driver uses.
type alert struct {
	ChannelID    string `xml:"channelID"`
	DynChannelID string `xml:"dynChannelID"`
	EventType    string `xml:"eventType"`
	EventState   string `xml:"eventState"`
	// AcuSense devices say what set the alarm off: human, vehicle or both.
	Targets    []string `xml:"DetectionRegionList>DetectionRegionEntry>detectionTarget"`
	TargetType string   `xml:"targetType"`
}

// targetKind turns a motion alarm into person or vehicle when the device's
// own AI says what moved; other kinds (line, intrusion) keep their kind.
func targetKind(kind model.EventKind, a alert) model.EventKind {
	if kind != model.EventMotion {
		return kind
	}
	var human, vehicle bool
	for _, t := range append(a.Targets, a.TargetType) {
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "human", "person":
			human = true
		case "vehicle":
			vehicle = true
		}
	}
	switch {
	case human:
		return model.EventPerson
	case vehicle:
		return model.EventVehicle
	}
	return kind
}

const (
	alertOpen  = "<EventNotificationAlert"
	alertClose = "</EventNotificationAlert>"
)

// readAlerts cuts each EventNotificationAlert out of r, wherever the part
// boundaries fall, and feeds it to tr.
func readAlerts(r io.Reader, tr *drivers.EventTracker) error {
	var doc []byte
	in := false
	return evstream.Lines(r, func(line []byte) error {
		if !in {
			i := bytes.Index(line, []byte(alertOpen))
			if i < 0 {
				return nil
			}
			in, doc = true, append(doc[:0], line[i:]...)
		} else {
			doc = append(doc, '\n')
			doc = append(doc, line...)
		}
		if len(doc) > evstream.MaxLine {
			in = false // not a real alert; drop it
			return nil
		}
		if i := bytes.Index(doc, []byte(alertClose)); i >= 0 {
			in = false
			handleAlert(doc[:i+len(alertClose)], tr)
		}
		return nil
	})
}

func handleAlert(doc []byte, tr *drivers.EventTracker) {
	var a alert
	if err := xml.Unmarshal(doc, &a); err != nil {
		return
	}
	raw := strings.TrimSpace(a.EventType)
	if raw == "" {
		return
	}
	// dynChannelID is the IP channel on recorders that also have analog
	// inputs; channelID is the channel everywhere else. [CẦN KIỂM CHỨNG]
	ch := 0
	for _, s := range []string{a.DynChannelID, a.ChannelID} {
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && n > 0 && n <= maxChannel {
			ch = n
			break
		}
	}
	kind := targetKind(alertKind(raw), a)
	switch strings.ToLower(strings.TrimSpace(a.EventState)) {
	case "active":
		tr.Active(ch, kind, raw)
	case "inactive":
		tr.Inactive(ch, kind, raw)
	}
}

// alertKind folds ISAPI event types into the common kinds.
func alertKind(eventType string) model.EventKind {
	switch strings.ToLower(eventType) {
	case "vmd", "motiondetection", "pir":
		return model.EventMotion
	case "facedetection":
		return model.EventPerson
	case "linedetection":
		return model.EventLine
	case "fielddetection", "regionentrance", "regionexiting", "loitering":
		return model.EventIntrusion
	case "videoloss":
		return model.EventVideoLoss
	case "shelteralarm", "tamperdetection", "videotampering", "scenechangedetection", "defocus":
		return model.EventTamper
	}
	return model.EventOther
}
