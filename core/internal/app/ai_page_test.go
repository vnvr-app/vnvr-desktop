package app_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/registry"
	"github.com/vnvr-app/vnvr-desktop/core/internal/audit"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func TestAIPageStatusAndBulk(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	f := &fakeAI{status: ai.Status{Running: true, Provider: "cpu"}}
	e.app.SetAI(f)
	fa := &fakeAssets{ready: true, supported: true}
	e.app.SetAIAssets(fa)

	var st rpc.AIStatus
	if err := call(c, rpc.MethodAIStatus, struct{}{}, &st); err != nil || st.State != "off" || st.Detector.ID != "builtin" || len(st.Channels) != 0 {
		t.Fatalf("off: %+v %v", st, err)
	}
	items := []rpc.AISettingsSetParams{{DeviceID: d.ID, Channel: 1, Enabled: true}, {DeviceID: d.ID, Channel: 2, Enabled: true}}
	f.chans = []ai.ChannelState{{DeviceID: d.ID, Channel: 1, Running: true, FPS: 4.8, DetectMs: 21}}
	if err := call(c, rpc.MethodAISettingsSetMany, rpc.AISettingsSetManyParams{Items: items}, &st); err != nil {
		t.Fatal(err)
	}
	if st.State != "running" || len(st.Channels) != 2 || !st.Channels[0].Running || st.Channels[0].FPS != 4.8 || st.Channels[1].Running || st.RecommendedMax != 4 || f.changed != 1 {
		t.Fatalf("running: %+v", st)
	}
	// One bad item: nothing is written.
	bad := append(items, rpc.AISettingsSetParams{DeviceID: d.ID, Channel: 99})
	wantCode(t, call(c, rpc.MethodAISettingsSetMany, rpc.AISettingsSetManyParams{Items: bad}, nil), rpc.CodeNotFound)
	wantCode(t, call(c, rpc.MethodAISettingsSetMany, rpc.AISettingsSetManyParams{}, nil), rpc.CodeInvalid)

	// AI files can only go once every channel is off.
	wantCode(t, call(c, rpc.MethodAIFilesRemove, struct{}{}, nil), rpc.CodeInvalid)
	off := []rpc.AISettingsSetParams{{DeviceID: d.ID, Channel: 1}, {DeviceID: d.ID, Channel: 2}}
	if err := call(c, rpc.MethodAISettingsSetMany, rpc.AISettingsSetManyParams{Items: off}, &st); err != nil || st.State != "off" {
		t.Fatalf("off again: %+v %v", st, err)
	}
	if err := call(c, rpc.MethodAIFilesRemove, struct{}{}, &st); err != nil || fa.removed != 1 {
		t.Fatalf("remove files: %v %d", err, fa.removed)
	}

	// events.list filters by source.
	ctx := context.Background()
	now := time.Now()
	_, _ = e.store.PutEvent(ctx, model.Event{DeviceID: d.ID, Channel: 1, Kind: model.EventOther, Raw: "no-helmet", Start: now, Source: model.SourceAI})
	_, _ = e.store.PutEvent(ctx, model.Event{DeviceID: d.ID, Channel: 1, Kind: model.EventMotion, Start: now})
	var list rpc.EventsListResult
	if err := call(c, rpc.MethodEventsList, rpc.EventsListParams{Source: "ai", From: now.Add(-time.Hour), To: now.Add(time.Hour)}, &list); err != nil || len(list.Events) != 1 || list.Events[0].Raw != "no-helmet" {
		t.Fatalf("ai events: %+v %v", list, err)
	}
	if err := call(c, rpc.MethodEventsList, rpc.EventsListParams{Source: "device", From: now.Add(-time.Hour), To: now.Add(time.Hour)}, &list); err != nil || len(list.Events) != 1 || list.Events[0].Kind != model.EventMotion {
		t.Fatalf("device events: %+v %v", list, err)
	}
	wantCode(t, call(c, rpc.MethodEventsList, rpc.EventsListParams{Source: "cloud", From: now.Add(-time.Hour), To: now}, nil), rpc.CodeInvalid)
}

func TestAIDetectors(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	f := &fakeAI{status: ai.Status{Running: true, Provider: "coreml"}}
	e.app.SetAI(f)
	var checks []string
	reg := &registry.Registry{Dir: filepath.Join(t.TempDir(), "ai"), Store: e.store, Check: func(_ context.Context, flag, _ string) (registry.CheckResult, error) {
		checks = append(checks, flag)
		return registry.CheckResult{OK: true, Ms: 30}, nil
	}}
	e.app.SetAIRegistry(reg)

	src := t.TempDir()
	m := map[string]any{"schema": 1, "id": "helmet", "name": "Helmet detector", "version": "1.0.0", "license": "AGPL-3.0", "file": "model.onnx", "format": "yolov8",
		"input": map[string]any{"width": 640, "height": 640}, "labels": []string{"person", "helmet", "no-helmet"}, "classes": map[string]string{"person": "person", "no-helmet": "no-helmet"}}
	b, _ := json.Marshal(m)
	_ = os.WriteFile(filepath.Join(src, "vnvr-model.json"), b, 0o600)
	_ = os.WriteFile(filepath.Join(src, "model.onnx"), []byte("onnx"), 0o600)

	var det rpc.AIDetector
	if err := call(c, rpc.MethodAIDetectorsAddPack, rpc.AIAddPackParams{Path: src}, &det); err != nil || det.ID != "helmet" {
		t.Fatalf("add pack: %+v %v", det, err)
	}
	err := call(c, rpc.MethodAIDetectorsAddHTTP, rpc.AIAddHTTPParams{Name: "Cloud", URL: "http://8.8.8.8/v1/vision/detection"}, nil)
	wantCode(t, err, rpc.CodeInvalid)
	if re, ok := err.(*rpc.Error); !ok || !strings.Contains(re.Message, "local network") {
		t.Fatalf("public plugin: %v", err)
	}
	if err := call(c, rpc.MethodAIDetectorsAddHTTP, rpc.AIAddHTTPParams{Name: "GPU box", URL: "http://192.168.1.50:32168/v1/vision/detection"}, &det); err != nil || det.ID != "gpu-box" {
		t.Fatalf("add http: %+v %v", det, err)
	}
	var list rpc.AIDetectorsListResult
	if err := call(c, rpc.MethodAIDetectorsList, struct{}{}, &list); err != nil || list.Active != "builtin" || len(list.Detectors) != 3 {
		t.Fatalf("list: %+v %v", list, err)
	}
	// Selecting the plugin restarts the sidecar and needs no ONNX files.
	_ = call(c, rpc.MethodAISettingsSet, rpc.AISettingsSetParams{DeviceID: d.ID, Channel: 1, Enabled: true}, nil)
	var st rpc.AIStatus
	if err := call(c, rpc.MethodAIDetectorsSelect, rpc.AIDetectorID{ID: "gpu-box"}, &st); err != nil || st.Detector.ID != "gpu-box" || st.Provider != "http" || f.restarts != 1 {
		t.Fatalf("select: %+v %v (restarts %d)", st, err, f.restarts)
	}
	wantCode(t, call(c, rpc.MethodAIDetectorsRemove, rpc.AIDetectorID{ID: "gpu-box"}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodAIDetectorsRemove, rpc.AIDetectorID{ID: "builtin"}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodAIDetectorsSelect, rpc.AIDetectorID{ID: "nope"}, nil), rpc.CodeNotFound)
	var tr rpc.AITestResult
	if err := call(c, rpc.MethodAIDetectorsTest, rpc.AIDetectorID{ID: "helmet"}, &tr); err != nil || !tr.OK {
		t.Fatalf("test: %+v %v", tr, err)
	}
	if err := call(c, rpc.MethodAIDetectorsRemove, rpc.AIDetectorID{ID: "helmet"}, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Join(checks, ",") != "-check-pack,-check-http,-check-pack" {
		t.Fatalf("checks: %v", checks)
	}
	// Every change is in the audit log.
	ents, _, _ := e.audit.List(context.Background(), audit.Query{From: time.Now().Add(-time.Hour), To: time.Now().Add(time.Hour), Limit: 100})
	var kinds []string
	for _, x := range ents {
		if strings.HasPrefix(x.Kind, "ai.") {
			kinds = append(kinds, x.Kind)
		}
	}
	if len(kinds) != 4 {
		t.Fatalf("audit: %v", kinds)
	}
}
