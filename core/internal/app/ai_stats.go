package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/stats"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// Objects and counts: the AI manager hands
// every finished track to RecordObject, ai.stats adds them up.

// SetStats sets the store of objects and counts; nil turns ai.stats off.
func (a *App) SetStats(s *stats.Store) { a.stats.Store(s) }

// RecordObject stores one "object" line of a live channel (ai.Options.Objects).
func (a *App) RecordObject(deviceID string, channel int, msg proto.Message) {
	st := a.stats.Load()
	if st == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	id, err := a.recordObjectPlate(ctx, st, deviceID, channel, msg)
	if err != nil {
		a.log.Warn("ai: object not stored", "device", deviceID, "channel", channel, "err", err)
		return
	}
	if vs := a.violations.Load(); vs != nil {
		_ = vs.LinkObject(ctx, deviceID, channel, msg.Key, msg.Start, msg.End, id)
	}
}

var errNoStats = rpc.NewError(rpc.CodeUnsupported, "AI counts are not available")

func (a *App) registerStats(s *rpc.Server) {
	s.Handle(rpc.MethodAIStats, a.aiStats)
	s.Handle(rpc.MethodAIObjectsList, a.aiObjectsList)
	s.Handle(rpc.MethodAICountsAdjust, a.aiCountsAdjust)
}

func (a *App) aiObjectsList(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	st := a.stats.Load()
	if st == nil {
		return nil, errNoStats
	}
	var p rpc.AIObjectsListParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	q := stats.ObjectQuery{From: p.From, To: p.To, Kinds: p.Kinds, Classes: p.Classes, Colors: p.Colors, Colors2: p.Colors2, ExactColor: p.ExactColor,
		Dirs: p.Dirs, Confidence: p.Confidence, Cursor: p.Cursor, Limit: p.Limit}
	for _, c := range p.Channels {
		q.Channels = append(q.Channels, stats.Channel{DeviceID: c.DeviceID, Channel: c.Channel})
	}
	if err := q.Check(); err != nil {
		return nil, invalid("Invalid parameters")
	}
	if err := a.checkChannels(ctx, q.Channels); err != nil {
		return nil, err
	}
	res, err := st.List(ctx, q)
	if errors.Is(err, stats.ErrInvalid) {
		return nil, invalid("Invalid parameters")
	}
	if err != nil {
		return nil, mapErr(err)
	}
	return res, nil
}

// checkChannels refuses cameras that do not exist.
func (a *App) checkChannels(ctx context.Context, chs []stats.Channel) error {
	for _, c := range chs {
		d, _, _, err := a.loadDevice(ctx, c.DeviceID)
		if err != nil {
			return err
		}
		if _, err := findChannel(d, c.Channel); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) aiStats(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	st := a.stats.Load()
	if st == nil {
		return nil, errNoStats
	}
	var p rpc.AIStatsParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	q := stats.Query{From: p.From, To: p.To, Bucket: p.Bucket, UTCOffsetMin: p.UTCOffsetMin, Classes: p.Classes}
	for _, c := range p.Channels {
		q.Channels = append(q.Channels, stats.Channel{DeviceID: c.DeviceID, Channel: c.Channel})
	}
	if err := q.Check(); err != nil {
		return nil, invalid("Invalid parameters")
	}
	if err := a.checkChannels(ctx, q.Channels); err != nil {
		return nil, err
	}
	res, err := st.Stats(ctx, q)
	if errors.Is(err, stats.ErrInvalid) {
		return nil, invalid("Invalid parameters")
	}
	if err != nil {
		return nil, mapErr(err)
	}
	return res, nil
}

func (a *App) aiCountsAdjust(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	st := a.stats.Load()
	if st == nil {
		return nil, errNoStats
	}
	var p rpc.AICountsAdjustParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	ch := stats.Channel{DeviceID: p.DeviceID, Channel: p.Channel}
	if err := a.checkChannels(ctx, []stats.Channel{ch}); err != nil {
		return nil, err
	}
	var err error
	if p.Clear {
		err = st.ClearAdjust(ctx, ch, p.From)
	} else {
		want := map[string]stats.Target{}
		if p.Vehicle != nil {
			want[stats.GroupVehicle] = stats.Target{In: p.Vehicle.In, Out: p.Vehicle.Out}
		}
		if p.Person != nil {
			want[stats.GroupPerson] = stats.Target{In: p.Person.In, Out: p.Person.Out}
		}
		err = st.Adjust(ctx, ch, p.From, want)
	}
	if errors.Is(err, stats.ErrInvalid) {
		return nil, invalid("Invalid parameters")
	}
	if err != nil {
		return nil, mapErr(err)
	}
	return map[string]any{}, nil
}
