package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
	"github.com/vnvr-app/vnvr-desktop/core/internal/alerts"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// Per-camera alert rules. They live in the
// store's alert_rules table; the notifier keeps a copy it checks events
// against, refreshed after every change.

func (a *App) ruleStore() (store.AlertRules, error) {
	rs, ok := a.d.Store.(store.AlertRules)
	if !ok {
		return nil, rpc.NewError(rpc.CodeUnsupported, "Alert rules are not available")
	}
	return rs, nil
}

// loadAlertRules reads every rule; unreadable ones are skipped (logged).
func (a *App) loadAlertRules(ctx context.Context) ([]alerts.Stored, error) {
	rs, err := a.ruleStore()
	if err != nil {
		return nil, err
	}
	list, err := rs.ListAlertRules(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]alerts.Stored, 0, len(list))
	for _, x := range list {
		r, err := alerts.Decode(x.Rule, x.Channel)
		if err != nil {
			a.log.Warn("alerts: stored rule unreadable, ignored", "device", x.DeviceID, "channel", x.Channel)
			continue
		}
		out = append(out, alerts.Stored{DeviceID: x.DeviceID, Channel: x.Channel, Rule: r})
	}
	return out, nil
}

// refreshAlertRules hands the stored rules to the notifier.
func (a *App) refreshAlertRules(ctx context.Context) {
	list, err := a.loadAlertRules(ctx)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			a.log.Warn("alerts: cannot read rules", "err", err)
		}
		return
	}
	a.alerts.SetRules(list)
}

func (a *App) alertRulesList(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p struct{}
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	list, err := a.loadAlertRules(ctx)
	if err != nil {
		return nil, err
	}
	return rpc.AlertRulesResult{Rules: list}, nil
}

func (a *App) alertRulesSet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AlertRuleSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.DeviceID == "" || p.Channel < 0 {
		return nil, invalid("Invalid parameters")
	}
	d, err := a.d.Store.GetDevice(ctx, p.DeviceID)
	if err != nil {
		return nil, mapErr(err)
	}
	if p.Channel != alerts.DeviceChannel {
		if _, err := findChannel(d, p.Channel); err != nil {
			return nil, err
		}
	}
	if !slices.Contains(alerts.Scopes, p.Scope) {
		return nil, invalid("Invalid parameters")
	}
	rs, err := a.ruleStore()
	if err != nil {
		return nil, err
	}
	// The other part of the row stays as it is.
	cur := alerts.Rule{}
	list, err := a.loadAlertRules(ctx)
	if err != nil {
		return nil, err
	}
	for _, x := range list {
		if x.DeviceID == p.DeviceID && x.Channel == p.Channel {
			cur = x.Rule
		}
	}
	if p.Part != nil {
		part := *p.Part
		if err := part.Normalize(p.Scope, p.Channel); err != nil {
			return nil, invalid("Invalid alert rule")
		}
		if len(part.Zones) > 0 {
			cs, err := ai.GetSettings(ctx, a.d.Store, p.DeviceID, p.Channel)
			if err != nil {
				return nil, err
			}
			probe := alerts.Rule{AI: &part}
			if probe.PruneZones(zoneIDs(cs)) {
				return nil, invalid("Unknown zone")
			}
		}
		cur = cur.With(p.Scope, &part)
	} else {
		cur = cur.With(p.Scope, nil)
	}
	if cur.Empty() {
		err = rs.DeleteAlertRule(ctx, p.DeviceID, p.Channel)
	} else {
		b, _ := json.Marshal(cur)
		err = rs.PutAlertRule(ctx, store.AlertRule{DeviceID: p.DeviceID, Channel: p.Channel, Rule: string(b)})
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	a.refreshAlertRules(ctx)
	a.log.Info("alert rule changed", "device", p.DeviceID, "channel", p.Channel, "scope", p.Scope, "removed", p.Part == nil)
	list, err = a.loadAlertRules(ctx)
	if err != nil {
		return nil, err
	}
	out := []alerts.Stored{}
	for _, x := range list {
		if x.DeviceID == p.DeviceID {
			out = append(out, x)
		}
	}
	return rpc.AlertRulesResult{Rules: out}, nil
}

func (a *App) alertsRecent(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AlertsRecentParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	return rpc.AlertsRecentResult{Items: a.alerts.Recent(p.Limit)}, nil
}

// zoneIDs are the polygons an alert rule may name. Counting lines are not
// rule zones.
func zoneIDs(cs ai.ChannelSettings) []string {
	ids := make([]string, 0, len(cs.Zones))
	for _, z := range zone.Areas(cs.Zones) {
		ids = append(ids, z.ID)
	}
	return ids
}

// pruneRuleZones drops zone ids a channel no longer has from its rule
// (after ai.settings.set changed the zones).
func (a *App) pruneRuleZones(ctx context.Context, deviceID string, channel int, cs ai.ChannelSettings) error {
	rs, err := a.ruleStore()
	if err != nil {
		return nil
	}
	list, err := rs.ListAlertRules(ctx)
	if err != nil {
		return err
	}
	for _, x := range list {
		if x.DeviceID != deviceID || x.Channel != channel {
			continue
		}
		r, err := alerts.Decode(x.Rule, x.Channel)
		if err != nil || !r.PruneZones(zoneIDs(cs)) {
			return nil
		}
		b, _ := json.Marshal(r)
		if err := rs.PutAlertRule(ctx, store.AlertRule{DeviceID: deviceID, Channel: channel, Rule: string(b)}); err != nil {
			return err
		}
		a.refreshAlertRules(ctx)
	}
	return nil
}
