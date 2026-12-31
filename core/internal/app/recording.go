package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/recorder"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

// Recorder is the part of recorder.Manager the handlers use.
type Recorder interface {
	GetConfig(ctx context.Context) (recorder.Config, error)
	SetConfigLogin(ctx context.Context, c recorder.Config, login *recorder.Login) error
	CheckFolder(ctx context.Context, dir string, login *recorder.Login) (recorder.FolderCheck, error)
	DefaultDir() string
	// Reachable reports whether a recording's folder is connected.
	Reachable(ctx context.Context, path string) bool
	GetChannel(ctx context.Context, deviceID string, channel int) (recorder.ChannelSettings, error)
	SetChannel(ctx context.Context, deviceID string, channel int, cs recorder.ChannelSettings) error
	Status(deviceID string, channel int) recorder.ChannelStatus
	Disk(ctx context.Context) (recorder.Disk, error)
	Changed()
	// Replay streams what this computer recorded of a channel.
	Replay(ctx context.Context, deviceID string, channel int, start time.Time, speed int, codecs string) (*recorder.Replay, error)
	// Observe is told of every stored event, for event recording.
	Observe(e model.Event)
}

// SetRecorder attaches recording on this computer (nil: none). Call it before
// the server starts serving.
func (a *App) SetRecorder(r Recorder) { a.rec = r }

// Background keeps the core running while recording is on.
type Background interface {
	Mode() string
	Set(on bool) error
}

// SetRecordingHost gives the background runner and a report of whether the
// computer is being kept awake. Either may be nil.
func (a *App) SetRecordingHost(bg Background, awake func() bool) {
	a.recBg, a.recAwake = bg, awake
}

// SyncBackground makes background running match the switches (at start).
func (a *App) SyncBackground(ctx context.Context) { a.syncBackground(ctx) }

// RecorderStreams gives the recorder channels' streams through go2rtc,
// shared with Live and AI.
func (a *App) RecorderStreams() recorder.Streams { return recStreams{a} }

type recStreams struct{ a *App }

func (s recStreams) Acquire(ctx context.Context, deviceID string, channel int, kind model.StreamKind) (string, func(), error) {
	name, release, err := s.a.acquireStream(ctx, deviceID, channel, kind)
	var re *rpc.Error
	if errors.As(err, &re) {
		err = errors.New(re.Message) // English sentence for the UI
	}
	return name, release, err
}

func (s recStreams) Record(ctx context.Context, name string, w io.Writer) (int64, error) {
	return aiStreams{s.a}.Record(ctx, name, w)
}

func (a *App) registerRecording(s *rpc.Server) {
	s.Handle(rpc.MethodRecordingConfigGet, a.recordingConfigGet)
	s.Handle(rpc.MethodRecordingConfigSet, a.recordingConfigSet)
	s.Handle(rpc.MethodRecordingFolderCheck, a.recordingFolderCheck)
	s.Handle(rpc.MethodRecordingSettingsGet, a.recordingSettingsGet)
	s.Handle(rpc.MethodRecordingSettingsSet, a.recordingSettingsSet)
	s.Handle(rpc.MethodRecordingList, a.recordingList)
	s.Handle(rpc.MethodRecordingOpen, a.recordingOpen)
}

var errNoRecorder = rpc.NewError(rpc.CodeUnsupported, "Recording on this computer is not available")

var errFolderOffline = rpc.NewError(rpc.CodeUnsupported, "The folder with this recording is not connected.")

func (a *App) recordings() (store.Recordings, error) {
	r, ok := a.d.Store.(store.Recordings)
	if !ok || a.rec == nil {
		return nil, errNoRecorder
	}
	return r, nil
}

func (a *App) recordingConfig(ctx context.Context) (rpc.RecordingConfig, error) {
	c, err := a.rec.GetConfig(ctx)
	if err != nil {
		return rpc.RecordingConfig{}, err
	}
	d, _ := a.rec.Disk(ctx)
	n := 0
	if devs, err := a.d.Store.ListDevices(ctx); err == nil {
		for _, dv := range devs {
			for _, ch := range dv.Channels {
				if cs, err := a.rec.GetChannel(ctx, dv.ID, ch.Index); err == nil && cs.Enabled {
					n++
				}
			}
		}
	}
	bg := "app"
	if a.recBg != nil {
		bg = a.recBg.Mode()
	}
	return rpc.RecordingConfig{
		Enabled: c.Enabled, KeepAwake: a.recAwake != nil && a.recAwake(), Background: bg,
		Dir: c.Dir, DefaultDir: a.rec.DefaultDir(), RetentionDays: c.RetentionDays, MinFreePercent: c.MinFreePercent,
		Free: d.Free, Total: d.Total, Used: d.Used, Paused: d.Paused, Offline: d.Offline, Fallback: d.Fallback, Network: d.Network, Channels: n,
	}, nil
}

func (a *App) recordingConfigGet(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
	if a.rec == nil {
		return nil, errNoRecorder
	}
	return a.recordingConfig(ctx)
}

func (a *App) recordingConfigSet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if a.rec == nil {
		return nil, errNoRecorder
	}
	var p rpc.RecordingConfigSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	c, err := a.rec.GetConfig(ctx)
	if err != nil {
		return nil, err
	}
	if p.Enabled != nil {
		c.Enabled = *p.Enabled
	}
	if p.Dir != nil {
		c.Dir = *p.Dir
	}
	if p.RetentionDays != nil {
		c.RetentionDays = *p.RetentionDays
	}
	if p.MinFreePercent != nil {
		c.MinFreePercent = *p.MinFreePercent
	}
	if c.RetentionDays < 0 || c.RetentionDays > 3650 || c.MinFreePercent < 5 || c.MinFreePercent > 90 {
		return nil, invalid("Invalid parameters")
	}
	login, err := shareLogin(p.Login)
	if err != nil {
		return nil, err
	}
	if err := a.rec.SetConfigLogin(ctx, c, login); err != nil {
		return nil, a.folderErr(err)
	}
	switch {
	case login != nil:
		b, _ := json.Marshal(login)
		if err := a.d.Vault.Put(RecordingLoginKey, b); err != nil {
			return nil, err
		}
	case p.Dir != nil && !strings.HasPrefix(c.Dir, `\\`):
		if err := a.d.Vault.Delete(RecordingLoginKey); err != nil && !errors.Is(err, vault.ErrNotFound) {
			a.log.Warn("the old network folder's login was not deleted", "err", rpc.Redact(err.Error()))
		}
	}
	if p.Enabled != nil {
		a.syncBackground(ctx)
	}
	a.rec.Changed()
	a.log.Info("recording config changed", "enabled", c.Enabled, "retentionDays", c.RetentionDays, "minFreePercent", c.MinFreePercent)
	return a.recordingConfig(ctx)
}

// RecordingLoginKey is where the login of the recording folder's network
// share is kept.
const RecordingLoginKey = "recording/share"

// RecordingLogin gives the recorder that login.
func RecordingLogin(v vault.Vault) func() *recorder.Login {
	return func() *recorder.Login {
		b, err := v.Get(RecordingLoginKey)
		if err != nil {
			return nil
		}
		var l recorder.Login
		if json.Unmarshal(b, &l) != nil {
			return nil
		}
		return &l
	}
}

func shareLogin(l *rpc.RecordingLogin) (*recorder.Login, error) {
	if l == nil {
		return nil, nil
	}
	if l.Username == "" || len(l.Username) > 256 || len(l.Password) > 256 {
		return nil, invalid("Invalid parameters")
	}
	return &recorder.Login{Username: l.Username, Password: l.Password}, nil
}

// folderErr words why a folder cannot be used.
func (a *App) folderErr(err error) error {
	switch {
	case errors.Is(err, recorder.ErrLogin):
		return invalid("The network folder refused the user name or password.")
	case errors.Is(err, recorder.ErrOffline):
		return invalid("The folder does not answer. Check that the NAS is on and connected to the network.")
	case errors.Is(err, recorder.ErrMapped):
		return invalid(`The VNVR service cannot see this drive letter. For a network drive, type its address, such as \\server\camera.`)
	case errors.Is(err, recorder.ErrBadDir):
		a.log.Info("recording folder refused", "err", rpc.Redact(err.Error()))
		return invalid("This folder cannot be used for recordings. Choose another folder.")
	}
	return err
}

func (a *App) recordingFolderCheck(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if a.rec == nil {
		return nil, errNoRecorder
	}
	var p rpc.RecordingFolderCheckParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	login, err := shareLogin(p.Login)
	if err != nil {
		return nil, err
	}
	c, err := a.rec.CheckFolder(ctx, p.Dir, login)
	if err != nil {
		return nil, a.folderErr(err)
	}
	return rpc.RecordingFolderCheck(c), nil
}

func (a *App) recordingResult(ctx context.Context, deviceID string, channel int) (rpc.RecordingSettings, error) {
	cs, err := a.rec.GetChannel(ctx, deviceID, channel)
	if err != nil {
		return rpc.RecordingSettings{}, err
	}
	st := a.rec.Status(deviceID, channel)
	if !cs.Enabled {
		st = recorder.ChannelStatus{State: "off"}
	}
	kinds := make([]string, 0, len(cs.EventKinds))
	for _, k := range cs.EventKinds {
		kinds = append(kinds, string(k))
	}
	res := rpc.RecordingSettings{
		Enabled: cs.Enabled, Stream: string(cs.Stream), Mode: string(cs.Mode), Schedule: cs.Schedule,
		EventKinds: kinds, State: st.State, Error: st.Error, Bitrate: st.Bitrate,
	}
	if cs.PreSeconds != nil {
		res.PreSeconds = *cs.PreSeconds
	}
	if cs.PostSeconds != nil {
		res.PostSeconds = *cs.PostSeconds
	}
	return res, nil
}

func (a *App) recordingSettingsGet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if a.rec == nil {
		return nil, errNoRecorder
	}
	var p rpc.AIChannelParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if err := a.aiChannel(ctx, p.DeviceID, p.Channel); err != nil {
		return nil, err
	}
	return a.recordingResult(ctx, p.DeviceID, p.Channel)
}

func (a *App) recordingSettingsSet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if a.rec == nil {
		return nil, errNoRecorder
	}
	var p rpc.RecordingSettingsSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if err := a.aiChannel(ctx, p.DeviceID, p.Channel); err != nil {
		return nil, err
	}
	cs, err := a.rec.GetChannel(ctx, p.DeviceID, p.Channel)
	if err != nil {
		return nil, err
	}
	cs.Enabled = p.Enabled
	switch kind := model.StreamKind(p.Stream); kind {
	case "":
	case model.StreamMain, model.StreamSub:
		cs.Stream = kind
	default:
		return nil, invalid("Invalid parameters")
	}
	switch mode := recorder.Mode(p.Mode); mode {
	case "":
	case recorder.ModeContinuous, recorder.ModeSchedule, recorder.ModeEvents:
		cs.Mode = mode
	default:
		return nil, invalid("Invalid parameters")
	}
	if p.Schedule != nil {
		if !recorder.ValidSchedule(*p.Schedule) {
			return nil, invalid("Invalid parameters")
		}
		cs.Schedule = *p.Schedule
	}
	if p.EventKinds != nil {
		kinds := make([]model.EventKind, 0, len(*p.EventKinds))
		for _, k := range *p.EventKinds {
			if !slices.Contains(model.EventKinds, model.EventKind(k)) {
				return nil, invalid("Invalid parameters")
			}
			kinds = append(kinds, model.EventKind(k))
		}
		cs.EventKinds = kinds
	}
	if p.PreSeconds != nil {
		if *p.PreSeconds < 0 || *p.PreSeconds > recorder.MaxPreSeconds {
			return nil, invalid("Invalid parameters")
		}
		cs.PreSeconds = p.PreSeconds
	}
	if p.PostSeconds != nil {
		if *p.PostSeconds < 0 || *p.PostSeconds > recorder.MaxPostSeconds {
			return nil, invalid("Invalid parameters")
		}
		cs.PostSeconds = p.PostSeconds
	}
	if err := a.rec.SetChannel(ctx, p.DeviceID, p.Channel, cs); err != nil {
		return nil, err
	}
	a.log.Info("recording settings changed", "device", p.DeviceID, "channel", p.Channel, "enabled", cs.Enabled, "stream", cs.Stream, "mode", cs.Mode)
	return a.recordingResult(ctx, p.DeviceID, p.Channel)
}

func (a *App) recordingList(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	recs, err := a.recordings()
	if err != nil {
		return nil, err
	}
	var p rpc.RecordingListParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.DeviceID == "" || p.Channel < 1 || p.From.IsZero() || p.To.IsZero() || !p.To.After(p.From) || p.To.Sub(p.From) > 31*24*time.Hour {
		return nil, invalid("Invalid parameters")
	}
	list, err := recs.ListRecordings(ctx, store.RecordingQuery{DeviceID: p.DeviceID, Channel: p.Channel, From: p.From, To: p.To})
	if err != nil {
		return nil, err
	}
	out := rpc.RecordingListResult{Files: make([]rpc.RecordingFile, 0, len(list))}
	for _, r := range list {
		out.Files = append(out.Files, rpc.RecordingFile{ID: r.ID, Start: r.Start, End: r.End, Size: r.Size, Stream: r.Stream, Trigger: r.Trigger})
	}
	return out, nil
}

func (a *App) recordingOpen(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	recs, err := a.recordings()
	if err != nil {
		return nil, err
	}
	var p rpc.RecordingOpenParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.ID <= 0 {
		return nil, invalid("Invalid parameters")
	}
	r, err := recs.GetRecording(ctx, p.ID)
	if err != nil {
		return nil, mapErr(err)
	}
	fs, ok := a.d.Gateway.(stream.FileServer)
	if !ok {
		return nil, errNoRecorder
	}
	if !a.rec.Reachable(ctx, r.Path) {
		return nil, errFolderOffline
	}
	u, err := fs.ServeFile(r.Path, time.Hour)
	if err != nil {
		return nil, err
	}
	return rpc.RecordingOpenResult{URL: u, Mime: "video/mp4"}, nil
}

// computerRecordings answers recordings.search for this computer's own files.
func (a *App) computerRecordings(ctx context.Context, p rpc.RecordingsSearchParams) (any, error) {
	recs, err := a.recordings()
	if err != nil {
		return nil, err
	}
	d, _, _, err := a.loadDevice(ctx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	if _, err := findChannel(d, p.Channel); err != nil {
		return nil, err
	}
	list, err := recs.ListRecordings(ctx, store.RecordingQuery{DeviceID: p.DeviceID, Channel: p.Channel, From: p.From, To: p.To})
	if err != nil {
		return nil, err
	}
	out := make([]model.Recording, 0, len(list))
	for _, r := range list {
		out = append(out, model.Recording{Start: r.Start.UTC(), End: r.End.UTC(), Event: r.Trigger == recorder.TriggerEvent})
	}
	if out = drivers.MergeRecordings(out, p.From, p.To); out == nil {
		out = []model.Recording{}
	}
	return rpc.RecordingsSearchResult{Recordings: out}, nil
}

func (a *App) replayErr(err error) error {
	switch {
	case errors.Is(err, recorder.ErrNoRecording):
		return rpc.NewError(rpc.CodeNotFound, "No recording on this computer at this time")
	case errors.Is(err, recorder.ErrOffline):
		return errFolderOffline
	}
	return err
}

// computerPlayback opens a track that plays this computer's own files. The
// file is opened when the player connects, and tried here first so a missing
// one is said at once.
func (a *App) computerPlayback(ctx context.Context, s *rpc.Session, p rpc.PlaybackOpenParams) (any, error) {
	if _, err := a.recordings(); err != nil {
		return nil, err
	}
	gw, ok := a.d.Gateway.(stream.SourceGateway)
	if !ok {
		return nil, errNoRecorder
	}
	d, _, _, err := a.loadDevice(ctx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	if _, err := findChannel(d, p.Channel); err != nil {
		return nil, err
	}
	try, err := a.rec.Replay(ctx, d.ID, p.Channel, p.Start, p.Speed, "")
	if err != nil {
		a.log.Info("replay of this computer's recordings refused", "device", d.ID, "channel", p.Channel, "err", rpc.Redact(err.Error()))
		return nil, a.replayErr(err)
	}
	codec := "h264"
	if strings.Contains(try.Mime(), "hvc1") {
		codec = "h265"
	}
	try.Close()
	var open stream.MSEOpener = func(ctx context.Context, codecs string) (stream.MSEStream, error) {
		r, err := a.rec.Replay(ctx, d.ID, p.Channel, p.Start, p.Speed, codecs)
		if err != nil {
			return nil, err
		}
		return r, nil
	}
	a.streamMu.Lock()
	defer a.streamMu.Unlock()
	if a.closed {
		return nil, rpc.ErrInternal
	}
	ticket, err := gw.IssueSource(open, a.d.TicketTTL)
	if err != nil {
		return nil, err
	}
	a.tracks[ticket.TrackID] = &track{id: ticket.TrackID, device: d.ID, channel: p.Channel, session: s, playback: true, open: open}
	a.ownTracksLocked(s)
	a.log.Info("playback of this computer's recordings opened", "track", ticket.TrackID, "device", d.ID, "channel", p.Channel)
	return rpc.LiveOpenResult{Ticket: ticket, Codec: codec}, nil
}

// ownTracksLocked has a session's tracks closed with it.
func (a *App) ownTracksLocked(s *rpc.Session) {
	if a.sessions[s.ID] {
		return
	}
	a.sessions[s.ID] = true
	sid := s.ID
	s.OnClose(func() { a.closeSessionTracks(sid) })
}
