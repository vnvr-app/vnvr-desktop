package app_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/gate"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/plate"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/stats"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/violations"
	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/xlsx"
)

// A plate the sidecar read is stored with its object and found again by a
// fuzzy search that explains the difference.
func TestAIPlatesSearch(t *testing.T) {
	e := newEnv(t, func(d *app.Deps) {
		d.Drivers = fakes.NewRegistry(&fakes.Driver{VendorName: model.VendorDahua, Username: "admin", Password: password})
	})
	c := e.connect()
	wantCode(t, call(c, rpc.MethodAIPlatesSearch, rpc.AIPlatesSearchParams{}, nil), rpc.CodeUnsupported)
	e.app.SetStats(&stats.Store{DB: e.store.DB()})
	e.app.SetPlates(&plate.Store{DB: e.store.DB(), Dir: t.TempDir()})

	var dev rpc.DeviceResult
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.108", Vendor: model.VendorDahua, Username: "admin", Password: password}, &dev); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-time.Hour)
	e.app.RecordObject(dev.Device.ID, 1, proto.Message{Type: proto.TypeObject, Kind: "vehicle", Class: "motorcycle",
		Start: at, End: at.Add(3 * time.Second), Dir: proto.DirPass,
		Plate: "51F12341", PlateConfidence: "high", PlateScore: 0.93, PlateLooks: 5})
	e.app.RecordObject(dev.Device.ID, 1, proto.Message{Type: proto.TypeObject, Kind: "vehicle", Class: "car",
		Start: at, End: at.Add(2 * time.Second), Dir: proto.DirPass, PlateConfidence: "unreadable", PlateLooks: 4})

	chans := []rpc.AISearchChannel{{DeviceID: dev.Device.ID, Channel: 1}}
	q := rpc.AIPlatesSearchParams{Channels: chans, From: at.Add(-time.Hour), To: at.Add(time.Hour),
		Plate: rpc.AIPlateQuery{Text: "51F-123.47", Mode: "fuzzy"}}
	var res struct {
		Results []struct {
			Plate, Display, Confidence string
			Match                      plate.Match
		}
		Cameras []struct{ Vehicles, Read int }
	}
	if err := call(c, rpc.MethodAIPlatesSearch, q, &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Results) != 1 || res.Results[0].Display != "51F1-2341" || res.Results[0].Match.Distance != 0.3 ||
		len(res.Results[0].Match.Edits) != 1 || res.Results[0].Match.Edits[0].Kind != "confusable" {
		t.Fatalf("%+v", res)
	}
	if len(res.Cameras) != 1 || res.Cameras[0].Vehicles != 2 || res.Cameras[0].Read != 1 {
		t.Fatalf("cameras %+v", res.Cameras)
	}
	var recent rpc.AIPlatesRecentResult
	if err := call(c, rpc.MethodAIPlatesRecent, rpc.AIPlatesRecentParams{}, &recent); err != nil || len(recent.Plates) != 2 || recent.Plates[1].Plate != "51F12341" {
		t.Fatalf("recent: %v %+v", err, recent)
	}
	if err := call(c, rpc.MethodAIPlatesRecent, rpc.AIPlatesRecentParams{ReadOnly: true, Limit: 1}, &recent); err != nil || len(recent.Plates) != 1 || recent.Plates[0].Plate == "" {
		t.Fatalf("recent, read only: %v %+v", err, recent)
	}
	var log plate.LogPage
	if err := call(c, rpc.MethodAIPlatesLog, rpc.AIPlatesLogParams{}, &log); err != nil || log.Total != 2 || log.Counts.Total != 2 || log.Counts.Read != 1 || log.Counts.Unread != 1 {
		t.Fatalf("log: %v %+v", err, log)
	}
	if err := call(c, rpc.MethodAIPlatesLog, rpc.AIPlatesLogParams{Text: "1234", DeviceID: dev.Device.ID, Channel: 1, Class: "motorcycle", Status: "read"}, &log); err != nil || log.Total != 1 || len(log.Plates) != 1 || log.Counts.Total != 2 {
		t.Fatalf("log, filtered: %v %+v", err, log)
	}
	wantCode(t, call(c, rpc.MethodAIPlatesLog, rpc.AIPlatesLogParams{FromTime: "25:00"}, nil), rpc.CodeInvalid)
	q.Plate.Mode = "exact"
	if err := call(c, rpc.MethodAIPlatesSearch, q, &res); err != nil || len(res.Results) != 0 {
		t.Fatalf("exact: %v %+v", err, res.Results)
	}
	wantCode(t, call(c, rpc.MethodAIPlatesSearch, rpc.AIPlatesSearchParams{Channels: []rpc.AISearchChannel{{DeviceID: "nope", Channel: 1}}, From: q.From, To: q.To, Plate: q.Plate}, nil), rpc.CodeNotFound)
	wantCode(t, call(c, rpc.MethodAIPlatesSearch, rpc.AIPlatesSearchParams{Channels: chans, From: q.From, To: q.To, Plate: rpc.AIPlateQuery{Text: "5", Mode: "fuzzy"}}, nil), rpc.CodeInvalid)
}

// Plate classes: Vietnam's preset by default in Vietnamese, none in other
// languages; a custom list is validated, kept, and names search hits.
func TestAIPlateClasses(t *testing.T) {
	e := newEnv(t, func(d *app.Deps) {
		d.Drivers = fakes.NewRegistry(&fakes.Driver{VendorName: model.VendorDahua, Username: "admin", Password: password})
	})
	c := e.connect()
	e.app.SetStats(&stats.Store{DB: e.store.DB()})
	e.app.SetPlates(&plate.Store{DB: e.store.DB()})
	var got rpc.AIPlateClassesResult
	if err := call(c, rpc.MethodAIPlateClassesGet, struct{}{}, &got); err != nil || got.Scheme != plate.SchemeOff || len(got.Presets) == 0 || len(got.Colors) != 6 {
		t.Fatalf("default: %v %+v", err, got)
	}
	if err := call(c, rpc.MethodSettingsSet, rpc.SettingsSetParams{Key: "ui.language", Value: "vi"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := call(c, rpc.MethodAIPlateClassesGet, struct{}{}, &got); err != nil || got.Scheme != plate.SchemeVN || len(got.Effective) != 4 {
		t.Fatalf("vi: %v %+v", err, got)
	}
	// Only through the RPC that validates it.
	wantCode(t, call(c, rpc.MethodSettingsSet, rpc.SettingsSetParams{Key: "ai.plateClasses", Value: `{"scheme":"custom"}`}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodAIPlateClassesSet, plate.Classes{Scheme: plate.SchemeCustom, Classes: []plate.Class{{ID: "x", Name: "X", Colors: []string{"pink"}}}}, nil), rpc.CodeInvalid)
	custom := plate.Classes{Scheme: plate.SchemeCustom, Classes: []plate.Class{{ID: "taxi", Name: "Taxi", Colors: []string{"yellow"}}}}
	if err := call(c, rpc.MethodAIPlateClassesSet, custom, &got); err != nil || got.Scheme != plate.SchemeCustom || len(got.Effective) != 1 {
		t.Fatalf("set: %v %+v", err, got)
	}

	var dev rpc.DeviceResult
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.108", Vendor: model.VendorDahua, Username: "admin", Password: password}, &dev); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-time.Hour)
	for _, p := range []struct{ text, colour string }{{"51F12341", "yellow"}, {"51F99999", "white"}} {
		e.app.RecordObject(dev.Device.ID, 1, proto.Message{Type: proto.TypeObject, Kind: "vehicle", Class: "car",
			Start: at, End: at.Add(2 * time.Second), Dir: proto.DirPass, Plate: p.text, PlateConfidence: "high", PlateColor: p.colour})
	}
	var res struct {
		Results []struct{ Plate, Color, ClassID, ClassName string }
	}
	q := rpc.AIPlatesSearchParams{Channels: []rpc.AISearchChannel{{DeviceID: dev.Device.ID, Channel: 1}}, From: at.Add(-time.Hour), To: at.Add(time.Hour),
		Plate: rpc.AIPlateQuery{Mode: "all"}, Classes: []string{"taxi"}}
	if err := call(c, rpc.MethodAIPlatesSearch, q, &res); err != nil || len(res.Results) != 1 || res.Results[0].Plate != "51F12341" || res.Results[0].ClassName != "Taxi" || res.Results[0].Color != "yellow" {
		t.Fatalf("taxi: %v %+v", err, res)
	}
}

// An entry camera and an exit camera of one gate: the exit closes the
// entry's visit; a vehicle not on the list raises a violation; the log
// exports to CSV; pausing AI shows on ai.status.
func TestAIGateLog(t *testing.T) {
	e := newEnv(t, func(d *app.Deps) {
		d.Drivers = fakes.NewRegistry(&fakes.Driver{VendorName: model.VendorDahua, Username: "admin", Password: password})
	})
	c := e.connect()
	wantCode(t, call(c, rpc.MethodAIGatesList, rpc.AIGatesListParams{}, nil), rpc.CodeUnsupported)
	e.app.SetStats(&stats.Store{DB: e.store.DB()})
	e.app.SetPlates(&plate.Store{DB: e.store.DB()})
	e.app.SetViolations(&violations.Store{DB: e.store.DB()})
	e.app.SetGates(&gate.Store{DB: e.store.DB()})
	var dev rpc.DeviceResult
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.108", Vendor: model.VendorDahua, Username: "admin", Password: password}, &dev); err != nil {
		t.Fatal(err)
	}
	id := dev.Device.ID
	g := gate.Gate{ID: "yard", Name: "Bãi xe", Kind: gate.KindDepot, Enabled: true, AlertUnknown: true,
		Lanes: []gate.Lane{{DeviceID: id, Channel: 1, Role: gate.RoleIn}, {DeviceID: id, Channel: 2, Role: gate.RoleOut}}}
	var info rpc.AIGateInfo
	if err := call(c, rpc.MethodAIGatesSet, rpc.AIGatesSetParams{Gate: g}, &info); err != nil || len(info.Problems) != 2 || info.Problems[0].Code != "ai_off" {
		t.Fatalf("set: %v %+v", err, info)
	}
	if err := call(c, rpc.MethodAIGatesSet, rpc.AIGatesSetParams{Gate: g, TurnOnPlates: true}, &info); err != nil || len(info.Problems) != 0 {
		t.Fatalf("turn on plates: %v %+v", err, info)
	}
	bad := g
	bad.Lanes = []gate.Lane{{DeviceID: "nope", Channel: 1, Role: gate.RoleIn}}
	wantCode(t, call(c, rpc.MethodAIGatesSet, rpc.AIGatesSetParams{Gate: bad}, nil), rpc.CodeNotFound)
	if err := call(c, rpc.MethodAIVehiclesSet, rpc.AIVehiclesSetParams{Vehicles: []gate.Vehicle{{Plate: "51F12345", Name: "Xe 05"}}}, nil); err != nil {
		t.Fatal(err)
	}

	at := time.Now().UTC().Add(-2 * time.Hour)
	seen := func(ch int, text string, when time.Time) {
		e.app.RecordObject(id, ch, proto.Message{Type: proto.TypeObject, Kind: "vehicle", Class: "car", Start: when, End: when.Add(2 * time.Second),
			Dir: proto.DirPass, Plate: text, PlateConfidence: "high", PlateScore: 0.9, PlateLooks: 4})
	}
	seen(1, "51F12345", at)
	seen(1, "30A99999", at.Add(time.Minute))
	seen(2, "51F72345", at.Add(time.Hour)) // 1 read as 7 on the exit camera

	var list rpc.AIGatesListResult
	if err := call(c, rpc.MethodAIGatesList, rpc.AIGatesListParams{UTCOffsetMin: 420}, &list); err != nil || len(list.Gates) != 1 {
		t.Fatalf("list: %v %+v", err, list)
	}
	if st := list.Gates[0].Status; st.Inside != 1 || st.UnknownInside != 1 {
		t.Fatalf("status %+v", st)
	}
	q := gate.Query{GateID: "yard", From: at.Add(-time.Hour), To: time.Now().Add(time.Minute)}
	var visits struct{ Visits []gate.Visit }
	if err := call(c, rpc.MethodAIVisitsList, rpc.AIVisitsListParams{Query: q}, &visits); err != nil || len(visits.Visits) != 2 {
		t.Fatalf("visits: %v %+v", err, visits)
	}
	var linked gate.Visit
	for _, v := range visits.Visits {
		if v.Plate == "51F12345" {
			linked = v
		}
	}
	if linked.State != gate.StateOut || linked.VehicleName != "Xe 05" || linked.InChannel != 1 || linked.OutChannel != 2 || linked.Match != 0.3 {
		t.Fatalf("linked %+v", linked)
	}
	var vl struct {
		Violations []struct{ RuleType, RuleName string }
	}
	if err := call(c, rpc.MethodAIViolationsList, map[string]any{"from": at.Add(-time.Hour), "to": time.Now().Add(time.Minute)}, &vl); err != nil ||
		len(vl.Violations) != 1 || vl.Violations[0].RuleType != app.RuleUnknownVehicle || vl.Violations[0].RuleName != "Bãi xe" {
		t.Fatalf("unknown vehicle alert: %v %+v", err, vl)
	}
	var csvRes rpc.AIVisitsExportResult
	if err := call(c, rpc.MethodAIVisitsExport, rpc.AIVisitsExportParams{Query: q, UTCOffsetMin: 420}, &csvRes); err != nil || csvRes.Rows != 2 ||
		!strings.HasPrefix(csvRes.CSV, "\ufeffid,plate,vehicle") || !strings.Contains(csvRes.CSV, "51F-123.45,Xe 05") {
		t.Fatalf("export: %v %+v", err, csvRes)
	}
	var xl rpc.AIVisitsExportResult
	if err := call(c, rpc.MethodAIVisitsExport, rpc.AIVisitsExportParams{Query: q, Format: rpc.FormatXLSX,
		Words: map[string]string{"car": "Ô tô", "out": "Đã ra"}}, &xl); err != nil || xl.Rows != 2 || !strings.HasSuffix(xl.Filename, ".xlsx") {
		t.Fatalf("xlsx export: %v %+v", err, xl.Filename)
	}
	raw, _ := base64.StdEncoding.DecodeString(xl.XLSX)
	cells, err := xlsx.Read(raw)
	if err != nil || len(cells) != 3 || cells[0][1] != "plate" {
		t.Fatalf("xlsx read: %v %q", err, cells)
	}
	if got := strings.Join(cells[1], "|") + strings.Join(cells[2], "|"); !strings.Contains(got, "Ô tô") || !strings.Contains(got, "51F-123.45") {
		t.Fatalf("xlsx words: %q", cells)
	}
	// Closing the stranger by hand.
	var inside struct{ Visits []gate.Visit }
	if err := call(c, rpc.MethodAIVisitsList, rpc.AIVisitsListParams{Query: gate.Query{GateID: "yard", Inside: true}}, &inside); err != nil || len(inside.Visits) != 1 {
		t.Fatal(err, inside)
	}
	var closed gate.Visit
	if err := call(c, rpc.MethodAIVisitsUpdate, rpc.AIVisitsUpdateParams{ID: inside.Visits[0].ID, Close: true, Note: "ra cổng sau"}, &closed); err != nil || closed.State != gate.StateClosed {
		t.Fatalf("close: %v %+v", err, closed)
	}
	wantCode(t, call(c, rpc.MethodAIVisitsUpdate, rpc.AIVisitsUpdateParams{ID: closed.ID, Close: true, Plate: "1"}, nil), rpc.CodeInvalid)

	// Pause: kept in the settings, only through ai.pause.
	wantCode(t, call(c, rpc.MethodSettingsSet, rpc.SettingsSetParams{Key: "ai.paused", Value: "1"}, nil), rpc.CodeInvalid)
	var st rpc.AIStatus
	if err := call(c, rpc.MethodAIPause, rpc.AIPauseParams{Paused: true}, &st); err != nil || !st.Paused || len(st.Features) != 6 {
		t.Fatalf("pause: %v %+v", err, st)
	}
	feat := map[string]rpc.AIFeature{}
	for _, f := range st.Features {
		feat[f.ID] = f
	}
	if feat["plates"].Cameras != 2 || feat["gates"].Cameras != 1 || feat["detect"].Cameras != 2 {
		t.Fatalf("features %+v", st.Features)
	}
	var resumed rpc.AIStatus
	if err := call(c, rpc.MethodAIPause, rpc.AIPauseParams{Paused: false}, &resumed); err != nil || resumed.Paused {
		t.Fatalf("resume: %v %+v", err, resumed)
	}
}

// A gate's webhook gets each entry and exit, signed; the secret never comes
// back to the UI; the test button posts with the stored secret.
func TestAIGateWebhook(t *testing.T) {
	type hit struct {
		event, sig string
		body       map[string]any
		raw        []byte
	}
	hits := make(chan hit, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		hits <- hit{r.Header.Get("X-VNVR-Event"), r.Header.Get("X-VNVR-Signature"), m, b}
	}))
	defer srv.Close()
	e := newEnv(t, func(d *app.Deps) {
		d.Drivers = fakes.NewRegistry(&fakes.Driver{VendorName: model.VendorDahua, Username: "admin", Password: password})
	})
	c := e.connect()
	e.app.SetStats(&stats.Store{DB: e.store.DB()})
	e.app.SetPlates(&plate.Store{DB: e.store.DB()})
	e.app.SetGates(&gate.Store{DB: e.store.DB()})
	var dev rpc.DeviceResult
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.108", Vendor: model.VendorDahua, Username: "admin", Password: password}, &dev); err != nil {
		t.Fatal(err)
	}
	id := dev.Device.ID
	const secret = "0123456789abcdef0123"
	g := gate.Gate{ID: "hook", Name: "Bãi gửi", Kind: gate.KindParking, Capacity: 10, Enabled: true,
		Lanes:   []gate.Lane{{DeviceID: id, Channel: 1, Role: gate.RoleIn}, {DeviceID: id, Channel: 2, Role: gate.RoleOut}},
		Webhook: &gate.Webhook{Enabled: true, URL: srv.URL + "/vnvr", Secret: secret}}
	var info rpc.AIGateInfo
	if err := call(c, rpc.MethodAIGatesSet, rpc.AIGatesSetParams{Gate: g, TurnOnPlates: true}, &info); err != nil {
		t.Fatal(err)
	}
	if info.Webhook == nil || info.Webhook.Secret != "" || !info.Webhook.HasSecret {
		t.Fatalf("secret returned: %+v", info.Webhook)
	}
	// Saving again without a secret keeps it.
	g.Webhook.Secret = ""
	g.Name = "Bãi gửi xe"
	if err := call(c, rpc.MethodAIGatesSet, rpc.AIGatesSetParams{Gate: g}, &info); err != nil || !info.Webhook.HasSecret {
		t.Fatalf("keep secret: %v %+v", err, info.Webhook)
	}
	wantCode(t, call(c, rpc.MethodAIGatesSet, rpc.AIGatesSetParams{Gate: gate.Gate{ID: "bad", Name: "x", Kind: gate.KindParking, Enabled: true,
		Lanes: []gate.Lane{{DeviceID: id, Channel: 3, Role: gate.RoleBoth}}, Webhook: &gate.Webhook{Enabled: true, URL: "file:///etc/passwd"}}}, nil), rpc.CodeInvalid)

	wait := func() hit {
		t.Helper()
		select {
		case h := <-hits:
			if h.sig != gate.Sign(secret, h.raw) {
				t.Fatalf("signature %q", h.sig)
			}
			return h
		case <-time.After(5 * time.Second):
			t.Fatal("no webhook")
		}
		return hit{}
	}
	var test gate.Result
	if err := call(c, rpc.MethodAIGatesWebhookTest, rpc.AIGatesWebhookTestParams{GateID: "hook", Webhook: gate.Webhook{URL: srv.URL + "/vnvr"}}, &test); err != nil || test.Error != "" || test.Code != 200 {
		t.Fatalf("test: %v %+v", err, test)
	}
	if h := wait(); h.event != "test" || h.body["gate"].(map[string]any)["name"] != "Bãi gửi xe" {
		t.Fatalf("test hit %+v", h)
	}

	at := time.Now().UTC().Add(-time.Hour)
	seen := func(ch int, text string, when time.Time) {
		e.app.RecordObject(id, ch, proto.Message{Type: proto.TypeObject, Kind: "vehicle", Class: "car", Start: when, End: when.Add(2 * time.Second),
			Dir: proto.DirPass, Plate: text, PlateConfidence: "high", PlateScore: 0.9, PlateLooks: 4})
	}
	seen(1, "51F12345", at)
	h := wait()
	v := h.body["visit"].(map[string]any)
	if h.event != "in" || v["display"] != "51F-123.45" || v["state"] != "inside" || h.body["status"].(map[string]any)["free"] != 9.0 {
		t.Fatalf("in %+v", h.body)
	}
	seen(2, "51F12345", at.Add(30*time.Minute))
	h = wait()
	v = h.body["visit"].(map[string]any)
	if h.event != "out" || v["minutes"] != 30.0 || v["state"] != "out" {
		t.Fatalf("out %+v", h.body)
	}
	for start := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		var list rpc.AIGatesListResult
		if err := call(c, rpc.MethodAIGatesList, rpc.AIGatesListParams{}, &list); err != nil {
			t.Fatal(err)
		}
		gi := list.Gates[0]
		if gi.Webhook == nil || gi.Webhook.Secret != "" || !gi.Webhook.HasSecret {
			t.Fatalf("list %+v", gi.Webhook)
		}
		if gi.WebhookStatus != nil && gi.WebhookStatus.Sent >= 2 && gi.WebhookStatus.LastOK {
			break
		}
		if time.Since(start) > 3*time.Second {
			t.Fatalf("status %+v", gi.WebhookStatus)
		}
	}
}

func TestAIVehiclesFiles(t *testing.T) {
	e := newEnv(t, func(*app.Deps) {})
	c := e.connect()
	e.app.SetGates(&gate.Store{DB: e.store.DB()})
	if err := call(c, rpc.MethodAIVehiclesSet, rpc.AIVehiclesSetParams{Vehicles: []gate.Vehicle{{Plate: "51F12345", Name: "=Xe 05", Group: "Tải"}}}, nil); err != nil {
		t.Fatal(err)
	}
	// The list as a workbook, with headers in the user's language; it reads back.
	var ex rpc.AIVisitsExportResult
	if err := call(c, rpc.MethodAIVehiclesExport, rpc.AIVehiclesExportParams{Format: rpc.FormatXLSX, Labels: []string{"Biển số", "Tên xe", "Nhóm", "Ghi chú"}}, &ex); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(ex.Filename, ".xlsx") || ex.Rows != 1 || ex.XLSX == "" {
		t.Fatalf("export: %+v", ex.Filename)
	}
	var parsed rpc.AIVehiclesParseResult
	if err := call(c, rpc.MethodAIVehiclesParse, rpc.AIVehiclesParseParams{Name: ex.Filename, Data: ex.XLSX}, &parsed); err != nil {
		t.Fatal(err)
	}
	if !parsed.Header || len(parsed.Rows) != 1 || parsed.Rows[0].Plate != "51F12345" || parsed.Rows[0].Name != "=Xe 05" || parsed.Rows[0].Group != "Tải" {
		t.Fatalf("parse back: %+v", parsed)
	}
	// The template has two example rows.
	if err := call(c, rpc.MethodAIVehiclesExport, rpc.AIVehiclesExportParams{Format: rpc.FormatXLSX, Template: true}, &ex); err != nil || ex.Rows != 2 {
		t.Fatalf("template: %v %d", err, ex.Rows)
	}
	// A Vietnamese Excel CSV: ";" separated, BOM, its own column order, a bad row, a duplicate.
	csvText := "\ufeffGhi chú;Biển kiểm soát;Tên\nca sáng;51C-678.90;Xe 07\n;không có;Xe 08\n;51c67890;Xe 07 mới\n"
	if err := call(c, rpc.MethodAIVehiclesParse, rpc.AIVehiclesParseParams{Name: "xe.csv", Data: base64.StdEncoding.EncodeToString([]byte(csvText))}, &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Rows) != 1 || parsed.Rows[0].Plate != "51C67890" || parsed.Rows[0].Name != "Xe 07 mới" || parsed.Rows[0].Line != 4 || len(parsed.Bad) != 1 || parsed.Bad[0] != 3 {
		t.Fatalf("csv: %+v", parsed)
	}
	// No header: columns in the default order.
	parsed = rpc.AIVehiclesParseResult{}
	if err := call(c, rpc.MethodAIVehiclesParse, rpc.AIVehiclesParseParams{Name: "xe.txt", Data: base64.StdEncoding.EncodeToString([]byte("30A-999.99\tXe 09\tKhách\n"))}, &parsed); err != nil || parsed.Header || len(parsed.Rows) != 1 || parsed.Rows[0].Group != "Khách" {
		t.Fatalf("tsv: %v %+v", err, parsed)
	}
	wantCode(t, call(c, rpc.MethodAIVehiclesParse, rpc.AIVehiclesParseParams{Name: "old.xls", Data: base64.StdEncoding.EncodeToString([]byte("x"))}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodAIVehiclesParse, rpc.AIVehiclesParseParams{Name: "bad.xlsx", Data: base64.StdEncoding.EncodeToString([]byte("not a zip"))}, nil), rpc.CodeInvalid)
	// A workbook saves as a file.
	var saved rpc.ImageSaveResult
	if err := call(c, rpc.MethodAILabSave, rpc.AILabSaveParams{Name: ex.Filename, Data: ex.XLSX, Folder: "gates"}, &saved); err != nil || filepath.Base(filepath.Dir(saved.Path)) != "Vehicle log" {
		t.Fatalf("save: %v %s", err, saved.Path)
	}
	wantCode(t, call(c, rpc.MethodAILabSave, rpc.AILabSaveParams{Name: "x.xlsx", Data: ex.XLSX, Folder: "../etc"}, nil), rpc.CodeInvalid)
}
