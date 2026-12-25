package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// Camera groups: separate cameras (RTSP links, single IP cameras) the user
// gathers under one name, shown like a recorder with its channels.
const (
	MethodGroupsAdd    = "groups.add"
	MethodGroupsUpdate = "groups.update"
	MethodGroupsRemove = "groups.remove"
)

// GroupParams names a group (groups.add) or renames one (groups.update).
type GroupParams struct {
	GroupID string `json:"groupId,omitempty"`
	Name    string `json:"name"`
	// DeviceIDs (groups.add only) are cameras moved into the new group.
	DeviceIDs []string `json:"deviceIds,omitempty"`
}

type GroupIDParams struct {
	GroupID string `json:"groupId"`
}

type GroupResult struct {
	Group model.Group `json:"group"`
}

var (
	errGroupNotCamera = rpc.NewError(rpc.CodeInvalid, "Only a single camera can join a group, not a recorder")
	errGroupNotFound  = rpc.NewError(rpc.CodeNotFound, "Group not found")
)

func (a *App) registerGroups(s *rpc.Server) {
	s.Handle(MethodGroupsAdd, a.groupsAdd)
	s.Handle(MethodGroupsUpdate, a.groupsUpdate)
	s.Handle(MethodGroupsRemove, a.groupsRemove)
}

func (a *App) groupStore() (store.Groups, error) {
	gs, ok := a.d.Store.(store.Groups)
	if !ok {
		return nil, errUnsupported
	}
	return gs, nil
}

func (a *App) listGroups(ctx context.Context) []model.Group {
	gs, err := a.groupStore()
	if err != nil {
		return nil
	}
	l, err := gs.ListGroups(ctx)
	if err != nil {
		a.log.Warn("groups: list", "err", err)
		return nil
	}
	return l
}

// checkGroup: id names a stored group.
func (a *App) checkGroup(ctx context.Context, id string) error {
	gs, err := a.groupStore()
	if err != nil {
		return err
	}
	if _, err := gs.GetGroup(ctx, id); errors.Is(err, store.ErrNotFound) {
		return errGroupNotFound
	} else if err != nil {
		return err
	}
	return nil
}

func groupName(raw string) (string, error) {
	n := strings.TrimSpace(raw)
	if n == "" || utf8.RuneCountInString(n) > 100 {
		return "", invalid("Invalid name")
	}
	return n, nil
}

func (a *App) groupsAdd(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p GroupParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	name, err := groupName(p.Name)
	if err != nil {
		return nil, err
	}
	gs, err := a.groupStore()
	if err != nil {
		return nil, err
	}
	// Check the cameras before anything is stored.
	var cams []*model.Device
	for _, id := range p.DeviceIDs {
		d, err := a.d.Store.GetDevice(ctx, id)
		if err != nil {
			return nil, mapErr(err)
		}
		if len(d.Channels) != 1 {
			return nil, errGroupNotCamera
		}
		cams = append(cams, d)
	}
	g := model.Group{Name: name}
	for {
		if g.ID, err = newID(); err != nil {
			return nil, err
		}
		if _, err := gs.GetGroup(ctx, g.ID); errors.Is(err, store.ErrNotFound) {
			break
		} else if err != nil {
			return nil, err
		}
	}
	if err := gs.PutGroup(ctx, g); err != nil {
		return nil, err
	}
	for _, d := range cams {
		d.GroupID = g.ID
		if err := a.d.Store.PutDevice(ctx, *d); err != nil {
			return nil, err
		}
	}
	a.audit(ctx, x, "device.group", g.Name, map[string]any{"groupId": g.ID, "action": "add", "cameras": len(cams)})
	a.notify(rpc.NotifyDevicesChanged, nil)
	return GroupResult{Group: g}, nil
}

func (a *App) groupsUpdate(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p GroupParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	name, err := groupName(p.Name)
	if err != nil {
		return nil, err
	}
	gs, err := a.groupStore()
	if err != nil {
		return nil, err
	}
	g, err := gs.GetGroup(ctx, p.GroupID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, errGroupNotFound
	} else if err != nil {
		return nil, err
	}
	if g.Name != name {
		from := g.Name
		g.Name = name
		if err := gs.PutGroup(ctx, g); err != nil {
			return nil, err
		}
		a.audit(ctx, x, "device.group", g.Name, map[string]any{"groupId": g.ID, "action": "rename", "from": from, "to": name})
		a.notify(rpc.NotifyDevicesChanged, nil)
	}
	return GroupResult{Group: g}, nil
}

// groupsRemove deletes a group. Its cameras are kept, on their own.
func (a *App) groupsRemove(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p GroupIDParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	gs, err := a.groupStore()
	if err != nil {
		return nil, err
	}
	g, err := gs.GetGroup(ctx, p.GroupID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, errGroupNotFound
	} else if err != nil {
		return nil, err
	}
	if err := gs.DeleteGroup(ctx, g.ID); err != nil {
		return nil, mapErr(err)
	}
	a.audit(ctx, x, "device.group", g.Name, map[string]any{"groupId": g.ID, "action": "remove"})
	a.notify(rpc.NotifyDevicesChanged, nil)
	return struct{}{}, nil
}
