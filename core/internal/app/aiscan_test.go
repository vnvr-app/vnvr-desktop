package app_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/scan"
	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/audit"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rtspscale"
)

var scanBase = time.Now().UTC().Truncate(time.Hour).Add(-3 * time.Hour)

// nvr records channel 1 from scanBase for 15 minutes (motion the last 5).
type nvr struct{ *fakes.Driver }

func (nvr) Recordings(_ context.Context, _ drivers.Target, _ int, from, to time.Time) ([]model.Recording, error) {
	return drivers.MergeRecordings([]model.Recording{
		{Start: scanBase, End: scanBase.Add(10 * time.Minute)},
		{Start: scanBase.Add(10 * time.Minute), End: scanBase.Add(15 * time.Minute), Event: true},
	}, from, to), nil
}

func (nvr) PlaybackSource(_ context.Context, t drivers.Target, ch int, start time.Time, kind model.StreamKind) (string, error) {
	return "rtsp://admin:" + password + "@" + t.Host + ":554/cam/playback?channel=1&kind=" + string(kind), nil
}

// reader reads a little of the video and "finds" one person per chunk.
type reader struct {
	mu    sync.Mutex
	specs []ai.ScanSpec
	bytes int
}

func (r *reader) Analyse(ctx context.Context, spec ai.ScanSpec, feed func(context.Context, io.Writer) error, emit func(proto.Message)) (time.Time, error) {
	fctx, cancel := context.WithCancel(ctx)
	pr, pw := io.Pipe()
	go func() { _ = pw.CloseWithError(feed(fctx, pw)) }()
	buf := make([]byte, 100)
	n, err := io.ReadFull(pr, buf)
	cancel()
	_ = pr.Close()
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return time.Time{}, err
	}
	r.mu.Lock()
	r.specs = append(r.specs, spec)
	r.bytes += n
	r.mu.Unlock()
	s := spec.Start.Add(time.Minute)
	emit(proto.Message{Type: proto.TypeStart, Key: 1, Kind: "person", Class: "person", Start: s, Score: 0.8})
	emit(proto.Message{Type: proto.TypeEnd, Key: 1, Kind: "person", Start: s, End: s.Add(20 * time.Second)})
	return spec.End.Add(-time.Second), nil
}

func TestAISearchRecordings(t *testing.T) {
	proxy := rtspscale.New(nil)
	t.Cleanup(proxy.Close)
	e := newEnv(t, func(d *app.Deps) {
		d.Drivers = fakes.NewRegistry(nvr{&fakes.Driver{VendorName: model.VendorDahua, Username: "admin", Password: password}})
		d.Speed = proxy
	})
	c := e.connect()
	// Not set up: the method says so.
	wantCode(t, call(c, rpc.MethodAISearch, rpc.AISearchParams{}, nil), rpc.CodeUnsupported)

	an := &reader{}
	sc := scan.New(scan.Options{DB: e.store.DB(), Footage: e.app.Footage(), Analyser: an, PictureDir: t.TempDir(), Notify: e.app.NotifyScan})
	if err := sc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sc.Stop)
	e.app.SetScanner(sc)

	var dev rpc.DeviceResult
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.108", Vendor: model.VendorDahua, Username: "admin", Password: password}, &dev); err != nil {
		t.Fatal(err)
	}
	q := rpc.AISearchParams{Channels: []rpc.AISearchChannel{{DeviceID: dev.Device.ID, Channel: 1}}, From: scanBase.Add(-time.Hour), To: scanBase.Add(time.Hour), Kinds: []string{"person"}}
	wantCode(t, call(c, rpc.MethodAISearch, rpc.AISearchParams{Channels: []rpc.AISearchChannel{{DeviceID: "nope", Channel: 1}}, From: q.From, To: q.To}, nil), rpc.CodeNotFound)
	wantCode(t, call(c, rpc.MethodAISearch, rpc.AISearchParams{Channels: q.Channels, From: q.To, To: q.From}, nil), rpc.CodeInvalid)

	var res scan.Result
	if err := call(c, rpc.MethodAISearch, q, &res); err != nil || res.JobID == "" {
		t.Fatalf("search %+v %v", res, err)
	}
	res0 := res.JobID
	if got := scan.Total(res.Coverage[0].Missing); got != 15*time.Minute {
		t.Fatalf("missing %v", got)
	}
	var st scan.Progress
	waitFor(t, "scan done", func() bool {
		_ = call(c, rpc.MethodAIScanStatus, rpc.AIScanJobParams{JobID: res.JobID}, &st)
		return st.State == scan.StateDone
	})
	// 10 min of schedule recording (1 chunk) + 5 min of motion (1 chunk, first).
	if st.ChunksTotal != 2 || st.Found != 2 || st.Failed != 0 {
		t.Fatalf("progress %+v", st)
	}
	an.mu.Lock()
	first, n, read := an.specs[0], len(an.specs), an.bytes
	an.mu.Unlock()
	if n != 2 || first.Speed != app.ScanSpeed || !first.Start.Equal(scanBase.Add(10*time.Minute)) || read == 0 {
		t.Fatalf("analysed %+v (%d chunks, %d bytes)", first, n, read)
	}
	// The scan streams went through the speed proxy and are gone.
	waitFor(t, "scan streams removed", func() bool { return len(e.manager.Sources()) == 0 })
	// Answered from the index now.
	res = scan.Result{}
	if err := call(c, rpc.MethodAISearch, q, &res); err != nil || res.JobID != "" || len(res.Results) != 2 {
		t.Fatalf("again %+v %v\nanalyzed %v\nmissing %v\nunrec %v", res, err, res.Coverage[0].Analyzed, res.Coverage[0].Missing, res.Coverage[0].Unrecorded)
	}
	var list struct {
		Jobs []scan.Progress `json:"jobs"`
	}
	if err := call(c, rpc.MethodAIScanList, nil, &list); err != nil || len(list.Jobs) != 1 {
		t.Fatalf("list %+v %v", list, err)
	}
	wantCode(t, call(c, rpc.MethodAIScanCancel, rpc.AIScanJobParams{JobID: "nope"}, nil), rpc.CodeNotFound)
	wantCode(t, call(c, rpc.MethodAIAppearancePicture, rpc.AIAppearanceParams{ID: res.Results[0].ID}, nil), rpc.CodeNotFound)
	// Every search is in the audit log, with how many it found.
	if !strings.Contains(e.wire.String(), `"ai.scan.progress"`) || !strings.Contains(e.wire.String(), `"ai.result"`) {
		t.Fatal("no notifications")
	}
	entries, _, _ := e.audit.List(context.Background(), audit.Query{From: time.Now().Add(-time.Hour), To: time.Now().Add(time.Hour), Kinds: []string{audit.KindAISearch}, Limit: 100})
	if len(entries) != 2 || fmt.Sprint(entries[0].Detail["results"]) != "2" || fmt.Sprint(entries[1].Detail["results"]) != "0" || entries[1].Detail["jobId"] != res0 {
		t.Fatalf("audit %+v", entries)
	}
}
