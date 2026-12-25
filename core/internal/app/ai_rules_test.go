package app_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/rules"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/stats"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/violations"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// Rules are part of a channel's AI settings; violations are listed,
// reviewed and linked to their object.
func TestAIRulesAndViolations(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	e.app.SetAI(&fakeAI{})

	var types rpc.AIRulesTypesResult
	if err := call(c, rpc.MethodAIRulesTypes, nil, &types); err != nil || len(types.Types) != 11 || !types.Types[0].Ready || types.Types[0].Type != "line_cross" {
		t.Fatalf("types %+v %v", types, err)
	}

	line := zone.Zone{ID: "l1", Type: zone.TypeLine, Points: []zone.Point{{X: 0.2, Y: 0.5}, {X: 0.8, Y: 0.5}}}
	loiter := rules.Spec{ID: "r1", Type: "loiter", Name: "Cổng", Zones: []string{"gate"}, Params: map[string]any{"seconds": 90}, Enabled: true}
	cross := rules.Spec{ID: "r2", Type: "line_cross", Zones: []string{"l1"}, Enabled: true}
	var res rpc.AISettingsResult
	patch := rpc.AISettingsPatch{DeviceID: d.ID, Channel: 2, Zones: &[]zone.Zone{gateZone, line}, Rules: &[]rules.Spec{loiter, cross}}
	if err := call(c, rpc.MethodAISettingsSet, patch, &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Config.Rules) != 2 || res.Config.Rules[0].Num("seconds") != 90 || res.Config.Rules[1].Str("dir") != "in" ||
		res.Config.Rules[1].Classes[0] != "person" {
		t.Fatalf("rules %+v", res.Config.Rules)
	}
	for _, bad := range [][]rules.Spec{
		{{ID: "r1", Type: "no_parking", Zones: []string{"gate"}}},
		{{ID: "r1", Type: "loiter", Zones: []string{"l1"}}},
		{{ID: "r1", Type: "loiter", Zones: []string{"gate"}, Params: map[string]any{"seconds": 1}}},
	} {
		wantCode(t, call(c, rpc.MethodAISettingsSet, rpc.AISettingsPatch{DeviceID: d.ID, Channel: 2, Rules: &bad}, nil), rpc.CodeInvalid)
	}
	// Removing the line drops the rule that used it.
	if err := call(c, rpc.MethodAISettingsSet, rpc.AISettingsPatch{DeviceID: d.ID, Channel: 2, Zones: &[]zone.Zone{gateZone}}, &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Config.Rules) != 1 || res.Config.Rules[0].ID != "r1" {
		t.Fatalf("after zones %+v", res.Config.Rules)
	}

	// Violations.
	wantCode(t, call(c, rpc.MethodAIViolationsList, rpc.AIViolationsListParams{}, nil), rpc.CodeUnsupported)
	vs := &violations.Store{DB: e.store.DB(), Dir: filepath.Join(t.TempDir(), "v")}
	e.app.SetViolations(vs)
	e.app.SetStats(&stats.Store{DB: e.store.DB()})
	at := time.Now().UTC().Truncate(time.Millisecond)
	ev, err := e.store.PutEvent(t.Context(), model.Event{DeviceID: d.ID, Channel: 2, Kind: model.EventViolation, Raw: "loiter", Start: at, Source: model.SourceAI})
	if err != nil {
		t.Fatal(err)
	}
	msg := proto.Message{Type: proto.TypeViolation, Rule: "r1", RuleType: "loiter", Key: 5, Class: "person", Start: at.Add(-90 * time.Second), At: at,
		Zone: "gate", Detail: map[string]any{"seconds": 90.0}, JPEG: []byte{0xFF, 0xD8, 0xFF, 0xD9}}
	e.app.RecordViolation(d.ID, 2, msg, ev)
	e.app.RecordObject(d.ID, 2, proto.Message{Type: proto.TypeObject, Key: 5, Kind: "person", Class: "person", Start: at.Add(-2 * time.Minute), End: at.Add(time.Minute), Dir: proto.DirPass})

	var list rpc.AIViolationsListResult
	if err := call(c, rpc.MethodAIViolationsList, rpc.AIViolationsListParams{Channels: []rpc.AISearchChannel{{DeviceID: d.ID, Channel: 2}}}, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Violations) != 1 || list.Unreviewed != 1 {
		t.Fatalf("list %+v", list)
	}
	v := list.Violations[0]
	if v.EventID != ev.ID || v.ObjectID == 0 || v.Status != violations.StatusNew || v.Pictures != violations.PicScene {
		t.Fatalf("violation %+v", v)
	}
	var pic rpc.SnapshotResult
	if err := call(c, rpc.MethodAIViolationsPicture, rpc.AIViolationsPictureParams{ID: v.ID}, &pic); err != nil || len(pic.Data) != 4 || pic.Mime != "image/jpeg" {
		t.Fatalf("picture %+v %v", pic, err)
	}
	var reviewed violations.Violation
	if err := call(c, rpc.MethodAIViolationsReview, rpc.AIViolationsReviewParams{ID: v.ID, Status: "confirmed", Note: " ok "}, &reviewed); err != nil {
		t.Fatal(err)
	}
	if reviewed.Status != "confirmed" || reviewed.ReviewedBy != "local" || reviewed.Note != "ok" {
		t.Fatalf("reviewed %+v", reviewed)
	}
	wantCode(t, call(c, rpc.MethodAIViolationsReview, rpc.AIViolationsReviewParams{ID: v.ID, Status: "maybe"}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodAIViolationsReview, rpc.AIViolationsReviewParams{ID: 999, Status: "dismissed"}, nil), rpc.CodeNotFound)
	wantCode(t, call(c, rpc.MethodAIViolationsPicture, rpc.AIViolationsPictureParams{ID: 999}, nil), rpc.CodeNotFound)
	wantCode(t, call(c, rpc.MethodAIViolationsList, rpc.AIViolationsListParams{Status: "x"}, nil), rpc.CodeInvalid)
	if dev, ch, ok := e.app.ViolationChannel(t.Context(), v.ID); !ok || dev != d.ID || ch != 2 {
		t.Fatal("violation channel")
	}
}
