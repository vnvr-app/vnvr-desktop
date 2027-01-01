package app_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	rec "github.com/vnvr-app/vnvr-desktop/core/internal/recorder"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

func TestRecordingRPC(t *testing.T) {
	var st *store.SQLite
	e := newEnv(t, func(d *app.Deps) { st = d.Store.(*store.SQLite) })
	c := e.connect()
	d := e.addHik(c)

	// No recorder on this core: unsupported.
	wantCode(t, call(c, rpc.MethodRecordingConfigGet, struct{}{}, nil), rpc.CodeUnsupported)

	dir := filepath.Join(t.TempDir(), "rec")
	m := rec.New(rec.Options{Store: st, Streams: e.app.RecorderStreams(), DefaultDir: dir, Reconcile: time.Hour, Janitor: time.Hour})
	e.app.SetRecorder(m)
	bg := &fakeBackground{}
	e.app.SetRecordingHost(bg, func() bool { return false })

	var cfg rpc.RecordingConfig
	if err := call(c, rpc.MethodRecordingConfigGet, struct{}{}, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Dir != dir || cfg.MinFreePercent != 15 || cfg.Total == 0 || cfg.Channels != 0 {
		t.Fatalf("config %+v", cfg)
	}
	days := 14
	if err := call(c, rpc.MethodRecordingConfigSet, rpc.RecordingConfigSetParams{RetentionDays: &days}, &cfg); err != nil || cfg.RetentionDays != 14 || cfg.Dir != dir {
		t.Fatalf("set %+v %v", cfg, err)
	}
	bad := "not/absolute"
	if cfg.Enabled || cfg.Background != "app" {
		t.Fatalf("master switch on by default or wrong mode: %+v", cfg)
	}
	on := true
	if err := call(c, rpc.MethodRecordingConfigSet, rpc.RecordingConfigSetParams{Enabled: &on}, &cfg); err != nil || !cfg.Enabled || !bg.on {
		t.Fatalf("enable: %v %+v background %v", err, cfg, bg.on)
	}
	wantCode(t, call(c, rpc.MethodRecordingConfigSet, rpc.RecordingConfigSetParams{Dir: &bad}, nil), rpc.CodeInvalid)
	neg := -1
	wantCode(t, call(c, rpc.MethodRecordingConfigSet, rpc.RecordingConfigSetParams{RetentionDays: &neg}, nil), rpc.CodeInvalid)

	var rs rpc.RecordingSettings
	if err := call(c, rpc.MethodRecordingSettingsGet, rpc.AIChannelParams{DeviceID: d.ID, Channel: 1}, &rs); err != nil || rs.Enabled || rs.Stream != "main" || rs.State != "off" {
		t.Fatalf("default %+v %v", rs, err)
	}
	if err := call(c, rpc.MethodRecordingSettingsSet, rpc.RecordingSettingsSetParams{DeviceID: d.ID, Channel: 1, Enabled: true, Stream: "sub"}, &rs); err != nil || !rs.Enabled || rs.Stream != "sub" {
		t.Fatalf("set %+v %v", rs, err)
	}
	wantCode(t, call(c, rpc.MethodRecordingSettingsSet, rpc.RecordingSettingsSetParams{DeviceID: d.ID, Channel: 1, Enabled: true, Stream: "4k"}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodRecordingSettingsSet, rpc.RecordingSettingsSetParams{DeviceID: "nope", Channel: 1, Enabled: true}, nil), rpc.CodeNotFound)
	// Mode, schedule and event settings; omitted fields are kept.
	if rs.Mode != "continuous" || len(rs.Schedule) != 168 || rs.PreSeconds != 5 || rs.PostSeconds != 10 || len(rs.EventKinds) == 0 {
		t.Fatalf("event defaults %+v", rs)
	}
	sched := strings.Repeat("e", 24*5) + strings.Repeat("-", 48)
	pre, post := 8, 30
	kinds := []string{"person", "vehicle"}
	if err := call(c, rpc.MethodRecordingSettingsSet, rpc.RecordingSettingsSetParams{DeviceID: d.ID, Channel: 1, Enabled: true, Mode: "schedule",
		Schedule: &sched, EventKinds: &kinds, PreSeconds: &pre, PostSeconds: &post}, &rs); err != nil ||
		rs.Mode != "schedule" || rs.Schedule != sched || rs.PreSeconds != 8 || rs.PostSeconds != 30 || len(rs.EventKinds) != 2 || rs.Stream != "sub" {
		t.Fatalf("schedule %+v %v", rs, err)
	}
	if err := call(c, rpc.MethodRecordingSettingsSet, rpc.RecordingSettingsSetParams{DeviceID: d.ID, Channel: 1, Enabled: true, Mode: "events"}, &rs); err != nil ||
		rs.Mode != "events" || rs.Schedule != sched || rs.PreSeconds != 8 {
		t.Fatalf("mode only %+v %v", rs, err)
	}
	short, tooLong, badKinds := "ccc", 31, []string{"person", "ghost"}
	for _, p := range []rpc.RecordingSettingsSetParams{
		{DeviceID: d.ID, Channel: 1, Enabled: true, Mode: "sometimes"},
		{DeviceID: d.ID, Channel: 1, Enabled: true, Schedule: &short},
		{DeviceID: d.ID, Channel: 1, Enabled: true, PreSeconds: &tooLong},
		{DeviceID: d.ID, Channel: 1, Enabled: true, EventKinds: &badKinds},
	} {
		wantCode(t, call(c, rpc.MethodRecordingSettingsSet, p, nil), rpc.CodeInvalid)
	}
	if err := call(c, rpc.MethodRecordingConfigGet, struct{}{}, &cfg); err != nil || cfg.Channels != 1 {
		t.Fatalf("channels %+v %v", cfg, err)
	}

	// An indexed file is listed and opened through the gateway.
	now := time.Now().Truncate(time.Second)
	p := filepath.Join(dir, "x.mp4")
	_ = os.MkdirAll(dir, 0o750)
	_ = os.WriteFile(p, []byte("mp4"), 0o640)
	id, err := st.AddRecording(context.Background(), store.Recording{DeviceID: d.ID, Channel: 1, Stream: "main", Path: p, Start: now.Add(-time.Minute), End: now, Size: 3})
	if err != nil {
		t.Fatal(err)
	}
	var list rpc.RecordingListResult
	if _, err := st.AddRecording(context.Background(), store.Recording{DeviceID: d.ID, Channel: 1, Stream: "main", Path: p + "2", Start: now.Add(-30 * time.Second), End: now, Trigger: "event"}); err != nil {
		t.Fatal(err)
	}
	if err := call(c, rpc.MethodRecordingList, rpc.RecordingListParams{DeviceID: d.ID, Channel: 1, From: now.Add(-time.Hour), To: now.Add(time.Hour)}, &list); err != nil ||
		len(list.Files) != 2 || list.Files[0].ID != id || list.Files[0].Trigger != "continuous" || list.Files[1].Trigger != "event" {
		t.Fatalf("list %+v %v", list, err)
	}
	if err := call(c, rpc.MethodRecordingList, rpc.RecordingListParams{DeviceID: d.ID, Channel: 2, From: now.Add(-time.Hour), To: now.Add(time.Hour)}, &list); err != nil || len(list.Files) != 0 {
		t.Fatalf("other channel %+v %v", list, err)
	}
	wantCode(t, call(c, rpc.MethodRecordingList, rpc.RecordingListParams{DeviceID: d.ID, Channel: 1, From: now, To: now.Add(-time.Hour)}, nil), rpc.CodeInvalid)
	var open rpc.RecordingOpenResult
	if err := call(c, rpc.MethodRecordingOpen, rpc.RecordingOpenParams{ID: id}, &open); err != nil || open.URL == "" || open.Mime != "video/mp4" {
		t.Fatalf("open %+v %v", open, err)
	}
	if len(e.gateway.Files) != 1 || e.gateway.Files[0] != p {
		t.Fatalf("served %v", e.gateway.Files)
	}
	wantCode(t, call(c, rpc.MethodRecordingOpen, rpc.RecordingOpenParams{ID: id + 100}, nil), rpc.CodeNotFound)

	// The same files as recordings to search and play, as the Hub's viewers do.
	video, err := os.ReadFile(filepath.Join("..", "recorder", "testdata", "frag.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(p, video, 0o640)
	find := rpc.RecordingsSearchParams{DeviceID: d.ID, Channel: 1, From: now.Add(-time.Hour), To: now.Add(time.Hour), Source: rpc.SourceComputer}
	var found rpc.RecordingsSearchResult
	if err := call(c, rpc.MethodRecordingsFind, find, &found); err != nil || len(found.Recordings) != 2 || found.Recordings[0].Event || !found.Recordings[1].Event {
		t.Fatalf("found %+v %v", found, err)
	}
	find.Source = "cloud"
	wantCode(t, call(c, rpc.MethodRecordingsFind, find, nil), rpc.CodeInvalid)
	play := rpc.PlaybackOpenParams{DeviceID: d.ID, Channel: 1, Start: now.Add(-time.Minute), Source: rpc.SourceComputer}
	var tr rpc.LiveOpenResult
	if err := call(c, rpc.MethodPlaybackOpen, play, &tr); err != nil || tr.TrackID == "" || tr.Codec == "" {
		t.Fatalf("play %+v %v", tr, err)
	}
	if ti, ok := e.app.Track(tr.TrackID); !ok || ti.Open == nil || !ti.Playback {
		t.Fatalf("track %+v", ti)
	}
	if err := call(c, "live.close", rpc.LiveCloseParams{TrackID: tr.TrackID}, nil); err != nil {
		t.Fatal(err)
	}
	play.Start = now.Add(-30 * time.Minute)
	wantCode(t, call(c, rpc.MethodPlaybackOpen, play, nil), rpc.CodeNotFound)
	play.Channel = 99
	wantCode(t, call(c, rpc.MethodPlaybackOpen, play, nil), rpc.CodeNotFound)
}

type fakeBackground struct{ on bool }

func (f *fakeBackground) Mode() string      { return "app" }
func (f *fakeBackground) Set(on bool) error { f.on = on; return nil }
