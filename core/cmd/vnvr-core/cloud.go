package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/cloud"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ipc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// startCloud wires what this installation says to VNVR (package cloud). It
// returns nil for --fake, which must not be counted.
func startCloud(ctx context.Context, c config, srv *rpc.Server, log *slog.Logger) *cloud.Client {
	if c.Fake {
		return nil
	}
	cl, err := cloud.Open(cloud.Options{DataDir: c.DataDir, Version: version, Logger: log})
	if err != nil {
		// Remote access on the local network works without it.
		log.Warn("cannot read the install file", "err", err)
		return nil
	}
	get := func() rpc.Stats {
		on, asked := cl.Stats()
		return rpc.Stats{Available: cl.Available(), Asked: asked, Enabled: on}
	}
	srv.Handle(rpc.MethodStatsGet, func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		return get(), nil
	})
	srv.Handle(rpc.MethodStatsSet, func(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
		var p rpc.StatsSetParams
		if err := rpc.DecodeParams(raw, &p); err != nil {
			return nil, err
		}
		if err := cl.SetStats(p.Enabled); err != nil {
			return nil, err
		}
		return get(), nil
	})
	go cl.Run(ctx)
	return cl
}

// uninstallPing is `vnvr-core uninstall-ping`, run by the Windows uninstaller.
// It never fails the uninstall.
func uninstallPing() {
	dir, err := ipc.DefaultDataDir()
	if err != nil {
		return
	}
	if _, err := os.Stat(dir); err != nil {
		return
	}
	cl, err := cloud.Open(cloud.Options{DataDir: dir, Version: version})
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := cl.Uninstall(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "vnvr-core:", err)
	}
}
