package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// Camera groups: cameras the user gathers under one name, shown like a
// recorder with its channels. Separate cameras (RTSP links, single IP cameras)
// move into one group; channels of recorders stay in their recorder as well.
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
	// Channels are the channels of recorders in the group. groups.update
	// replaces them; when absent they stay as they are.
	Channels *[]model.GroupChannel `json:"channels,omitempty"`
}

type GroupIDParams struct {
	GroupID string `json:"groupId"`
}

type GroupResult struct {
	Group model.Group `json:"group"`
}

var (
	errGroupNotCamera = rpc.NewError(rpc.CodeInvalid, "Only a single camera can join a group, not a recorder")
	errGroupNoChannel = rpc.NewError(rpc.CodeNotFound, "Camera not found")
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

// listGroups returns the groups with the channels devs have now. A channel the
// user took out of its recorder's list keeps its place for when it is back.
func (a *App) listGroups(ctx context.Context, devs []model.Device) []model.Group {
	gs, err := a.groupStore()
	if err != nil {
		return nil
	}
	l, err := gs.ListGroups(ctx)
	if err != nil {
		a.log.Warn("groups: list", "err", err)
		return nil
	}
	have := recorderChannels(devs)
	for i := range l {
		l[i].Channels = slices.DeleteFunc(l[i].Channels, func(c model.GroupChannel) bool { return !have[c] })
	}
	return l
}

// recorderChannels is the set of channels that can be in groups on their own:
// those of recorders. A separate camera is in a group as a device.
func recorderChannels(devs []model.Device) map[model.GroupChannel]bool {
	out := map[model.GroupChannel]bool{}
	for _, d := range devs {
		if len(d.Channels) < 2 {
			continue
		}
		for _, c := range d.Channels {
			out[model.GroupChannel{DeviceID: d.ID, Channel: c.Index}] = true
		}
	}
	return out
}

// groupChannels checks the channels asked for a group and returns what to
// store: them, then those of old that no list shows now (see listGroups).
func (a *App) groupChannels(ctx context.Context, want, old []model.GroupChannel) ([]model.GroupChannel, error) {
	if len(want) > maxOrderKeys {
		return nil, invalid("Invalid parameters")
	}
	devs, err := a.d.Store.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	have := recorderChannels(devs)
	var out []model.GroupChannel
	for _, c := range want {
		if !have[c] {
			return nil, errGroupNoChannel
		}
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	for _, c := range old {
		if !have[c] {
			out = append(out, c)
		}
	}
	return out, nil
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
	if p.Channels != nil {
		if g.Channels, err = a.groupChannels(ctx, *p.Channels, nil); err != nil {
			return nil, err
		}
	}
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
	a.audit(ctx, x, "device.group", g.Name, map[string]any{"groupId": g.ID, "action": "add", "cameras": len(cams) + len(g.Channels)})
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
	from, chans := g.Name, g.Channels
	g.Name = name
	if p.Channels != nil {
		if g.Channels, err = a.groupChannels(ctx, *p.Channels, chans); err != nil {
			return nil, err
		}
	}
	renamed, moved := from != name, !slices.Equal(chans, g.Channels)
	if renamed || moved {
		if err := gs.PutGroup(ctx, g); err != nil {
			return nil, err
		}
		if renamed {
			a.audit(ctx, x, "device.group", g.Name, map[string]any{"groupId": g.ID, "action": "rename", "from": from, "to": name})
		}
		if moved {
			a.audit(ctx, x, "device.group", g.Name, map[string]any{"groupId": g.ID, "action": "cameras", "from": len(chans), "to": len(g.Channels)})
		}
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
