package app_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/audit"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func waitBulk(t *testing.T, c *rpc.Client) app.BulkJob {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case n := <-c.Notifications:
			if n.Method != app.NotifyInstallerBulk {
				continue
			}
			var j app.BulkJob
			b, _ := json.Marshal(n.Params)
			_ = json.Unmarshal(b, &j)
			if !j.Running {
				return j
			}
		case <-deadline:
			t.Fatal("bulk add did not finish")
		}
	}
}

func TestInstallerBulkAddAndLeave(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	var st app.InstallerStatus
	// Off: bulk add and the shared login are refused.
	err := call(c, app.MethodInstallerCreds, app.InstallerCredsParams{Username: "admin", Password: password}, &st)
	wantCode(t, err, rpc.CodeInvalid)
	if err := call(c, rpc.MethodSettingsSet, rpc.SettingsSetParams{Key: "installer.mode", Value: "1"}, nil); err == nil {
		t.Fatal("settings.set wrote installer.mode")
	}
	if err := call(c, app.MethodInstallerSet, app.InstallerSetParams{Enabled: true, Name: ptrS("Tú Camera")}, &st); err != nil || !st.Enabled || st.Name != "Tú Camera" {
		t.Fatalf("on: %+v %v", st, err)
	}
	if !e.app.InstallerMode() {
		t.Fatal("InstallerMode")
	}
	if err := call(c, app.MethodInstallerCreds, app.InstallerCredsParams{Username: "admin", Password: password}, &st); err != nil || !st.HasSharedPassword || st.SharedUsername != "admin" {
		t.Fatalf("creds: %+v %v", st, err)
	}
	// Hikvision .64, Dahua .108 (auto), an unreachable one and .64 again.
	items := []app.BulkItem{{Host: "192.168.1.64", Vendor: model.VendorHikvision}, {Host: "192.168.1.108"},
		{Host: "10.255.0.1", Vendor: model.VendorDahua}, {Host: "192.168.1.64", Vendor: model.VendorHikvision}}
	var job app.BulkJob
	if err := call(c, app.MethodInstallerBulkAdd, app.BulkAddParams{Devices: items, NamePattern: "Cam {nn}"}, &job); err != nil || job.Total != 4 {
		t.Fatalf("bulk: %+v %v", job, err)
	}
	job = waitBulk(t, c)
	states := map[string]int{}
	names := map[string]bool{}
	for _, r := range job.Results {
		states[r.State]++
		names[r.Name] = true
	}
	if states["added"] != 2 || states["exists"] != 1 || states["failed"] != 1 || job.Done != 4 || job.Added != 3 || job.Failed != 1 {
		t.Fatalf("results %+v", job.Results)
	}
	if !names["Cam 01"] || !names["Cam 02"] || !names["Cam 03"] {
		t.Fatalf("names %v", names)
	}
	var list rpc.DevicesListResult
	_ = call(c, rpc.MethodDevicesList, nil, &list)
	if len(list.Devices) != 2 {
		t.Fatalf("devices %d", len(list.Devices))
	}
	// Each device has its own vault entry with the shared login.
	for _, d := range list.Devices {
		b, err := e.vault.Get("device/" + d.ID)
		if err != nil || !strings.Contains(string(b), password) {
			t.Fatalf("vault for %s: %v", d.ID, err)
		}
	}
	// Leaving the mode forgets the shared login.
	st = app.InstallerStatus{}
	if err := call(c, app.MethodInstallerSet, app.InstallerSetParams{Enabled: false}, &st); err != nil || st.Enabled || st.HasSharedPassword || st.SharedUsername != "" {
		t.Fatalf("off: %+v %v", st, err)
	}
	var ent audit.ListResult
	if err := call(c, audit.MethodList, audit.Query{}, &ent); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, x := range ent.Entries {
		kinds[x.Kind]++
		if x.Actor.Kind != rpc.ActorLocal {
			t.Fatalf("actor %+v", x)
		}
	}
	if kinds["device.add"] != 2 || kinds["installer.mode"] != 2 {
		t.Fatalf("audit kinds %v", kinds)
	}
	assertNoSecret(t, e)
}

// assertNoSecret checks the audit table and an export for the password.
func assertNoSecret(t *testing.T, e *env) {
	t.Helper()
	var n int
	if err := e.store.DB().QueryRow(`SELECT count(*) FROM audit_log WHERE detail LIKE ? OR target LIKE ?`, "%"+password+"%", "%"+password+"%").Scan(&n); err != nil || n != 0 {
		t.Fatalf("password in the audit log: %d %v", n, err)
	}
	c := e.connect()
	var ex audit.ExportResult
	if err := call(c, audit.MethodExport, audit.Query{}, &ex); err != nil || ex.Count == 0 {
		t.Fatalf("export: %+v %v", ex, err)
	}
	b, err := os.ReadFile(ex.Path)
	if err != nil || strings.Contains(string(b), password) || !strings.HasPrefix(string(b), "id,time,kind") {
		t.Fatalf("export file: %v", err)
	}
	var vr audit.Result
	if err := call(c, audit.MethodVerify, nil, &vr); err != nil || !vr.OK {
		t.Fatalf("verify: %+v %v", vr, err)
	}
}

func ptrS(s string) *string { return &s }

func TestDevicesUpdateAndTimeSync(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	var res rpc.DeviceResult
	// A wrong new password is refused and the old one kept.
	err := call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: d.ID, Password: ptrS("wrong")}, &res)
	wantCode(t, err, rpc.CodeDeviceAuth)
	if err := call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: d.ID, Name: ptrS("Gate")}, &res); err != nil || res.Device.Name != "Gate" {
		t.Fatalf("rename: %+v %v", res.Device, err)
	}
	e.hik.SetPassword("New-" + password)
	if err := call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: d.ID, Password: ptrS("New-" + password)}, &res); err != nil {
		t.Fatal(err)
	}
	if b, _ := e.vault.Get("device/" + d.ID); !strings.Contains(string(b), "New-"+password) {
		t.Fatal("vault not updated")
	}

	// The fake recorder is 5 minutes fast.
	e.hik.SetClockOffset(5 * time.Minute)
	var tr app.DeviceTimeResult
	if err := call(c, app.MethodDevicesTimeGet, rpc.DeviceIDParams{DeviceID: d.ID}, &tr); err != nil || !tr.Supported || tr.OK || tr.DriftSeconds < 290 || tr.DriftSeconds > 310 {
		t.Fatalf("time: %+v %v", tr, err)
	}
	if e.hik.ClockSets() != 0 {
		t.Fatal("synced without being asked")
	}
	var cl app.Checklist
	if err := call(c, app.MethodInstallerChecklist, nil, &cl); err != nil || len(cl.Devices) != 1 {
		t.Fatalf("checklist: %+v %v", cl, err)
	}
	cd := cl.Devices[0]
	if !cd.Reachable || cd.ChannelsTotal != 16 || cd.ChannelsOnline != 16 || cd.Time == nil || cd.Time.OK || cl.Security == nil || cl.Security.Method != "security.report" {
		t.Fatalf("checklist device %+v", cd)
	}
	if e.hik.ClockSets() != 0 {
		t.Fatal("the checklist synced the clock")
	}
	if err := call(c, app.MethodDevicesTimeSync, rpc.DeviceIDParams{DeviceID: d.ID}, &tr); err != nil || !tr.OK || e.hik.ClockSets() != 1 {
		t.Fatalf("sync: %+v %v", tr, err)
	}
	var ent audit.ListResult
	_ = call(c, audit.MethodList, audit.Query{Kinds: []string{"device"}}, &ent)
	kinds := map[string]bool{}
	for _, x := range ent.Entries {
		kinds[x.Kind] = true
	}
	if !kinds["device.add"] || !kinds["device.edit"] || !kinds["device.credentials"] || !kinds["device.timeSync"] {
		t.Fatalf("audit %v", kinds)
	}
	assertNoSecret(t, e)
	_ = context.Background
}
