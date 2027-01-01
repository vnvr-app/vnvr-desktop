package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/registry"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/rules"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
)

// AIControl is the part of ai.Manager the handlers use.
type AIControl interface {
	Changed()
	Status() ai.Status
	Channels() []ai.ChannelState
	// Restart starts the detector again (a new one was selected).
	Restart()
	// Hold analyses channels until release is called (live search).
	Hold(chans []ai.HoldChannel) (release func())
}

// AIAssets fetches the models and ONNX Runtime on first use (assets.Installer
// behind a small adapter).
type AIAssets interface {
	Ready() bool
	Supported() bool
	Install()
	Progress() rpc.AIDownload
	// Remove deletes the downloaded files.
	Remove() error
}

// SetAIAssets attaches the downloader (nil: the files ship with the app).
func (a *App) SetAIAssets(x AIAssets) { a.aiAssets = x }

// NotifyAIDownload sends download progress to every client.
func (a *App) NotifyAIDownload(p rpc.AIDownload) { a.notify(rpc.NotifyAIDownload, p) }

// SetAI attaches VNVR's detection (nil: none on this core). Call it before
// the server starts serving.
func (a *App) SetAI(c AIControl) { a.ai = c }

// NotifyEvent stores nothing: it sends an event that is already stored as
// events.new (used by the AI manager).
func (a *App) NotifyEvent(e model.Event) { a.publishEvent(e) }

// AIStreams gives the AI manager channels' sub streams through go2rtc, shared
// with Live: a channel being watched is not opened twice.
func (a *App) AIStreams() ai.Streams { return aiStreams{a} }

type aiStreams struct{ a *App }

func (s aiStreams) Acquire(ctx context.Context, deviceID string, channel int) (string, func(), error) {
	return s.a.acquireStream(ctx, deviceID, channel, model.StreamSub)
}

// AcquireMain gives a channel that reads plates its main stream (ai.MainStreams).
func (s aiStreams) AcquireMain(ctx context.Context, deviceID string, channel int) (string, func(), error) {
	return s.a.acquireStream(ctx, deviceID, channel, model.StreamMain)
}

func (s aiStreams) Record(ctx context.Context, name string, w io.Writer) (int64, error) {
	rec, ok := s.a.d.Streams.(stream.Recorder)
	if !ok {
		return 0, errors.New("stream recording not supported")
	}
	return rec.Record(ctx, name, w)
}

// acquireStream adds a channel's stream to go2rtc if needed and holds it
// until release is called, like a live track without a viewer.
func (a *App) acquireStream(ctx context.Context, deviceID string, channel int, kind model.StreamKind) (string, func(), error) {
	d, drv, t, err := a.loadDevice(ctx, deviceID)
	if err != nil {
		return "", nil, err
	}
	if _, err := findChannel(d, channel); err != nil {
		return "", nil, err
	}
	name := StreamName(d.ID, channel, kind)
	// Outside the lock: some drivers ask the device for the address.
	sctx, scancel := context.WithTimeout(ctx, a.probeTimeout(d))
	src, srcErr := drivers.LiveAddress(sctx, drv, t, channel, kind)
	scancel()
	a.streamMu.Lock()
	defer a.streamMu.Unlock()
	if a.closed {
		return "", nil, rpc.ErrInternal
	}
	ref := a.streams[name]
	if ref == nil {
		if srcErr != nil {
			return "", nil, mapErr(srcErr)
		}
		if err := a.ensure(ctx, name, d, t, src); err != nil {
			return "", nil, err
		}
		ref = &streamRef{}
		a.streams[name] = ref
	}
	if ref.timer != nil {
		ref.timer.Stop()
		ref.timer = nil
		ref.gen++
	}
	ref.refs++
	released := false
	release := func() {
		a.streamMu.Lock()
		defer a.streamMu.Unlock()
		if released {
			return
		}
		released = true
		if r := a.streams[name]; r == ref {
			ref.refs--
			if ref.refs <= 0 {
				ref.refs = 0
				a.scheduleIdleLocked(name, ref)
			}
		}
	}
	return name, release, nil
}

func (a *App) registerAI(s *rpc.Server) {
	s.Handle(rpc.MethodAISettingsGet, a.aiSettingsGet)
	s.Handle(rpc.MethodAISettingsSet, a.aiSettingsSet)
	s.Handle(rpc.MethodAIDownload, a.aiDownload)
	s.Handle(rpc.MethodAIStatus, a.aiStatus)
	s.Handle(rpc.MethodAISettingsSetMany, a.aiSettingsSetMany)
	s.Handle(rpc.MethodAIDetectorsList, a.aiDetectorsList)
	s.Handle(rpc.MethodAIDetectorsAddPack, a.aiDetectorsAddPack)
	s.Handle(rpc.MethodAIAddCancel, a.aiAddCancel)
	s.Handle(rpc.MethodAIDraftOpen, a.aiDraftOpen)
	s.Handle(rpc.MethodAIDraftDrop, a.aiDraftDrop)
	s.Handle(rpc.MethodAIDraftTry, a.aiDraftTry)
	s.Handle(rpc.MethodAIDraftAdd, a.aiDraftAdd)
	s.Handle(rpc.MethodAIModelExport, a.aiModelExport)
	s.Handle(rpc.MethodAIMarketList, a.aiMarketList)
	s.Handle(rpc.MethodAIMarketInstall, a.aiMarketInstall)
	s.Handle(rpc.MethodAICloudList, a.aiCloudList)
	s.Handle(rpc.MethodAICloudServiceSet, a.aiCloudServiceSet)
	s.Handle(rpc.MethodAICloudServiceRemove, a.aiCloudServiceRemove)
	s.Handle(rpc.MethodAICloudChecksSet, a.aiCloudChecksSet)
	s.Handle(rpc.MethodAICloudChecksTest, a.aiCloudChecksTest)
	s.Handle(rpc.MethodAIDetectorsAddHTTP, a.aiDetectorsAddHTTP)
	s.Handle(rpc.MethodAIDetectorsTest, a.aiDetectorsTest)
	s.Handle(rpc.MethodAIDetectorsSelect, a.aiDetectorsSelect)
	s.Handle(rpc.MethodAIDetectorsRemove, a.aiDetectorsRemove)
	s.Handle(rpc.MethodAIFilesRemove, a.aiFilesRemove)
	s.Handle(rpc.MethodAILiveStart, a.aiLiveStart)
	s.Handle(rpc.MethodAILiveStop, a.aiLiveStop)
	s.Handle(rpc.MethodAILiveList, a.aiLiveList)
	s.Handle(rpc.MethodAIWatch, a.aiWatch)
}

func (a *App) aiDownload(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if a.aiAssets == nil {
		return rpc.AIDownload{State: "done"}, nil
	}
	if !a.aiAssets.Supported() {
		return nil, rpc.NewError(rpc.CodeUnsupported, "AI detection is not available for this computer")
	}
	a.aiAssets.Install()
	return a.aiAssets.Progress(), nil
}

func (a *App) aiChannel(ctx context.Context, deviceID string, channel int) error {
	if deviceID == "" || channel < 1 {
		return invalid("Invalid parameters")
	}
	d, err := a.d.Store.GetDevice(ctx, deviceID)
	if err != nil {
		return mapErr(err)
	}
	_, err = findChannel(d, channel)
	return err
}

func (a *App) aiResult(ctx context.Context, deviceID string, channel int) (rpc.AISettingsResult, error) {
	cs, err := ai.GetSettings(ctx, a.d.Store, deviceID, channel)
	if err != nil {
		return rpc.AISettingsResult{}, err
	}
	res := rpc.AISettingsResult{Enabled: cs.Enabled, Config: rpc.AIChannelConfig{
		Kinds: cs.Kinds, Sensitivity: cs.Sensitivity, Zones: cs.Zones, CooldownSec: cs.CooldownSec, Rules: cs.Rules, Plates: cs.Plates, People: cs.People,
		Models: modelUses(cs.Models), Detail: cs.Detail}}
	if res.Config.Rules == nil {
		res.Config.Rules = []rules.Spec{}
	}
	if res.Config.Kinds == nil {
		res.Config.Kinds = []string{}
	}
	if res.Config.Zones == nil {
		res.Config.Zones = []zone.Zone{}
	}
	if res.Config.Sensitivity == "" {
		res.Config.Sensitivity = zone.Medium
	}
	res.Detector = a.activeDetector(ctx)
	res.Detectors = a.channelDetectors(ctx, cs)
	res.Classes = a.channelClasses(ctx, cs)
	if res.Classes == nil {
		res.Classes = []string{}
	}
	if a.ai != nil {
		st := a.ai.Status()
		res.Available = st.Error == "" || st.Running
		res.Running, res.Provider, res.Error = st.Running, st.Provider, st.Error
		if res.Detector.Kind == registry.KindBuiltin {
			res.Model = st.Model
		}
		if x := a.aiAssets; x != nil && !x.Ready() {
			// Missing files are not an error: they are fetched on first use.
			p := x.Progress()
			res.Download = &p
			res.Available = x.Supported()
			if res.Error == ai.ErrNoAssets {
				res.Error = ""
			}
		}
	} else {
		res.Error = "AI detection is not installed"
	}
	return res, nil
}

func (a *App) aiSettingsGet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIChannelParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if err := a.aiChannel(ctx, p.DeviceID, p.Channel); err != nil {
		return nil, err
	}
	return a.aiResult(ctx, p.DeviceID, p.Channel)
}

func (a *App) aiSettingsSet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AISettingsPatch
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if err := a.aiChannel(ctx, p.DeviceID, p.Channel); err != nil {
		return nil, err
	}
	cs, err := ai.GetSettings(ctx, a.d.Store, p.DeviceID, p.Channel)
	if err != nil {
		return nil, err
	}
	if p.Enabled != nil {
		cs.Enabled = *p.Enabled
	}
	if p.Kinds != nil {
		cs.Kinds = *p.Kinds
	}
	if p.Sensitivity != nil {
		cs.Sensitivity = *p.Sensitivity
	}
	if p.Zones != nil {
		cs.Zones = *p.Zones
		if p.Rules == nil {
			cs.Rules, _ = rules.Prune(cs.Rules, cs.Zones)
		}
		if p.Models == nil {
			cs.Models = ai.PruneModels(cs.Models, cs.Zones)
		}
	}
	if p.Rules != nil {
		cs.Rules = *p.Rules
	}
	if p.CooldownSec != nil {
		cs.CooldownSec = *p.CooldownSec
	}
	if p.Plates != nil {
		cs.Plates = *p.Plates
	}
	if p.People != nil {
		cs.People = *p.People
	}
	if p.Detail != nil {
		cs.Detail = *p.Detail
	}
	if p.Models != nil {
		cs.Models = nil
		for _, u := range *p.Models {
			if err := a.knownModel(ctx, u.ID); err != nil {
				return nil, err
			}
			cs.Models = append(cs.Models, ai.ModelUse(u))
		}
	}
	if err := ai.PutSettings(ctx, a.d.Store, p.DeviceID, p.Channel, cs); err != nil {
		if errors.Is(err, zone.ErrInvalid) {
			return nil, invalid("Invalid AI settings")
		}
		return nil, err
	}
	if p.Zones != nil {
		if err := a.pruneRuleZones(ctx, p.DeviceID, p.Channel, cs); err != nil {
			return nil, err
		}
	}
	if a.ai != nil {
		a.ai.Changed()
	}
	a.NotifyAIStatus()
	if cs.Enabled && a.needsRuntime(ctx, cs) && a.aiAssets != nil && !a.aiAssets.Ready() && a.aiAssets.Supported() {
		a.aiAssets.Install()
	}
	a.log.Info("ai settings changed", "device", p.DeviceID, "channel", p.Channel, "enabled", cs.Enabled, "zones", len(cs.Zones), "rules", len(cs.Rules), "plates", cs.Plates, "people", cs.People, "models", len(cs.Models))
	return a.aiResult(ctx, p.DeviceID, p.Channel)
}
