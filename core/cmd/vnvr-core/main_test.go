package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/audit"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ipc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// TestRunFake starts the real entry point in --fake mode and talks to it over
// the platform transport, exactly as the UI will.
func TestRunFake(t *testing.T) {
	dir, err := os.MkdirTemp("", "vnvr")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	ready := make(chan struct{})
	c := config{DataDir: dir, Fake: true, PipeName: fmt.Sprintf("vnvr-core-cmdtest-%d", time.Now().UnixNano()),
		ready: func() { close(ready) }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, c, slog.New(slog.DiscardHandler)) }()
	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("run: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("not ready")
	}

	icfg := ipc.Config{DataDir: dir, PipeName: c.PipeName}
	tok, err := ipc.ReadToken(icfg)
	if err != nil || len(tok) != 64 {
		t.Fatalf("token %q %v", tok, err)
	}
	conn, err := ipc.Dial(ctx, icfg)
	if err != nil {
		t.Fatal(err)
	}
	cl := rpc.NewClient(conn, nil)
	call := func(m string, p, r any) error {
		cctx, ccancel := context.WithTimeout(ctx, 5*time.Second)
		defer ccancel()
		return cl.Call(cctx, m, p, r)
	}
	var hello rpc.HelloResult
	if err := call(rpc.MethodHello, rpc.HelloParams{Proto: 1, Client: "test", Token: tok}, &hello); err != nil || hello.CoreVersion != version {
		t.Fatalf("hello %+v %v", hello, err)
	}
	var dr rpc.DeviceResult
	if err := call(rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.64", Username: "admin", Password: "fake"}, &dr); err != nil {
		t.Fatal(err)
	}
	var lo rpc.LiveOpenResult
	if err := call(rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: dr.Device.ID, Channel: 1, Stream: model.StreamMain}, &lo); err != nil || lo.Token == "" {
		t.Fatalf("live.open %+v %v", lo, err)
	}
	// The notification center and system.info answer on a real server.
	var item rpc.NoticeItem
	if err := call(rpc.MethodNotificationsAdd, rpc.NotificationsAddParams{Kind: "update.available", Level: rpc.LevelInfo, Link: "settings/about", Params: map[string]string{"version": "9.9.9"}}, &item); err != nil || item.ID == 0 {
		t.Fatalf("notifications.add %+v %v", item, err)
	}
	var nl rpc.NotificationsListResult
	if err := call(rpc.MethodNotificationsList, struct{}{}, &nl); err != nil || nl.Unread != 1 || len(nl.Items) != 1 {
		t.Fatalf("notifications.list %+v %v", nl, err)
	}
	var info rpc.SystemInfo
	if err := call(rpc.MethodSystemInfo, struct{}{}, &info); err != nil || info.CoreVersion != version {
		t.Fatalf("system.info %+v %v", info, err)
	}
	cl.Close()

	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(icfg.TokenPath()); !os.IsNotExist(err) {
		t.Fatal("token file left behind")
	}

	// Devices persist across restarts (store + vault on disk).
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	ready = make(chan struct{})
	c.ready = func() { close(ready) }
	go func() { done <- run(ctx, c, slog.New(slog.DiscardHandler)) }()
	<-ready
	tok, _ = ipc.ReadToken(icfg)
	conn, err = ipc.Dial(ctx, icfg)
	if err != nil {
		t.Fatal(err)
	}
	cl = rpc.NewClient(conn, nil)
	defer cl.Close()
	if err := call(rpc.MethodHello, rpc.HelloParams{Proto: 1, Token: tok}, nil); err != nil {
		t.Fatal(err)
	}
	var list rpc.DevicesListResult
	if err := call(rpc.MethodDevicesList, nil, &list); err != nil || len(list.Devices) != 1 {
		t.Fatalf("after restart %+v %v", list, err)
	}
	// The password came back from the vault: live.open works without re-entering it.
	if err := call(rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: list.Devices[0].ID, Channel: 2, Stream: model.StreamSub}, &lo); err != nil {
		t.Fatal(err)
	}
	// The audit log survived the restart, with an intact chain.
	var al audit.ListResult
	if err := call(audit.MethodList, audit.Query{}, &al); err != nil || len(al.Entries) != 1 || al.Entries[0].Kind != audit.KindDeviceAdd {
		t.Fatalf("audit %+v %v", al, err)
	}
	var vr audit.Result
	if err := call(audit.MethodVerify, nil, &vr); err != nil || !vr.OK {
		t.Fatalf("verify %+v %v", vr, err)
	}
}

func TestRunRealMissingGo2rtc(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c := config{DataDir: dir, Go2rtc: filepath.Join(dir, "no-such-go2rtc"), fileVault: true}
	if err := run(ctx, c, slog.New(slog.DiscardHandler)); err == nil {
		t.Fatal("real mode must fail when the go2rtc binary is missing")
	}
}
