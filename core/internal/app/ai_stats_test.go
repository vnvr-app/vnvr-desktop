package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/audit"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/stats"
	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// Objects from the sidecar are counted and ai.stats adds them up.
func TestAIStats(t *testing.T) {
	e := newEnv(t, func(d *app.Deps) {
		d.Drivers = fakes.NewRegistry(&fakes.Driver{VendorName: model.VendorDahua, Username: "admin", Password: password})
	})
	c := e.connect()
	wantCode(t, call(c, rpc.MethodAIStats, rpc.AIStatsParams{}, nil), rpc.CodeUnsupported)
	e.app.SetStats(&stats.Store{DB: e.store.DB(), ThumbDir: t.TempDir()})

	var dev rpc.DeviceResult
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.108", Vendor: model.VendorDahua, Username: "admin", Password: password}, &dev); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 20, 9, 30, 0, 0, time.UTC)
	for _, dir := range []string{proto.DirIn, proto.DirIn, proto.DirOut} {
		e.app.RecordObject(dev.Device.ID, 1, proto.Message{Type: proto.TypeObject, Kind: "vehicle", Class: "motorcycle",
			Start: at, End: at.Add(3 * time.Second), Dir: dir, Crossings: []proto.Crossing{{Line: "l1", Dir: dir, At: at.Add(time.Second)}}})
	}
	e.app.RecordObject(dev.Device.ID, 1, proto.Message{Type: proto.TypeObject, Kind: "person", Class: "person", Start: at, End: at, Dir: proto.DirPass})

	q := rpc.AIStatsParams{Channels: []rpc.AISearchChannel{{DeviceID: dev.Device.ID, Channel: 1}}, From: at.Add(-time.Hour), To: at.Add(time.Hour), Bucket: "day", UTCOffsetMin: 420}
	var res stats.Result
	if err := call(c, rpc.MethodAIStats, q, &res); err != nil {
		t.Fatal(err)
	}
	if res.Totals["motorbike"] != (stats.Counts{In: 2, Out: 1}) || res.Totals["person"].Pass != 1 || len(res.Series) != 2 {
		t.Fatalf("%+v", res)
	}
	wantCode(t, call(c, rpc.MethodAIStats, rpc.AIStatsParams{Channels: []rpc.AISearchChannel{{DeviceID: "nope", Channel: 1}}, From: q.From, To: q.To}, nil), rpc.CodeNotFound)
	wantCode(t, call(c, rpc.MethodAIStats, rpc.AIStatsParams{Channels: q.Channels, From: q.To, To: q.From}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodAIStats, rpc.AIStatsParams{Channels: q.Channels, From: q.From, To: q.To, Bucket: "week"}, nil), rpc.CodeInvalid)

	// ai.objects.list: the red motorbikes, with their thumbs, audited as a
	// search.
	e.app.RecordObject(dev.Device.ID, 1, proto.Message{Type: proto.TypeObject, Kind: "vehicle", Class: "car", Start: at, End: at,
		Dir: proto.DirPass, Color: "red", Confidence: "high", JPEG: []byte{0xFF, 0xD8, 0xFF}})
	var page stats.ObjectPage
	lq := rpc.AIObjectsListParams{Channels: q.Channels, From: q.From, To: q.To, Colors: []string{"red"}}
	if err := call(c, rpc.MethodAIObjectsList, lq, &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Objects) != 1 || page.Objects[0].Class != "car" || len(page.Objects[0].Thumb) != 3 {
		t.Fatalf("objects %+v", page)
	}
	wantCode(t, call(c, rpc.MethodAIObjectsList, rpc.AIObjectsListParams{Channels: q.Channels, From: q.From, To: q.To, Colors: []string{"silver"}}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodAIObjectsList, rpc.AIObjectsListParams{Channels: []rpc.AISearchChannel{{DeviceID: "nope", Channel: 1}}, From: q.From, To: q.To}, nil), rpc.CodeNotFound)
	ents, _, _ := e.audit.List(context.Background(), audit.Query{From: time.Now().Add(-time.Hour), To: time.Now().Add(time.Hour), Kinds: []string{audit.KindAISearch}, Limit: 100})
	if len(ents) == 0 || fmt.Sprint(ents[0].Detail["results"]) != "1" || fmt.Sprint(ents[0].Detail["colors"]) != "[red]" {
		t.Fatalf("audit %+v", ents)
	}
}
