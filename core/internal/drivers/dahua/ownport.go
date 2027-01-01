package dahua

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/rtsp"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/talk"
)

// Many Imou (and some Dahua) devices have no HTTP CGI but record all the same,
// and Dahua's own software plays them back through port 37777. When CGI is
// off, the clock and the list of recordings are asked there; the video itself
// still comes over RTSP. [CẦN KIỂM CHỨNG] on real Imou cameras.

// ownPortKey names a device and login; a changed password is a new key.
type ownPortKey struct {
	host       string
	http, port int
	creds      model.Credentials
}

const ownPortFor = 10 * time.Minute

var (
	ownPortGate drivers.LoginGate[ownPortKey]

	// The clock of devices found without CGI, so each search and seek does
	// not wait for CGI again.
	noCGIMu sync.Mutex
	noCGI   = map[ownPortKey]noCGIClock{}
)

type noCGIClock struct {
	loc   *time.Location
	until time.Time
}

func ownPortKeyOf(t drivers.Target) ownPortKey {
	k := ownPortKey{host: t.Host, http: t.Port, port: t.DahuaPort, creds: t.Creds}
	if k.port == 0 {
		k.port = talk.DahuaPort
	}
	return k
}

// knownNoCGI is the clock of a device lately found without CGI, or nil.
func knownNoCGI(t drivers.Target) *time.Location {
	noCGIMu.Lock()
	defer noCGIMu.Unlock()
	if c := noCGI[ownPortKeyOf(t)]; time.Now().Before(c.until) {
		return c.loc
	}
	return nil
}

func learnNoCGI(t drivers.Target, loc *time.Location) {
	noCGIMu.Lock()
	defer noCGIMu.Unlock()
	noCGI[ownPortKeyOf(t)] = noCGIClock{loc, time.Now().Add(ownPortFor)}
}

// dialOwnPort logs in on the device's own port.
func dialOwnPort(ctx context.Context, t drivers.Target) (*talk.DahuaRPC, error) {
	if t.DahuaPort == 0 && t.RTSPPort > 0 {
		return nil, drivers.ErrUnsupported // a tunnel that does not carry it
	}
	k := ownPortKeyOf(t)
	var r *talk.DahuaRPC
	err := ownPortGate.Do(ctx, k, func(err error) bool { return errors.Is(err, talk.ErrDahuaLogin) }, func() (err error) {
		r, err = talk.DialDahuaRPC(ctx, talk.Dahua{Addr: net.JoinHostPort(t.Host, strconv.Itoa(k.port)), Creds: t.Creds, Timeout: t.Timeout})
		return err
	})
	if err != nil {
		return nil, err
	}
	return r, nil
}

// openOwnPort is dialOwnPort, with the zone of the device's clock.
func openOwnPort(ctx context.Context, t drivers.Target) (*talk.DahuaRPC, *time.Location, error) {
	r, err := dialOwnPort(ctx, t)
	if err != nil {
		return nil, nil, err
	}
	res, err := r.Call(ctx, "global.getCurrentTime", 0, nil)
	if err != nil {
		r.Close()
		return nil, nil, err
	}
	var p struct {
		Time string `json:"time"`
	}
	_ = json.Unmarshal(res.Params, &p)
	loc, err := clockZone(p.Time)
	if err != nil {
		r.Close()
		return nil, nil, err
	}
	return r, loc, nil
}

// noFiles is the code of findFile when nothing was recorded in the span.
const noFiles = 285409284

// ownPortRecordings is Recordings over the device's own port, with the zone of
// the device's clock.
func ownPortRecordings(ctx context.Context, t drivers.Target, channel int, from, to time.Time) ([]model.Recording, *time.Location, error) {
	r, loc, err := openOwnPort(ctx, t)
	if err != nil {
		return nil, nil, err
	}
	defer r.Close()
	res, err := r.Call(ctx, "mediaFileFind.factory.create", 0, nil)
	if err != nil {
		return nil, nil, err
	}
	obj, err := strconv.ParseInt(string(res.Result), 10, 64)
	if err != nil || obj <= 0 {
		return nil, nil, fmt.Errorf("%w: no finder object", drivers.ErrUnsupported)
	}
	defer func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_, _ = r.Call(cctx, "mediaFileFind.close", obj, nil)
		_, _ = r.Call(cctx, "mediaFileFind.destroy", obj, nil)
	}()
	_, err = r.Call(ctx, "mediaFileFind.findFile", obj, map[string]any{"condition": map[string]any{
		"Channel":   channel - 1, // from 0 here, unlike CGI
		"Dirs":      []string{},
		"Types":     []string{"dav"},
		"StartTime": from.In(loc).Format(wallLayout),
		"EndTime":   to.In(loc).Format(wallLayout),
	}})
	var refused *talk.DahuaRPCError
	if errors.As(err, &refused) && refused.Code == noFiles {
		return nil, loc, nil
	}
	if err != nil {
		return nil, nil, err
	}
	const page = 32 // devices refuse more than 64
	var out []model.Recording
	for range 160 {
		res, err := r.Call(ctx, "mediaFileFind.findNextFile", obj, map[string]any{"count": page})
		if errors.As(err, &refused) {
			break // how some devices say there is no more
		}
		if err != nil {
			return nil, nil, err
		}
		var p struct {
			Infos []struct {
				StartTime, EndTime string
				Flags              []string
			} `json:"infos"`
		}
		if err := json.Unmarshal(res.Params, &p); err != nil {
			return nil, nil, fmt.Errorf("dahua: list of recordings: %w", err)
		}
		for _, f := range p.Infos {
			ev := false
			for _, v := range f.Flags {
				ev = ev || eventFlag(v)
			}
			if rec, ok := recording(f.StartTime, f.EndTime, ev, loc); ok {
				out = append(out, rec)
			}
		}
		if len(p.Infos) == 0 {
			break
		}
	}
	return drivers.MergeRecordings(out, from, to), loc, nil
}

func eventFlag(v string) bool {
	switch strings.ToLower(v) {
	case "event", "motion", "alarm", "videomotion", "smartmotion":
		return true
	}
	return false
}

// recording is one file, from the device's wall clock times.
func recording(start, end string, event bool, loc *time.Location) (model.Recording, bool) {
	s, err1 := time.ParseInLocation(wallLayout, start, loc)
	e, err2 := time.ParseInLocation(wallLayout, end, loc)
	if err1 != nil || err2 != nil || !e.After(s) {
		return model.Recording{}, false
	}
	return model.Recording{Start: s.UTC(), End: e.UTC(), Event: event}, true
}

// playbackClock is the device's zone for a replay: from CGI, else from its own
// port, else this computer's (a camera is nearly always set to the local time).
func playbackClock(ctx context.Context, t drivers.Target) (*time.Location, error) {
	if loc := knownNoCGI(t); loc != nil {
		return loc, nil
	}
	loc, err := deviceClock(ctx, httpauth.Client(t), t)
	if err == nil || !cgiOff(err) {
		return loc, err
	}
	octx, cancel := ctx, context.CancelFunc(func() {})
	if t.Timeout == 0 { // leave time to ask for the video
		octx, cancel = context.WithTimeout(ctx, 2*time.Second)
	}
	defer cancel()
	r, loc, err := openOwnPort(octx, t)
	if err != nil {
		return time.Local, nil
	}
	r.Close()
	learnNoCGI(t, loc)
	return loc, nil
}

// FromStreamURL reads a Dahua stream address (/cam/realmonitor or
// /cam/playback): the channel, and the target to ask for its recordings. A
// device added by its stream address alone can then be played back.
//
// Not for another RTSP port on a public address: there each port may be
// forwarded to another device, and the login would go to the wrong one.
func FromStreamURL(t drivers.Target) (drivers.Target, int, bool) {
	host, port, channel, ok := streamURL(t.RTSPURL)
	if !ok {
		return t, 0, false
	}
	if ip := net.ParseIP(host); port != rtsp.DefaultPort && (ip == nil || !ip.IsPrivate() && !ip.IsLoopback()) {
		return t, 0, false
	}
	t.RTSPURL = ""
	t.Host = host
	t.RTSPPort = port
	t.Port = 80 // the address does not tell the HTTP port
	if t.DahuaPort == 0 {
		t.DahuaPort = talk.DahuaPort
	}
	return t, channel, true
}
