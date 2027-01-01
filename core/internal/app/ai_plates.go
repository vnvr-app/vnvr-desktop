package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/plate"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/scan"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/stats"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// Licence plates: the sidecar votes each
// vehicle track's plate; RecordObject stores it next to the object, and
// ai.plates.search finds it again.

// SetPlates sets the plate store; nil turns ai.plates.search off.
func (a *App) SetPlates(s *plate.Store) { a.plates.Store(s) }

var errNoPlates = rpc.NewError(rpc.CodeUnsupported, "Plate search is not available")

// recordPlate stores the plate fields of an object line, if any.
func (a *App) recordPlate(ctx context.Context, objectID int64, deviceID string, channel int, msg proto.Message) {
	ps := a.plates.Load()
	if ps == nil {
		return
	}
	// A vehicle never looked at (too small, or many at once) is still kept
	// with its picture on a camera that reads plates.
	unread := msg.PlateConfidence == ""
	if unread && !a.keepUnread(ctx, deviceID, channel, msg) {
		return
	}
	r := plateRecord(objectID, deviceID, channel, msg)
	id, err := ps.Add(ctx, r)
	if err != nil {
		a.log.Warn("ai: plate not stored", "device", deviceID, "channel", channel, "err", err)
		return
	}
	a.notify(rpc.NotifyAIPlates, struct{}{})
	if !unread { // too little was seen of it to count as a pass
		a.recordGatePass(ctx, deviceID, channel, msg, id)
		a.flowPlate(deviceID, channel, msg)
	}
}

func (a *App) keepUnread(ctx context.Context, deviceID string, channel int, msg proto.Message) bool {
	if !plate.VehicleClass(msg.Class) || len(msg.Vehicle()) == 0 || ai.IsOff(ctx, a.d.Store, ai.ModuleVisits) && ai.IsOff(ctx, a.d.Store, ai.ModuleVehicle) {
		return false
	}
	cs, err := ai.GetSettings(ctx, a.d.Store, deviceID, channel)
	return err == nil && cs.Plates
}

func plateRecord(objectID int64, deviceID string, channel int, msg proto.Message) plate.Record {
	r := plate.Record{ObjectID: objectID, DeviceID: deviceID, Channel: channel, Class: msg.Class, First: msg.Start, Last: msg.End,
		Text: msg.Plate, Score: msg.PlateScore, Confidence: msg.PlateConfidence, Looks: msg.PlateLooks, Color: msg.PlateColor,
		PlateJPEG: msg.PlateJPEG, VehicleJPEG: msg.Vehicle()}
	for _, alt := range msg.PlateAlts {
		r.Alts = append(r.Alts, plate.Alt{Text: alt.Text, Score: alt.Score})
	}
	if r.Confidence == "" {
		r.Confidence = plate.Unreadable
	}
	return r
}

func (a *App) registerPlates(s *rpc.Server) {
	s.Handle(rpc.MethodAIPlatesSearch, a.aiPlatesSearch)
	s.Handle(rpc.MethodAIPlatesRecent, a.aiPlatesRecent)
	s.Handle(rpc.MethodAIPlatesLog, a.aiPlatesLog)
	s.Handle(rpc.MethodAIPlateClassesGet, a.aiPlateClassesGet)
	s.Handle(rpc.MethodAIPlateClassesSet, a.aiPlateClassesSet)
}

// plateClassesKey keeps the user's plate classes (JSON plate.Classes). It
// is written only through ai.plates.classes.set, which validates it.
const plateClassesKey = "ai.plateClasses"

// plateClasses are the classes in effect. Until the user chooses, a
// Vietnamese-language app uses Vietnam's preset and any other none: plate
// colours mean different things in each country.
func (a *App) plateClasses(ctx context.Context) plate.Classes {
	if v, err := a.d.Store.GetSetting(ctx, plateClassesKey); err == nil {
		var c plate.Classes
		if json.Unmarshal([]byte(v), &c) == nil && c.Check() == nil {
			return c
		}
	}
	if lang, err := a.d.Store.GetSetting(ctx, "ui.language"); err == nil && strings.HasPrefix(strings.ToLower(lang), "vi") {
		return plate.Classes{Scheme: plate.SchemeVN}
	}
	return plate.Classes{Scheme: plate.SchemeOff}
}

func plateClassesResult(c plate.Classes) rpc.AIPlateClassesResult {
	res := rpc.AIPlateClassesResult{Classes: c, Effective: c.List(), Presets: plate.Presets}
	if res.Effective == nil {
		res.Effective = []plate.Class{}
	}
	for _, n := range plate.PlateColors {
		res.Colors = append(res.Colors, string(n))
	}
	return res
}

func (a *App) aiPlateClassesGet(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
	return plateClassesResult(a.plateClasses(ctx)), nil
}

func (a *App) aiPlateClassesSet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var c plate.Classes
	if err := rpc.DecodeParams(raw, &c); err != nil {
		return nil, err
	}
	if err := c.Check(); err != nil {
		return nil, invalid("Invalid plate classes")
	}
	b, _ := json.Marshal(c)
	if err := a.d.Store.SetSetting(ctx, plateClassesKey, string(b)); err != nil {
		return nil, err
	}
	a.log.Info("ai plate classes changed", "scheme", c.Scheme, "classes", len(c.List()))
	return plateClassesResult(c), nil
}

func (a *App) aiPlatesSearch(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	ps := a.plates.Load()
	if ps == nil {
		return nil, errNoPlates
	}
	var p rpc.AIPlatesSearchParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	q := plate.SearchQuery{From: p.From, To: p.To, Confidence: p.Confidence, Limit: p.Limit,
		Classes: a.plateClasses(ctx), ClassIDs: p.Classes, Colors: p.Colors,
		Query: plate.Query{Text: p.Plate.Text, Mode: p.Plate.Mode, MaxDistance: p.Plate.MaxDistance}}
	for _, c := range p.Channels {
		q.Channels = append(q.Channels, plate.Channel{DeviceID: c.DeviceID, Channel: c.Channel})
	}
	if err := q.Check(); err != nil {
		return nil, invalid("Invalid parameters")
	}
	for _, c := range q.Channels {
		d, _, _, err := a.loadDevice(ctx, c.DeviceID)
		if err != nil {
			return nil, err
		}
		if _, err := findChannel(d, c.Channel); err != nil {
			return nil, err
		}
	}
	// The recordings not read yet are read now, so vehicles that passed
	// while nothing was monitoring are found too.
	var started scan.Result
	scanErrText := ""
	if p.Scan && a.scanner != nil {
		sq := scan.Query{From: p.From, To: p.To, Plates: true}
		for _, c := range p.Channels {
			sq.Channels = append(sq.Channels, scan.Channel{DeviceID: c.DeviceID, Channel: c.Channel})
		}
		var err error
		if started, err = a.scanner.Search(ctx, sq); errors.Is(err, scan.ErrInvalid) {
			scanErrText = "Recordings are only read for at most 7 days and 16 cameras at once"
		} else if err != nil {
			a.log.Warn("ai: cannot read recordings for plates", "err", err)
			var re *rpc.Error
			if errors.As(mapErr(err), &re) {
				scanErrText = re.Message
			}
		}
	}
	res, err := ps.Search(ctx, q)
	if errors.Is(err, plate.ErrInvalid) {
		return nil, invalid("Invalid parameters")
	}
	if err != nil {
		return nil, mapErr(err)
	}
	return rpc.AIPlatesSearchResult{SearchResult: res, JobID: started.JobID, Coverage: started.Coverage, ScanError: scanErrText}, nil
}

func (a *App) aiPlatesRecent(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	ps := a.plates.Load()
	if ps == nil {
		return nil, errNoPlates
	}
	var p rpc.AIPlatesRecentParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	hits, more, err := ps.Recent(ctx, plate.RecentQuery{Before: p.Before, ReadOnly: p.ReadOnly, Limit: p.Limit, Classes: a.plateClasses(ctx)})
	if errors.Is(err, plate.ErrInvalid) {
		return nil, invalid("Invalid parameters")
	}
	if err != nil {
		return nil, mapErr(err)
	}
	return rpc.AIPlatesRecentResult{Plates: hits, More: more}, nil
}

func (a *App) aiPlatesLog(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	ps := a.plates.Load()
	if ps == nil {
		return nil, errNoPlates
	}
	var p rpc.AIPlatesLogParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	page, err := ps.Log(ctx, plate.LogQuery{Text: p.Text, Near: p.Near, Status: p.Status, DeviceID: p.DeviceID, Channel: p.Channel, Class: p.Class,
		From: p.From, To: p.To, FromTime: p.FromTime, ToTime: p.ToTime, List: p.List, Group: p.Group, Offset: p.Offset, Limit: p.Limit, Classes: a.plateClasses(ctx)})
	if errors.Is(err, plate.ErrInvalid) {
		return nil, invalid("Invalid parameters")
	}
	if err != nil {
		return nil, mapErr(err)
	}
	return page, nil
}

// RecordScanPlate stores a plate read from a recording, unless it is known
// already. It is not a pass through a gate: it happened some time ago.
func (a *App) RecordScanPlate(ctx context.Context, ch scan.Channel, msg proto.Message) bool {
	ps := a.plates.Load()
	if ps == nil {
		return false
	}
	r := plateRecord(0, ch.DeviceID, ch.Channel, msg)
	r.Source = "scan"
	if seen, err := ps.Seen(ctx, r); err != nil || seen {
		return false
	}
	if _, err := ps.Add(ctx, r); err != nil {
		a.log.Warn("ai: plate not stored", "device", ch.DeviceID, "channel", ch.Channel, "err", err)
		return false
	}
	return true
}

// recordObjectPlate stores an object and then its plate; RecordObject
// calls it when the object has plate fields.
func (a *App) recordObjectPlate(ctx context.Context, st *stats.Store, deviceID string, channel int, msg proto.Message) (int64, error) {
	o := stats.FromMessage(deviceID, channel, msg)
	o.NotCounted = ai.IsOff(ctx, a.d.Store, ai.ModuleCount)
	id, err := st.Record(ctx, o)
	if err != nil {
		return 0, err
	}
	a.recordPlate(ctx, id, deviceID, channel, msg)
	return id, nil
}
