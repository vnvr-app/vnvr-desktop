package dahua

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/talk"
)

// Behind a tunnel the channels cannot be counted over RTSP: each question
// takes seconds. When CGI is off there, or is sent on to an HTTPS that does
// not answer, the same tables are read over the device's own port.
// All calls answered on a DHI-NVR2108HS-4KS2 through P2P (2027-01-01); one that
// another firmware refuses counts as a CGI call the device does not have.

// asker answers a CGI query with its key=value lines.
type asker func(ctx context.Context, pathQuery string) (map[string]string, error)

// hasOwnPort: the device is behind a tunnel that carries its own port.
func hasOwnPort(t drivers.Target) bool { return t.RTSPPort > 0 && t.DahuaPort > 0 }

// ownPortChannels is channels over the device's own port.
func ownPortChannels(ctx context.Context, t drivers.Target) ([]model.Channel, error) {
	r, _, err := openOwnPort(ctx, t)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out, err := channels(ctx, rpcAsker(r))
	if err != nil {
		return nil, err
	}
	for _, c := range out {
		if c.Main.Codec != "" {
			return out, nil
		}
	}
	return nil, fmt.Errorf("%w: no channel with video", drivers.ErrUnsupported)
}

// ownPortInfo fills in what the device says about itself, as far as it does.
func ownPortInfo(ctx context.Context, t drivers.Target, info *model.DeviceInfo) {
	r, err := dialOwnPort(ctx, t)
	if err != nil {
		return
	}
	defer r.Close()
	ask := rpcAsker(r)
	if kv, err := ask(ctx, "/cgi-bin/magicBox.cgi?action=getSystemInfo"); err == nil {
		info.Serial, info.Model = kv["serialNumber"], kv["deviceType"]
	}
	if kv, err := ask(ctx, "/cgi-bin/magicBox.cgi?action=getDeviceType"); err == nil && kv["type"] != "" {
		info.Model = kv["type"]
	}
	if kv, err := ask(ctx, "/cgi-bin/magicBox.cgi?action=getSoftwareVersion"); err == nil {
		info.Firmware = kv["version.Version"]
	}
}

// rpcAsker answers the queries of channels over r.
func rpcAsker(r *talk.DahuaRPC) asker {
	return func(ctx context.Context, pathQuery string) (map[string]string, error) {
		u, err := url.Parse(pathQuery)
		if err != nil {
			return nil, err
		}
		q := u.Query()
		name := q.Get("name")
		call := func(method string, object int64, params any) (json.RawMessage, error) {
			res, err := r.Call(ctx, method, object, params)
			var refused *talk.DahuaRPCError
			if errors.As(err, &refused) {
				return nil, fmt.Errorf("%w: %w", drivers.ErrUnsupported, err)
			}
			if err != nil {
				return nil, fmt.Errorf("%w: %w", drivers.ErrUnreachable, err)
			}
			if len(res.Params) == 0 || string(res.Params) == "null" {
				return res.Result, nil // the object of a factory call
			}
			return res.Params, nil
		}
		switch q.Get("action") {
		case "getConfig":
			p, err := call("configManager.getConfig", 0, map[string]any{"name": name})
			return part(p, "table", "table."+name, err)
		case "getProductDefinition":
			p, err := call("magicBox.getProductDefinition", 0, map[string]any{"name": name})
			return part(p, "definition", "table."+name, err)
		case "getSystemInfo", "getDeviceType", "getSoftwareVersion":
			p, err := call("magicBox."+q.Get("action"), 0, nil)
			return part(p, "", "", err)
		case "getCameraState":
			p, err := call("LogicDeviceManager.factory.instance", 0, nil)
			if err != nil {
				return nil, err
			}
			obj, err := strconv.ParseInt(string(p), 10, 64)
			if err != nil {
				return nil, fmt.Errorf("%w: no object", drivers.ErrUnsupported)
			}
			p, err = call("LogicDeviceManager.getCameraState", obj, map[string]any{"uniqueChannels": []int{-1}})
			return part(p, "states", "states", err)
		case "getCurrentProtocolCaps":
			n, _ := strconv.Atoi(q.Get("channel"))
			_, caps, err := ownPortCaps(ctx, r, n)
			if err != nil {
				// The list is still good without it.
				return nil, fmt.Errorf("%w: %w", drivers.ErrUnsupported, err)
			}
			return caps, nil
		}
		return nil, drivers.ErrUnsupported
	}
}

// part flattens the member of a JSON answer ("" for all of it) to the keys CGI
// gives: {"table":[{"Name":"Lobby"}]} is table.X[0].Name=Lobby.
func part(raw json.RawMessage, member, prefix string, err error) (map[string]string, error) {
	if err != nil {
		return nil, err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, fmt.Errorf("%w: unreadable answer", drivers.ErrUnsupported)
	}
	if member != "" {
		m, _ := v.(map[string]any)
		v = m[member]
	}
	out := map[string]string{}
	flatten(out, prefix, v)
	return out, nil
}

func flatten(out map[string]string, key string, v any) {
	switch v := v.(type) {
	case map[string]any:
		for k, e := range v {
			if key != "" {
				k = key + "." + k
			}
			flatten(out, k, e)
		}
	case []any:
		for i, e := range v {
			flatten(out, key+"["+strconv.Itoa(i)+"]", e)
		}
	case nil:
	default:
		out[key] = fmt.Sprint(v)
	}
}
