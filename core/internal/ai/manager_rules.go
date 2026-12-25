package ai

import (
	"context"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/rules"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// activeRules are the enabled rules the sidecar runs (nil: none).
func (cs ChannelSettings) activeRules() []rules.Spec {
	var out []rules.Spec
	for _, r := range cs.Rules {
		if r.Enabled {
			out = append(out, r)
		}
	}
	return out
}

// violation turns a "violation" line into an event (kind violation, Raw the
// rule type, at the moment it became one: alert rules then see a fresh
// event even for a car parked an hour) and hands it to Options.Violation.
// The channel's cooldown does not apply: each violation is already one per
// track or gathering, and alerts have their own budget.
func (c *channelEvents) violation(ctx context.Context, msg proto.Message) {
	m := c.m
	if msg.At.IsZero() || msg.Rule == "" {
		return
	}
	e := model.Event{DeviceID: c.k.device, Channel: c.k.channel, Kind: model.EventViolation, Start: msg.At, End: msg.At,
		Raw: msg.RuleType, Source: model.SourceAI}
	stored, err := m.o.Store.PutEvent(ctx, e)
	if err != nil {
		m.log.Warn("ai: violation event not stored", "err", err)
		return
	}
	if msg.Zone != "" {
		stored.Zones = []string{msg.Zone}
	}
	if len(msg.JPEG) > 0 && c.savePicture(ctx, &stored, msg.JPEG) {
		stored.Snapshot = true
	}
	m.chanUpdate(c.k, func(s *ChannelState) { s.LastAt = msg.At })
	if m.o.Violation != nil {
		m.o.Violation(c.k.device, c.k.channel, msg, stored)
	}
	c.notify(stored)
}
