package app_test

import (
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
	"github.com/vnvr-app/vnvr-desktop/core/internal/alerts"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func ptr[T any](v T) *T { return &v }

var gateZone = zone.Zone{ID: "gate", Name: "Cổng", Points: []zone.Point{{X: 0.1, Y: 0.5}, {X: 0.6, Y: 0.5}, {X: 0.6, Y: 1}, {X: 0.1, Y: 1}}}

func TestAISettingsPatchAndRuleZones(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	f := &fakeAI{}
	e.app.SetAI(f)

	var res rpc.AISettingsResult
	if err := call(c, rpc.MethodAISettingsGet, rpc.AIChannelParams{DeviceID: d.ID, Channel: 2}, &res); err != nil {
		t.Fatal(err)
	}
	if res.Config.Sensitivity != "medium" || res.Config.Zones == nil || res.Config.Kinds == nil || len(res.Classes) == 0 {
		t.Fatalf("defaults %+v", res)
	}
	// Zones and kinds without touching enabled.
	patch := rpc.AISettingsPatch{DeviceID: d.ID, Channel: 2, Kinds: &[]string{"person", "motorcycle"}, Sensitivity: ptr("high"), Zones: &[]zone.Zone{gateZone}, CooldownSec: ptr(30)}
	if err := call(c, rpc.MethodAISettingsSet, patch, &res); err != nil {
		t.Fatal(err)
	}
	if res.Enabled || len(res.Config.Zones) != 1 || res.Config.Kinds[1] != "motorbike" || res.Config.Sensitivity != "high" || res.Config.CooldownSec != 30 {
		t.Fatalf("after patch %+v", res)
	}
	// Turning it on keeps the filter; so does setMany.
	if err := call(c, rpc.MethodAISettingsSet, rpc.AISettingsPatch{DeviceID: d.ID, Channel: 2, Enabled: ptr(true)}, &res); err != nil || !res.Enabled || len(res.Config.Zones) != 1 {
		t.Fatalf("enable %+v %v", res, err)
	}
	if err := call(c, rpc.MethodAISettingsSetMany, rpc.AISettingsSetManyParams{Items: []rpc.AISettingsSetParams{{DeviceID: d.ID, Channel: 2, Enabled: false}}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := call(c, rpc.MethodAISettingsGet, rpc.AIChannelParams{DeviceID: d.ID, Channel: 2}, &res); err != nil || res.Enabled || len(res.Config.Zones) != 1 {
		t.Fatalf("setMany lost the filter %+v %v", res, err)
	}
	// Limits.
	five := []zone.Zone{}
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		five = append(five, zone.Zone{ID: id, Points: gateZone.Points})
	}
	for _, bad := range []rpc.AISettingsPatch{
		{DeviceID: d.ID, Channel: 2, Zones: &five},
		{DeviceID: d.ID, Channel: 2, Zones: &[]zone.Zone{{ID: "x", Points: gateZone.Points[:2]}}},
		{DeviceID: d.ID, Channel: 2, Sensitivity: ptr("max")},
		{DeviceID: d.ID, Channel: 2, Kinds: &[]string{"Not A Class"}},
		{DeviceID: d.ID, Channel: 2, CooldownSec: ptr(-5)},
	} {
		wantCode(t, call(c, rpc.MethodAISettingsSet, bad, nil), rpc.CodeInvalid)
	}

	// A channel AI part using the gate zone; an unknown zone is refused.
	part := alerts.Part{Enabled: true, Kinds: []model.EventKind{model.EventPerson}, Zones: []string{"gate"}}
	set := func(ch int, scope string, p *alerts.Part) rpc.AlertRuleSetParams {
		return rpc.AlertRuleSetParams{DeviceID: d.ID, Channel: ch, Scope: scope, Part: p}
	}
	var rules rpc.AlertRulesResult
	if err := call(c, rpc.MethodAlertsRulesSet, set(2, alerts.ScopeAI, &part), &rules); err != nil {
		t.Fatal(err)
	}
	if len(rules.Rules) != 1 || rules.Rules[0].Rule.AI == nil || rules.Rules[0].Rule.AI.CooldownSec != alerts.DefaultCooldown || rules.Rules[0].Rule.Camera != nil {
		t.Fatalf("rules %+v", rules)
	}
	other := part
	other.Zones = []string{"yard"}
	wantCode(t, call(c, rpc.MethodAlertsRulesSet, set(2, alerts.ScopeAI, &other), nil), rpc.CodeInvalid)
	// Zones on a device rule or on the camera part, video loss for the AI,
	// an unknown scope, a missing channel or device.
	wantCode(t, call(c, rpc.MethodAlertsRulesSet, set(0, alerts.ScopeAI, &part), nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodAlertsRulesSet, set(2, alerts.ScopeCamera, &part), nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodAlertsRulesSet, set(2, alerts.ScopeAI, &alerts.Part{Enabled: true, Kinds: []model.EventKind{model.EventVideoLoss}}), nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodAlertsRulesSet, set(2, "cloud", &part), nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodAlertsRulesSet, set(99, alerts.ScopeAI, &part), nil), rpc.CodeNotFound)
	wantCode(t, call(c, rpc.MethodAlertsRulesSet, rpc.AlertRuleSetParams{DeviceID: "nope", Channel: 1, Scope: alerts.ScopeAI, Part: &part}, nil), rpc.CodeNotFound)

	// The camera part of the same channel is stored next to the AI part.
	cam := alerts.Part{Enabled: true, Kinds: []model.EventKind{model.EventTamper, model.EventVideoLoss}}
	if err := call(c, rpc.MethodAlertsRulesSet, set(2, alerts.ScopeCamera, &cam), &rules); err != nil {
		t.Fatal(err)
	}
	if len(rules.Rules) != 1 || rules.Rules[0].Rule.AI == nil || rules.Rules[0].Rule.Camera == nil {
		t.Fatalf("both parts %+v", rules.Rules)
	}

	// Deleting the zone removes it from the AI part.
	if err := call(c, rpc.MethodAISettingsSet, rpc.AISettingsPatch{DeviceID: d.ID, Channel: 2, Zones: &[]zone.Zone{}}, nil); err != nil {
		t.Fatal(err)
	}
	rules = rpc.AlertRulesResult{} // decoding into old slices would keep old zones
	if err := call(c, rpc.MethodAlertsRulesList, nil, &rules); err != nil {
		t.Fatal(err)
	}
	if len(rules.Rules) != 1 || len(rules.Rules[0].Rule.AI.Zones) != 0 {
		t.Fatalf("zone not pruned %+v", rules.Rules)
	}
	// A device default next to it; then the channel's parts are removed one
	// by one: the row goes when both are gone.
	dev := alerts.Part{Enabled: true, Kinds: []model.EventKind{model.EventLine}}
	if err := call(c, rpc.MethodAlertsRulesSet, set(0, alerts.ScopeCamera, &dev), &rules); err != nil || len(rules.Rules) != 2 {
		t.Fatalf("device rule %+v %v", rules, err)
	}
	if err := call(c, rpc.MethodAlertsRulesSet, set(2, alerts.ScopeAI, nil), &rules); err != nil || len(rules.Rules) != 2 {
		t.Fatalf("remove AI part %+v %v", rules, err)
	}
	if err := call(c, rpc.MethodAlertsRulesSet, set(2, alerts.ScopeCamera, nil), &rules); err != nil || len(rules.Rules) != 1 || rules.Rules[0].Channel != 0 {
		t.Fatalf("delete %+v %v", rules, err)
	}
	// Removing the device removes its rules.
	if err := call(c, rpc.MethodDevicesRemove, rpc.DeviceIDParams{DeviceID: d.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if err := call(c, rpc.MethodAlertsRulesList, nil, &rules); err != nil || len(rules.Rules) != 0 {
		t.Fatalf("after remove %+v %v", rules, err)
	}
}
