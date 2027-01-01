package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// The order the user dragged the cameras of a recorder or group into. It is
// kept here, not only in the window, so devices paired with this Hub list the
// cameras the same way.
const (
	settingDevicesOrder = "devices.order" // JSON of map[unit][]key; written only by devices.order.set
	groupUnitPrefix     = "g:"            // unit id of a group: "g:<group id>"
	maxOrderKeys        = 1024
)

// orderKey is a camera in an order: "<device id>:<channel>".
func orderKey(dev string, ch int) string { return dev + ":" + strconv.Itoa(ch) }

func (a *App) readOrder(ctx context.Context) (map[string][]string, error) {
	v, err := a.d.Store.GetSetting(ctx, settingDevicesOrder)
	if errors.Is(err, store.ErrNotFound) || (err == nil && v == "") {
		return map[string][]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	m := map[string][]string{}
	if json.Unmarshal([]byte(v), &m) != nil || m == nil {
		return map[string][]string{}, nil // unreadable: as if never arranged
	}
	return m, nil
}

// unitKeys lists the cameras each recorder and group has now.
func unitKeys(devs []model.Device, groups []model.Group) map[string][]string {
	out := map[string][]string{}
	for _, d := range devs {
		for _, c := range d.Channels {
			k := orderKey(d.ID, c.Index)
			out[d.ID] = append(out[d.ID], k)
			if d.GroupID != "" && len(d.Channels) == 1 {
				out[groupUnitPrefix+d.GroupID] = append(out[groupUnitPrefix+d.GroupID], k)
			}
		}
	}
	for _, g := range groups {
		for _, c := range g.Channels {
			out[groupUnitPrefix+g.ID] = append(out[groupUnitPrefix+g.ID], orderKey(c.DeviceID, c.Channel))
		}
	}
	return out
}

// currentOrder is the saved order without the cameras that are gone. groups
// come from listGroups.
func currentOrder(saved map[string][]string, devs []model.Device, groups []model.Group) map[string][]string {
	have := unitKeys(devs, groups)
	out := map[string][]string{}
	for unit, keys := range saved {
		var l []string
		for _, k := range keys {
			if slices.Contains(have[unit], k) && !slices.Contains(l, k) {
				l = append(l, k)
			}
		}
		if len(l) > 0 {
			out[unit] = l
		}
	}
	return out
}

func (a *App) listOrder(ctx context.Context, devs []model.Device, groups []model.Group) map[string][]string {
	saved, err := a.readOrder(ctx)
	if err != nil {
		a.log.Warn("devices: read the order", "err", err)
		return nil
	}
	return currentOrder(saved, devs, groups)
}

func (a *App) devicesOrderSet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.DevicesOrderSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.UnitID == "" || len(p.Keys) > maxOrderKeys {
		return nil, invalid("Invalid parameters")
	}
	devs, err := a.d.Store.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	groups := a.listGroups(ctx, devs)
	have := unitKeys(devs, groups)[p.UnitID]
	if len(have) == 0 {
		return nil, rpc.NewError(rpc.CodeNotFound, "Device not found")
	}
	for _, k := range p.Keys {
		if !slices.Contains(have, k) {
			return nil, invalid("Invalid parameters")
		}
	}
	a.orderMu.Lock()
	defer a.orderMu.Unlock()
	saved, err := a.readOrder(ctx)
	if err != nil {
		return nil, err
	}
	saved = currentOrder(saved, devs, groups) // units that are gone leave with the write
	if slices.Equal(saved[p.UnitID], p.Keys) {
		return struct{}{}, nil
	}
	delete(saved, p.UnitID)
	if len(p.Keys) > 0 {
		saved[p.UnitID] = p.Keys
	}
	b, err := json.Marshal(currentOrder(saved, devs, groups))
	if err != nil {
		return nil, err
	}
	if err := a.d.Store.SetSetting(ctx, settingDevicesOrder, string(b)); err != nil {
		return nil, err
	}
	a.notify(rpc.NotifyDevicesChanged, nil)
	return struct{}{}, nil
}

// isOrderSetting: devices.* settings are written only through their methods.
func isOrderSetting(key string) bool { return strings.HasPrefix(key, "devices.") }
