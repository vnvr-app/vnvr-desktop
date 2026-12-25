package hikvision

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/rtsp"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

var _ drivers.Playback = Driver{}

// ISAPI recorders write device wall-clock time with a "Z" suffix in
// ContentMgmt search and in playback URLs, whatever their time zone. We read
// the real offset from /ISAPI/System/time and convert both ways.
const wallZ = "2006-01-02T15:04:05Z"

type systemTime struct {
	LocalTime string `xml:"localTime"`
}

// deviceClock returns the recorder's time zone as a fixed offset.
func deviceClock(ctx context.Context, c *http.Client, t drivers.Target) (*time.Location, error) {
	var st systemTime
	if err := getXML(ctx, c, t, "/ISAPI/System/time", &st); err != nil {
		return nil, err
	}
	lt := strings.TrimSpace(st.LocalTime)
	if tm, err := time.Parse(time.RFC3339, lt); err == nil {
		_, off := tm.Zone()
		return time.FixedZone("device", off), nil
	}
	// Some firmware omits the offset: derive it from the wall clock.
	wall, err := time.Parse("2006-01-02T15:04:05", strings.TrimSuffix(lt, "Z"))
	if err != nil {
		return nil, fmt.Errorf("hikvision: bad device time %q", lt)
	}
	off := wall.Sub(time.Now().UTC()).Round(15 * time.Minute)
	return time.FixedZone("device", int(off/time.Second)), nil
}

type searchResult struct {
	Status  string `xml:"responseStatusStrg"`
	Matches []struct {
		Start string `xml:"timeSpan>startTime"`
		End   string `xml:"timeSpan>endTime"`
		Meta  string `xml:"mediaSegmentDescriptor>metadataDescriptor"`
	} `xml:"matchList>searchMatchItem"`
}

const searchPage = 50

// Recordings posts /ISAPI/ContentMgmt/search for the channel's main track,
// page by page while the recorder answers MORE.
func (Driver) Recordings(ctx context.Context, t drivers.Target, channel int, from, to time.Time) ([]model.Recording, error) {
	if channel < 1 || channel > maxChannel {
		return nil, drivers.ErrNoChannel
	}
	c := httpauth.Client(t)
	loc, err := deviceClock(ctx, c, t)
	if err != nil {
		return nil, err
	}
	var id [16]byte
	_, _ = rand.Read(id[:])
	var out []model.Recording
	for pos := 0; pos < 40*searchPage; pos += searchPage {
		body := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?><CMSearchDescription><searchID>%s</searchID><trackList><trackID>%d</trackID></trackList><timeSpanList><timeSpan><startTime>%s</startTime><endTime>%s</endTime></timeSpan></timeSpanList><maxResults>%d</maxResults><searchResultPostion>%d</searchResultPostion><metadataList><metadataDescriptor>//recordType.meta.std-cgi.com</metadataDescriptor></metadataList></CMSearchDescription>`,
			hex.EncodeToString(id[:]), channel*100+1, from.In(loc).Format(wallZ), to.In(loc).Format(wallZ), searchPage, pos)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, httpauth.BaseURL(t, 80)+"/ISAPI/ContentMgmt/search", bytes.NewReader([]byte(body)))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/xml")
		r, err := httpauth.Do(c, req)
		if err != nil {
			return nil, err
		}
		if err := check(r); err != nil {
			return nil, err
		}
		var res searchResult
		if err := xml.Unmarshal(r.Body, &res); err != nil {
			return nil, fmt.Errorf("hikvision: bad search answer: %w", err)
		}
		out = append(out, parseMatches(res, loc)...)
		if !strings.EqualFold(res.Status, "MORE") || len(res.Matches) == 0 {
			break
		}
	}
	return drivers.MergeRecordings(out, from, to), nil
}

func parseMatches(res searchResult, loc *time.Location) []model.Recording {
	var out []model.Recording
	for _, m := range res.Matches {
		s, err1 := time.ParseInLocation(wallZ, strings.TrimSpace(m.Start), loc)
		e, err2 := time.ParseInLocation(wallZ, strings.TrimSpace(m.End), loc)
		if err1 != nil || err2 != nil || !e.After(s) {
			continue
		}
		kind := strings.ToLower(m.Meta[strings.LastIndex(m.Meta, "/")+1:])
		event := kind != "" && kind != "timing" && kind != "cmr" && kind != "allrecordtype"
		out = append(out, model.Recording{Start: s.UTC(), End: e.UTC(), Event: event})
	}
	return out
}

// PlaybackSource returns rtsp://user:pass@host:554/Streaming/tracks/<ch>01?starttime=…Z&endtime=…Z.
// The sub stream is track <ch>02, kept only when the recorder records both
// streams: it is asked for first (DESCRIBE) and the main track replays when
// the recorder refuses it.
func (Driver) PlaybackSource(ctx context.Context, t drivers.Target, channel int, start time.Time, kind model.StreamKind) (string, error) {
	if channel < 1 || channel > maxChannel {
		return "", drivers.ErrNoChannel
	}
	loc, err := deviceClock(ctx, httpauth.Client(t), t)
	if err != nil {
		return "", err
	}
	const layout = "20060102T150405Z"
	s := start.In(loc)
	e := s.Add(24 * time.Hour)
	if now := time.Now().In(loc); e.After(now) {
		e = now
	}
	if !e.After(s) {
		return "", fmt.Errorf("%w: start is in the future", drivers.ErrUnsupported)
	}
	port := rtsp.DefaultPort
	if t.RTSPPort > 0 {
		port = t.RTSPPort
	}
	query := "starttime=" + s.Format(layout) + "&endtime=" + e.Format(layout)
	if kind == model.StreamSub {
		u := rtsp.URL(t.Host, port, "/Streaming/tracks/"+strconv.Itoa(channel*100+2), nil)
		u.RawQuery = query
		if _, err := rtsp.Describe(ctx, t, port, u.String()); err == nil {
			return rtsp.WithCredentials(u, t.Creds), nil
		}
	}
	u := rtsp.URL(t.Host, port, "/Streaming/tracks/"+strconv.Itoa(channel*100+1), nil)
	u.RawQuery = query
	return rtsp.WithCredentials(u, t.Creds), nil
}
