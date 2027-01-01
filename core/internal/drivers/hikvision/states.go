package hikvision

import (
	"context"
	"errors"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
)

var _ drivers.StateReader = Driver{}

// ChannelStates implements drivers.StateReader: the network cameras first,
// then the analog inputs. Hybrid recorders number both with the same ids; a
// network camera wins, as in Channels.
func (Driver) ChannelStates(ctx context.Context, t drivers.Target) (drivers.ChannelStates, error) {
	c := httpauth.Client(t) // one client, so the second request signs in with the first one's challenge
	out := drivers.ChannelStates{Known: map[int]drivers.ChannelState{}}
	var st proxyStatusList
	err := getXML(ctx, c, t, "/ISAPI/ContentMgmt/InputProxy/channels/status", &st)
	if err != nil && !errors.Is(err, drivers.ErrUnsupported) {
		return out, err
	}
	for _, s := range st.Status {
		out.Known[s.ID] = drivers.StateDown
		if isTrue(s.Online) || strings.EqualFold(s.Detect, "connect") {
			out.Known[s.ID] = drivers.StateUp
		}
	}
	var vi videoInputList
	if verr := getXML(ctx, c, t, "/ISAPI/System/Video/inputs/channels", &vi); verr != nil {
		if err == nil && !errors.Is(verr, drivers.ErrUnreachable) {
			return out, nil // the login works; this list is not for it
		}
		return out, verr
	}
	for _, in := range vi.Inputs {
		if _, ok := out.Known[in.ID]; ok {
			continue
		}
		switch {
		case in.Enabled != "" && !isTrue(in.Enabled):
			out.Known[in.ID] = drivers.StateUnused
		case noVideo(in.ResDesc):
			out.Known[in.ID] = drivers.StateDown
		default:
			out.Known[in.ID] = drivers.StateUp
		}
	}
	return out, nil
}
