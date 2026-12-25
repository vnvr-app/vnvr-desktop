package hub

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/identity"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/pairing"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// The client role: pair with another Hub from its link (hub.connect.*).

var (
	errLink      = rpc.NewError(rpc.CodeInvalid, "This is not a valid pairing link")
	errLinkNewer = rpc.NewError(rpc.CodeInvalid, "This pairing link needs a newer VNVR")
)

func parseLink(s string) (proto.PairLink, error) {
	l, err := proto.ParseLink(s)
	if errors.Is(err, proto.ErrLinkVersion) {
		return l, errLinkNewer
	}
	if err != nil {
		return l, errLink
	}
	return l, nil
}

func (s *Service) registerConnect(srv *rpc.Server) {
	srv.Handle(rpc.MethodHubConnectPreview, s.connectPreview)
	srv.Handle(rpc.MethodHubConnectPair, s.connectPair)
	srv.Handle(rpc.MethodHubConnectForget, s.connectForget)
}

func (s *Service) connectPreview(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.HubLinkParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	l, err := parseLink(p.Link)
	if err != nil {
		return nil, err
	}
	if s.isOwnHub(l.HubID) {
		return nil, rpc.NewError(rpc.CodeInvalid, "This is the link of this computer")
	}
	k, err := identity.Load(s.o.Vault, identity.ClientKey)
	if err != nil {
		return nil, err
	}
	res := rpc.HubPreviewResult{HubID: l.HubID, HubName: l.Name, SAS: proto.SAS(l.HubPub, k.Public().(ed25519.PublicKey), l.Token)}
	if l.Handover {
		res.Handover = &rpc.HandoverPreview{Installer: l.Installer, MaintenanceDays: l.MaintenanceDays}
	}
	return res, nil
}

func (s *Service) isOwnHub(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hubKey != nil && proto.ID(s.hubKey.Public().(ed25519.PublicKey)) == id
}

func (s *Service) connectPair(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.HubLinkParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if s.o.Remote == nil {
		return nil, rpc.NewError(rpc.CodeUnsupported, "Not supported by this device")
	}
	l, err := parseLink(p.Link)
	if err != nil {
		return nil, err
	}
	if s.isOwnHub(l.HubID) {
		return nil, rpc.NewError(rpc.CodeInvalid, "This is the link of this computer")
	}
	k, err := identity.Load(s.o.Vault, identity.ClientKey)
	if err != nil {
		return nil, err
	}
	allow := p.AllowMaintenance
	g, err := pairing.PairWith(ctx, l, k, s.HubName(), proto.PlatformDesktop, &allow)
	switch {
	case errors.Is(err, pairing.ErrToken):
		return nil, rpc.NewError(rpc.CodeInvalid, "The pairing link is wrong, used or expired")
	case errors.Is(err, pairing.ErrRejected):
		return nil, rpc.NewError(rpc.CodeForbidden, "Pairing was rejected on the Hub")
	case errors.Is(err, pairing.ErrTimeout):
		return nil, rpc.NewError(rpc.CodeUnreachable, "Pairing was not confirmed on the Hub in time")
	case errors.Is(err, pairing.ErrBusy):
		return nil, rpc.NewError(rpc.CodeUnreachable, "Another device is pairing with the Hub")
	case errors.Is(err, pairing.ErrPin):
		return nil, rpc.NewError(rpc.CodeInvalid, "The Hub's key does not match the link")
	case err != nil:
		s.log.Info("pairing with a Hub failed", "err", err)
		return nil, rpc.NewError(rpc.CodeUnreachable, "Cannot reach the Hub on the local network")
	}
	rl := RemoteLink{HubID: g.HubID, HubPub: g.HubPub, HubName: g.HubName, Relay: g.Relay, Direct: proto.DirectAddrs(g.Direct), Role: g.Role, Chans: g.Channels}
	if g.Handover != nil {
		rl.Handover = &rpc.RemoteHandover{At: s.now().UTC(), Installer: l.Installer}
		if g.Handover.MaintenanceUntil > 0 {
			rl.Handover.MaintenanceUntil = time.Unix(g.Handover.MaintenanceUntil, 0).UTC()
		}
	}
	b, _ := json.Marshal(rl)
	s.mu.Lock() // also over the saves: RemoteDirect must not write the old Hub back
	if err := s.o.Store.SetSetting(ctx, keyRemote, string(b)); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if err := s.o.Store.SetSetting(ctx, keyRole, rpc.RoleClient); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.remote = &rl
	s.role = rpc.RoleClient
	s.mu.Unlock()
	s.log.Info("paired with a Hub", "hub", g.HubID, "role", string(g.Role))
	s.apply()
	if s.o.SetRole != nil {
		s.o.SetRole(rpc.RoleClient)
	}
	s.Changed()
	return s.status(), nil
}

func (s *Service) connectForget(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
	s.mu.Lock()
	if err := s.o.Store.SetSetting(ctx, keyRemote, ""); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	wasClient := s.role == rpc.RoleClient
	s.remote = nil
	if wasClient {
		s.role = rpc.RoleStandalone
	}
	s.mu.Unlock()
	if wasClient {
		if err := s.o.Store.SetSetting(ctx, keyRole, rpc.RoleStandalone); err != nil {
			return nil, err
		}
	}
	s.apply()
	if s.o.SetRole != nil {
		s.o.SetRole(s.Role())
	}
	s.Changed()
	return s.status(), nil
}
