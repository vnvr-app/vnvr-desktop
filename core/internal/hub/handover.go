package hub

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/pairing"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// Installer handover (docs/reference/hub-protocol.md): an installer sets up this
// Hub, then the customer's own VNVR pairs from a handover link and becomes
// the owner. Every client the installer paired (and every other owner)
// loses access, or keeps operator access for 7, 30 or 90 days when the
// customer allows it on their screen. The customer can revoke that at any
// time (access.revoke, remotely, or hub.clients.revoke on this computer);
// it ends by itself at expiry.

// Audit kinds recorded by this package (package audit names the same).
const (
	auditPair          = "hub.pair"
	auditHandover      = "hub.handover"
	auditMaintenance   = "hub.maintenanceEnd"
	auditClientRevoke  = "hub.clientRevoke"
	auditSessionStart  = "session.start"
	auditSessionEnd    = "session.end"
	sweepEvery         = time.Minute
	maxInstallerName   = 64
	errHandoverNotHub  = "This computer is not a Hub"
	errHandoverRunning = "Another device is pairing with the Hub"
)

// Local methods.
const (
	MethodHubHandoverStart = "hub.handover.start"
	// MethodHubRemoteAccessList / Revoke forward access.* to the Hub this
	// computer is a client of (the customer's side of a handover).
	MethodHubRemoteAccessList   = "hub.remote.access.list"
	MethodHubRemoteAccessRevoke = "hub.remote.access.revoke"
)

// HandoverStartParams are the params of hub.handover.start.
type HandoverStartParams struct {
	MaintenanceDays int    `json:"maintenanceDays"` // 0, 7, 30 or 90
	Installer       string `json:"installer"`       // shown to the customer
}

func (s *Service) now() time.Time {
	if s.o.Now != nil {
		return s.o.Now()
	}
	return time.Now()
}

func (s *Service) audit(ctx context.Context, a rpc.Actor, kind, target string, d map[string]any) {
	if s.o.Audit != nil {
		s.o.Audit(ctx, a, kind, target, d)
	}
}

func (s *Service) installerMode() bool {
	return s.o.InstallerMode != nil && s.o.InstallerMode()
}

// decorate tags clients paired while installer mode is on.
func (s *Service) decorate(c *store.HubClient) {
	if s.installerMode() {
		c.Access = store.AccessInstaller
	}
}

// paired records a finished pairing (called from the pairing callback).
func (s *Service) paired(c *store.HubClient) {
	if c == nil {
		return
	}
	s.audit(context.Background(), rpc.Actor{Kind: rpc.ActorLocal}, auditPair, c.Name,
		map[string]any{"clientId": c.ID, "role": c.Role, "platform": c.Platform, "access": c.Access})
}

// handover runs inside the pairing request, after the owner is stored.
func (s *Service) handover(ctx context.Context, owner store.HubClient, keep bool, days int) (proto.HandoverGrant, error) {
	var g proto.HandoverGrant
	list, err := s.o.Store.ListHubClients(ctx)
	if err != nil {
		return g, err
	}
	now := s.now()
	until := now.Add(time.Duration(days) * 24 * time.Hour)
	var kept, removed []string
	for _, c := range list {
		if c.ID == owner.ID {
			continue
		}
		if c.Role != string(proto.RoleOwner) && c.Access == store.AccessNormal {
			continue // a viewer or operator added for the customer's family stays
		}
		if keep && days > 0 {
			c.Role = string(proto.RoleOperator)
			c.Access = store.AccessMaintenance
			c.ExpiresAt = until
			if err := s.o.Store.PutHubClient(ctx, c); err != nil {
				return g, err
			}
			if s.o.Sessions != nil {
				s.o.Sessions.UpdateClient(c)
			}
			kept = append(kept, c.Name)
			continue
		}
		if err := s.o.Store.DeleteHubClient(ctx, c.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
			return g, err
		}
		if s.o.Sessions != nil {
			s.o.Sessions.CloseClient(c.ID, proto.ReasonRevoked)
		}
		removed = append(removed, c.Name)
		g.Removed++
	}
	if keep && days > 0 && len(kept) > 0 {
		g.MaintenanceUntil = until.Unix()
	}
	d := map[string]any{"ownerId": owner.ID, "removed": removed, "maintenance": kept}
	if g.MaintenanceUntil > 0 {
		d["maintenanceUntil"] = until.UTC().Format(time.RFC3339)
		d["maintenanceDays"] = days
	}
	s.audit(ctx, rpc.Actor{Kind: rpc.ActorLocal}, auditHandover, owner.Name, d)
	s.log.Info("handed over", "owner", owner.ID, "removed", len(removed), "maintenance", len(kept), "days", days)
	if s.o.OnHandedOver != nil {
		s.o.OnHandedOver(owner.Name)
	}
	go func() {
		s.clientsChanged()
		s.SessionsChanged()
	}()
	return g, nil
}

// sweep ends expired maintenance access.
func (s *Service) sweep(ctx context.Context) {
	list, err := s.o.Store.ListHubClients(ctx)
	if err != nil {
		return
	}
	now, changed := s.now(), false
	for _, c := range list {
		if !c.Expired(now) {
			continue
		}
		if err := s.o.Store.DeleteHubClient(ctx, c.ID); err != nil {
			continue
		}
		if s.o.Sessions != nil {
			s.o.Sessions.CloseClient(c.ID, proto.ReasonRevoked)
		}
		changed = true
		s.audit(ctx, rpc.Actor{Kind: rpc.ActorSystem}, auditMaintenance, c.Name, map[string]any{"clientId": c.ID, "reason": "expired"})
		s.log.Info("maintenance access expired", "client", c.ID)
	}
	if changed {
		s.clientsChanged()
		s.SessionsChanged()
	}
}

func (s *Service) sweepLoop() {
	t := time.NewTicker(sweepEvery)
	defer t.Stop()
	for {
		s.sweep(s.ctx)
		s.register() // renews the free VNVR Cloud licence when due
		s.refreshLicence()
		select {
		case <-s.ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) handoverStart(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p HandoverStartParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if s.Role() != rpc.RoleHub {
		return nil, rpc.NewError(rpc.CodeInvalid, errHandoverNotHub)
	}
	if len(p.Installer) > maxInstallerName*4 {
		return nil, errInvalid
	}
	ps := s.pairServer()
	if ps == nil {
		return nil, rpc.ErrInternal
	}
	st, err := ps.StartHandover(p.MaintenanceDays, p.Installer)
	if err != nil {
		if errors.Is(err, pairing.ErrNoAddress) {
			return nil, rpc.NewError(rpc.CodeUnreachable, "This computer is not connected to a local network")
		}
		return nil, errInvalid
	}
	return pairingState(st), nil
}

// AccessList answers access.list from a remote owner.
func (s *Service) AccessList(ctx context.Context, caller string) (proto.AccessList, error) {
	list, err := s.o.Store.ListHubClients(ctx)
	if err != nil {
		return proto.AccessList{}, err
	}
	out := proto.AccessList{Clients: []proto.AccessEntry{}}
	for _, c := range list {
		e := proto.AccessEntry{ID: c.ID, Name: c.Name, Platform: c.Platform, Role: proto.Role(c.Role), Access: c.Access,
			PairedAt: c.PairedAt.Unix(), Self: c.ID == caller}
		if !c.ExpiresAt.IsZero() {
			e.ExpiresAt = c.ExpiresAt.Unix()
		}
		if !c.LastSeen.IsZero() {
			e.LastSeen = c.LastSeen.Unix()
		}
		e.Online = s.o.Sessions != nil && s.o.Sessions.Online(c.ID)
		out.Clients = append(out.Clients, e)
	}
	return out, nil
}

// AccessRevoke answers access.revoke from a remote owner. An owner cannot
// revoke itself this way (it would lock the customer out by mistake).
func (s *Service) AccessRevoke(ctx context.Context, caller rpc.Actor, id string) error {
	if id == "" || id == caller.ID {
		return rpc.NewError(rpc.CodeInvalid, "Invalid parameters")
	}
	c, err := s.o.Store.GetHubClient(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return errClientNotFound
	}
	if err != nil {
		return err
	}
	if err := s.o.Store.DeleteHubClient(ctx, id); err != nil {
		return err
	}
	kind := auditClientRevoke
	if c.Access == store.AccessMaintenance {
		kind = auditMaintenance
	}
	s.audit(ctx, caller, kind, c.Name, map[string]any{"clientId": c.ID, "reason": "revoked"})
	s.log.Info("paired device revoked remotely", "client", id, "by", caller.ID)
	// The caller's call returns before its own session list changes.
	go func() {
		if s.o.Sessions != nil {
			s.o.Sessions.CloseClient(id, proto.ReasonRevoked)
		}
		s.clientsChanged()
		s.SessionsChanged()
	}()
	return nil
}

// RemoteCaller is a Remote that can forward a call to its Hub.
type RemoteCaller interface {
	Call(ctx context.Context, method string, params, out any) error
}

func (s *Service) remoteCall(ctx context.Context, method string, params, out any) error {
	rc, ok := s.o.Remote.(RemoteCaller)
	if !ok || s.Role() != rpc.RoleClient {
		return rpc.NewError(rpc.CodeInvalid, "This computer is not connected to a Hub")
	}
	return rc.Call(ctx, method, params, out)
}

func (s *Service) registerHandover(srv *rpc.Server) {
	srv.Handle(MethodHubHandoverStart, s.handoverStart)
	srv.Handle(MethodHubRemoteAccessList, func(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
		var out proto.AccessList
		if err := s.remoteCall(ctx, proto.MethodAccessList, struct{}{}, &out); err != nil {
			return nil, err
		}
		if out.Clients == nil {
			out.Clients = []proto.AccessEntry{}
		}
		return out, nil
	})
	srv.Handle(MethodHubRemoteAccessRevoke, func(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
		var p proto.AccessRevoke
		if err := rpc.DecodeParams(raw, &p); err != nil {
			return nil, err
		}
		if err := s.remoteCall(ctx, proto.MethodAccessRevoke, p, nil); err != nil {
			return nil, err
		}
		s.audit(ctx, x.Actor(), auditClientRevoke, p.ID, map[string]any{"clientId": p.ID, "hub": s.remoteName()})
		return struct{}{}, nil
	})
}

func (s *Service) remoteName() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.remote != nil {
		return s.remote.HubName
	}
	return ""
}
