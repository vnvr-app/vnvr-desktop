package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/rules"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/violations"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// Rules and violations: rules are part of a
// channel's AI settings (ai.settings.set); the AI manager hands every
// violation to RecordViolation; ai.violations.* list and review them.

// SetViolations sets the store of violations; nil turns ai.violations.* off.
func (a *App) SetViolations(s *violations.Store) { a.violations.Store(s) }

// RecordViolation stores one "violation" line of a live channel and its
// picture (ai.Options.Violation); e is its event, already stored.
func (a *App) RecordViolation(deviceID string, channel int, msg proto.Message, e model.Event) {
	st := a.violations.Load()
	if st == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	v := violations.FromMessage(deviceID, channel, msg)
	v.EventID = e.ID
	if _, err := st.Record(ctx, v, msg.JPEG); err != nil {
		a.log.Warn("ai: violation not stored", "device", deviceID, "channel", channel, "rule", msg.Rule, "err", err)
	}
}

// ViolationChannel says which camera violation id belongs to (the Hub's
// check for remote reviews).
func (a *App) ViolationChannel(ctx context.Context, id int64) (string, int, bool) {
	st := a.violations.Load()
	if st == nil {
		return "", 0, false
	}
	v, err := st.Get(ctx, id)
	if err != nil {
		return "", 0, false
	}
	return v.DeviceID, v.Channel, true
}

var errNoViolations = rpc.NewError(rpc.CodeUnsupported, "AI rules are not available")

func (a *App) registerRules(s *rpc.Server) {
	s.Handle(rpc.MethodAIRulesTypes, a.aiRulesTypes)
	s.Handle(rpc.MethodAIViolationsList, a.aiViolationsList)
	s.Handle(rpc.MethodAIViolationsReview, a.aiViolationsReview)
	s.Handle(rpc.MethodAIViolationsPicture, a.aiViolationsPicture)
}

func (a *App) aiRulesTypes(context.Context, *rpc.Session, json.RawMessage) (any, error) {
	return rpc.AIRulesTypesResult{Types: rules.Types()}, nil
}

func (a *App) aiViolationsList(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	st := a.violations.Load()
	if st == nil {
		return nil, errNoViolations
	}
	var p rpc.AIViolationsListParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	q := violations.Query{From: p.From, To: p.To, Status: p.Status, Types: p.Types, Before: p.Before, Limit: p.Limit}
	for _, c := range p.Channels {
		q.Channels = append(q.Channels, violations.Channel{DeviceID: c.DeviceID, Channel: c.Channel})
	}
	list, n, err := st.List(ctx, q)
	if errors.Is(err, violations.ErrInvalid) {
		return nil, invalid("Invalid parameters")
	}
	if err != nil {
		return nil, mapErr(err)
	}
	return rpc.AIViolationsListResult{Violations: list, Unreviewed: n}, nil
}

func (a *App) aiViolationsReview(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	st := a.violations.Load()
	if st == nil {
		return nil, errNoViolations
	}
	var p rpc.AIViolationsReviewParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	by := "local"
	if x != nil {
		if ac := x.Actor(); ac.Kind == rpc.ActorRemote && ac.Name != "" {
			by = ac.Name
		}
	}
	v, err := st.Review(ctx, p.ID, p.Status, strings.TrimSpace(p.Note), by)
	switch {
	case errors.Is(err, violations.ErrInvalid):
		return nil, invalid("Invalid parameters")
	case errors.Is(err, violations.ErrNotFound):
		return nil, rpc.NewError(rpc.CodeNotFound, "Violation not found")
	case err != nil:
		return nil, mapErr(err)
	}
	return v, nil
}

func (a *App) aiViolationsPicture(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	st := a.violations.Load()
	if st == nil {
		return nil, errNoViolations
	}
	var p rpc.AIViolationsPictureParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	img, err := st.Picture(ctx, p.ID)
	if err != nil {
		return nil, rpc.NewError(rpc.CodeNotFound, "No picture for this violation")
	}
	mime := http.DetectContentType(img)
	if !strings.HasPrefix(mime, "image/") {
		mime = "image/jpeg"
	}
	return rpc.SnapshotResult{Mime: mime, Data: img}, nil
}
