package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/scan"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rtspscale"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
)

// Searching recordings with AI.

// ScanSpeed is how fast the recorder's playback is read for a scan, when
// the speed proxy is there (rtspscale; the recorder may play slower, the
// analysis stays right because the stream is retimed).
const ScanSpeed = 8

// plateScanSpeed is lower: plates need the main stream, several times the
// picture to fetch and decode.
const plateScanSpeed = 2

// Scanner is the scan job manager (package ai/scan).
type Scanner interface {
	Search(ctx context.Context, q scan.Query) (scan.Result, error)
	Status(id string) (scan.Progress, error)
	List() []scan.Progress
	Cancel(ctx context.Context, id string) error
	Picture(ctx context.Context, id int64) ([]byte, error)
}

// SetScanner attaches recording search (nil: none). Call it before the
// server starts serving.
func (a *App) SetScanner(s Scanner) { a.scanner = s }

// NotifyScan sends ai.result and ai.scan.progress to every client, and the
// "scan finished" message of a scan that asked for one (ai.scan.notify).
func (a *App) NotifyScan(method string, params any) {
	a.notify(method, params)
	if p, ok := params.(scan.Progress); ok && method == "ai.scan.progress" {
		a.scanEnded(p)
	}
}

// scanNotify holds the scans that send a message when they end. In memory:
// a scan that resumes after the core restarts no longer sends one.
type scanNotify struct {
	mu sync.Mutex
	m  map[string]bool
}

func (s *scanNotify) set(id string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !on {
		delete(s.m, id)
		return
	}
	if s.m == nil {
		s.m = map[string]bool{}
	}
	s.m[id] = true
}

// take reports whether id wanted a message, and forgets it so it is sent
// once.
func (s *scanNotify) take(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.m[id] {
		return false
	}
	delete(s.m, id)
	return true
}

// scanEnded sends the message of a scan that ended (done or failed). A
// cancelled scan only forgets it.
func (a *App) scanEnded(p scan.Progress) bool {
	switch p.State {
	case scan.StateDone, scan.StateFailed:
	case scan.StateCancelled:
		a.scanMsgs.set(p.JobID, false)
		return false
	default:
		return false
	}
	if !a.scanMsgs.take(p.JobID) || a.alerts == nil {
		return false
	}
	return a.alerts.ScanDone(context.Background(), notify.ScanSummary{
		JobID: p.JobID, Failed: p.State == scan.StateFailed, Found: p.Found,
		Cameras: len(p.Query.Channels), From: p.Query.From, To: p.Query.To,
	})
}

func (a *App) aiScanNotify(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if a.scanner == nil {
		return nil, errNoScanner
	}
	var p rpc.AIScanNotifyParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if _, err := a.scanner.Status(p.JobID); err != nil {
		return nil, scanErr(err)
	}
	a.scanMsgs.set(p.JobID, p.Notify)
	// The scan may have ended before the request came: send it now.
	st, err := a.scanner.Status(p.JobID)
	if err != nil {
		return nil, scanErr(err)
	}
	return rpc.AIScanNotifyResult{Sent: p.Notify && a.scanEnded(st)}, nil
}

// Footage gives the scan manager the recordings to analyse.
func (a *App) Footage() scan.Footage { return footage{a} }

type footage struct{ a *App }

// Pieces: files recorded on this computer first (read at disk speed),
// the recorder's playback for the rest. For plates only main stream files
// come first: a sub stream file is used where the recorder has nothing.
func (f footage) Pieces(ctx context.Context, ch scan.Channel, from, to time.Time, plates bool) ([]scan.Piece, error) {
	a := f.a
	var out []scan.Piece
	var have []scan.Range
	var files []store.Recording
	if recs, err := a.recordings(); err == nil {
		files, err = recs.ListRecordings(ctx, store.RecordingQuery{DeviceID: ch.DeviceID, Channel: ch.Channel, From: from, To: to})
		if err != nil {
			return nil, err
		}
	}
	local := func(use func(store.Recording) bool) {
		for _, r := range files {
			if r.End.IsZero() || !r.End.After(r.Start) || !use(r) {
				continue // still being written: the recorder's copy is used
			}
			for _, c := range scan.Clip([]scan.Range{{Start: r.Start, End: r.End}}, from, to) {
				// Overlapping files (main and sub of the same time): one is enough.
				if scan.Total(scan.Clip(have, c.Start, c.End)) >= c.Dur() {
					continue
				}
				out = append(out, scan.Piece{Start: c.Start, End: c.End, VideoStart: r.Start, Source: scan.SourceLocal,
					Ref: strconv.FormatInt(r.ID, 10), Event: r.Trigger == "event", Whole: true})
				have = append(have, c)
			}
		}
	}
	local(func(r store.Recording) bool { return !plates || r.Stream == string(model.StreamMain) })
	rest := scan.Subtract(from, to, have)
	if len(rest) == 0 {
		return out, nil
	}
	_, _, drv, t, err := a.playbackDriver(ctx, ch.DeviceID, ch.Channel)
	switch {
	case errors.Is(err, errUnsupported):
		// no recorder playback: what is left may be on this computer
	case err != nil:
		return nil, err
	default:
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		recs, err := drv.Recordings(cctx, t, ch.Channel, from, to)
		if _, byAddress := drv.(onChannel); err != nil && byAddress && ctx.Err() == nil {
			// Added by its stream address: there may be no recorder behind it.
			a.log.Info("ai scan: no recordings from the device", "device", ch.DeviceID, "err", noCredentials(err))
			recs, err = nil, nil
		}
		if err != nil {
			return nil, mapErr(err)
		}
		for _, r := range recs {
			for _, part := range scan.Clip(rest, r.Start, r.End) {
				out = append(out, scan.Piece{Start: part.Start, End: part.End, VideoStart: part.Start, Source: scan.SourceDevice, Event: r.Event})
				have = append(have, part)
			}
		}
	}
	if plates {
		local(func(r store.Recording) bool { return r.Stream != string(model.StreamMain) })
	}
	return out, nil
}

func (f footage) Open(ctx context.Context, ch scan.Channel, p scan.Piece) (func(context.Context, io.Writer) error, int, error) {
	if p.Source == scan.SourceLocal {
		return f.openLocal(ctx, p)
	}
	return f.openDevice(ctx, ch, p)
}

func (f footage) openLocal(ctx context.Context, p scan.Piece) (func(context.Context, io.Writer) error, int, error) {
	recs, err := f.a.recordings()
	if err != nil {
		return nil, 0, err
	}
	id, _ := strconv.ParseInt(p.Ref, 10, 64)
	r, err := recs.GetRecording(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	c, err := f.a.rec.GetConfig(ctx)
	if err != nil {
		return nil, 0, err
	}
	path := filepath.Join(c.Dir, filepath.FromSlash(r.Path))
	if rel, err := filepath.Rel(c.Dir, path); err != nil || strings.HasPrefix(rel, "..") {
		return nil, 0, errors.New("recording outside the recording folder")
	}
	return func(ctx context.Context, w io.Writer) error {
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		_, err = io.Copy(w, readerCtx{ctx, file})
		return err
	}, 1, nil
}

// openDevice plays the recorder's sub stream (main for plates) from p.VideoStart through its
// own go2rtc stream, faster than real time when the speed proxy is there.
func (f footage) openDevice(ctx context.Context, ch scan.Channel, p scan.Piece) (func(context.Context, io.Writer) error, int, error) {
	a := f.a
	rec, ok := a.d.Streams.(stream.Recorder)
	if !ok {
		return nil, 0, errors.New("stream recording not supported")
	}
	d, _, drv, t, err := a.playbackDriver(ctx, ch.DeviceID, ch.Channel)
	if err != nil {
		return nil, 0, err
	}
	sctx, cancel := context.WithTimeout(ctx, a.d.ProbeTimeout)
	kind, rate := model.StreamSub, ScanSpeed
	if p.Plates {
		kind, rate = model.StreamMain, plateScanSpeed
	}
	src, err := drv.PlaybackSource(sctx, t, ch.Channel, p.VideoStart, kind)
	cancel()
	if err != nil {
		return nil, 0, mapErr(err)
	}
	speed := 1
	var rnd [6]byte
	_, _ = rand.Read(rnd[:])
	// Same "d<id>c" prefix as other streams: removing the device ends it.
	name := StreamName(d.ID, ch.Channel, kind) + "s" + hex.EncodeToString(rnd[:])
	if a.d.Speed != nil {
		local, err := a.d.Speed.Register(name, src, rtspscale.Options{Speed: rate, Retime: true, Key: t.Creds.VideoKey})
		if err != nil {
			return nil, 0, err
		}
		src, speed = local, rate
	}
	return func(ctx context.Context, w io.Writer) error {
		defer func() {
			rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			_ = a.removeStream(rctx, name)
			cancel()
		}()
		if err := a.d.Streams.Ensure(ctx, name, src); err != nil {
			return err
		}
		_, err := rec.Record(ctx, name, w)
		return err
	}, speed, nil
}

type readerCtx struct {
	ctx context.Context
	r   io.Reader
}

func (r readerCtx) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

// ---- RPC ----

var errNoScanner = rpc.NewError(rpc.CodeUnsupported, "Searching recordings with AI is not available")

func (a *App) registerScan(s *rpc.Server) {
	s.Handle(rpc.MethodAISearch, a.aiSearch)
	s.Handle(rpc.MethodAIScanStatus, a.aiScanStatus)
	s.Handle(rpc.MethodAIScanList, a.aiScanList)
	s.Handle(rpc.MethodAIScanCancel, a.aiScanCancel)
	s.Handle(rpc.MethodAIScanNotify, a.aiScanNotify)
	s.Handle(rpc.MethodAIAppearancePicture, a.aiAppearancePicture)
}

func scanErr(err error) error {
	switch {
	case errors.Is(err, scan.ErrInvalid):
		return invalid("Invalid parameters")
	case errors.Is(err, scan.ErrNotFound):
		return rpc.NewError(rpc.CodeNotFound, "Not found")
	}
	return mapErr(err)
}

func (a *App) aiSearch(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if a.scanner == nil {
		return nil, errNoScanner
	}
	var p rpc.AISearchParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	q := scan.Query{From: p.From, To: p.To, Kinds: p.Kinds}
	for _, c := range p.Channels {
		q.Channels = append(q.Channels, scan.Channel{DeviceID: c.DeviceID, Channel: c.Channel})
	}
	// Unknown cameras are refused before anything is scanned.
	for _, c := range q.Channels {
		d, _, _, err := a.loadDevice(ctx, c.DeviceID)
		if err != nil {
			return nil, err
		}
		if _, err := findChannel(d, c.Channel); err != nil {
			return nil, err
		}
	}
	res, err := a.scanner.Search(ctx, q)
	if err != nil {
		return nil, scanErr(err)
	}
	return res, nil
}

func (a *App) aiScanStatus(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if a.scanner == nil {
		return nil, errNoScanner
	}
	var p rpc.AIScanJobParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	st, err := a.scanner.Status(p.JobID)
	if err != nil {
		return nil, scanErr(err)
	}
	return st, nil
}

func (a *App) aiScanList(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if a.scanner == nil {
		return nil, errNoScanner
	}
	return rpc.AIScanListResult{Jobs: a.scanner.List()}, nil
}

func (a *App) aiScanCancel(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if a.scanner == nil {
		return nil, errNoScanner
	}
	var p rpc.AIScanJobParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if err := a.scanner.Cancel(ctx, p.JobID); err != nil {
		return nil, scanErr(err)
	}
	return struct{}{}, nil
}

func (a *App) aiAppearancePicture(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if a.scanner == nil {
		return nil, errNoScanner
	}
	var p rpc.AIAppearanceParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	img, err := a.scanner.Picture(ctx, p.ID)
	if err != nil {
		return nil, rpc.NewError(rpc.CodeNotFound, "No picture for this result")
	}
	mime := http.DetectContentType(img)
	if !strings.HasPrefix(mime, "image/") {
		mime = "image/jpeg"
	}
	return rpc.SnapshotResult{Mime: mime, Data: img}, nil
}
