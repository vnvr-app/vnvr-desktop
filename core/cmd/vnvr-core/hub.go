package main

import (
	"context"
	"log/slog"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/audit"
	"github.com/vnvr-app/vnvr-desktop/core/internal/cloud"
	"github.com/vnvr-app/vnvr-desktop/core/internal/discovery"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/announce"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/client"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/direct"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/peer"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

type hubDeps struct {
	audit      *audit.Log
	installer  func() bool
	handedOver func(owner string)
	srv        *rpc.Server
	notify     func(method string, params any) // srv.Notify, seen by the notification center
	app        *app.App
	vault      vault.Vault
	store      *store.SQLite
	log        *slog.Logger
	media      stream.MSESource // nil in fake mode
	gateway    stream.Gateway
	transcoder *stream.Transcoder
	version    string
	cloud      *cloud.Client // nil for --fake
}

// startHub wires remote access (docs/reference/hub-protocol.md).
func startHub(ctx context.Context, d hubDeps) (*hub.Service, error) {
	var svc *hub.Service
	// The callbacks run only after Start, when svc is set.
	var mgr *peer.Manager
	dir := direct.New(direct.Options{
		Logger: d.log,
		OnMsg:  func(m proto.RelayMsg) { mgr.HandleDirect(m) },
		OnPort: func(port int) { svc.DirectPort(port) },
	})
	mgr = peer.New(peer.Options{
		RPC:              d.srv,
		Tracks:           d.app,
		Media:            d.media,
		Store:            d.store,
		HubName:          func() string { return svc.HubName() },
		Version:          d.version,
		Logger:           d.log,
		OnSessions:       func() { svc.SessionsChanged() },
		OnClients:        func() { svc.ClientsChanged() },
		OnRelay:          func() { svc.Changed(); svc.CloudChanged() },
		OnCloud:          func() { svc.CloudChanged() },
		Admin:            adminFn{func() *hub.Service { return svc }},
		Audit:            d.audit.Record,
		ViolationChannel: d.app.ViolationChannel,
		OwnTURN:          func(ctx context.Context) []proto.ICEServer { return svc.OwnTURN(ctx) },
		Direct:           dir.Send,
		DirectAddrs:      dir.Addrs,
	})
	gw, _ := d.gateway.(stream.SourceGateway)
	remote := client.New(client.Options{
		Transcoder: d.transcoder,
		RPC:        d.srv,
		Gateway:    gw,
		Vault:      d.vault,
		Logger:     d.log,
		Version:    d.version,
		OnChange:   func() { svc.Changed() },
		Find:       discovery.FindHub,
		OnDirect:   func(id string, addrs []string) { svc.RemoteDirect(id, addrs) },
		Audit:      d.audit.Record,
	})
	var account hub.Account
	if d.cloud != nil && d.cloud.Available() {
		account = d.cloud
	}
	svc, err := hub.New(ctx, hub.Options{
		Account:       account,
		Vault:         d.vault,
		Store:         d.store,
		Logger:        d.log,
		Notify:        d.notify,
		SetRole:       d.srv.SetRole,
		Sessions:      mgr,
		Remote:        remote,
		Announcer:     announce.New(announce.Options{Logger: d.log}),
		Direct:        dir,
		Audit:         d.audit.Record,
		InstallerMode: d.installer,
		OnHandedOver:  d.handedOver,
	})
	if err != nil {
		return nil, err
	}
	svc.Register(d.srv)
	svc.Start()
	return svc, nil
}

// adminFn defers to the service, which exists only after the manager.
type adminFn struct{ svc func() *hub.Service }

func (a adminFn) AccessList(ctx context.Context, caller string) (proto.AccessList, error) {
	return a.svc().AccessList(ctx, caller)
}
func (a adminFn) AccessRevoke(ctx context.Context, caller rpc.Actor, id string) error {
	return a.svc().AccessRevoke(ctx, caller, id)
}
