package dahua

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
)

var _ drivers.StateReader = Driver{}

// ChannelStates implements drivers.StateReader: the connection of the network
// cameras, and the inputs the recorder reports video loss on now (the only
// sign of a cut coax cable). [CẦN KIỂM CHỨNG]
func (Driver) ChannelStates(ctx context.Context, t drivers.Target) (drivers.ChannelStates, error) {
	c := httpauth.Client(t) // one client, so the second request signs in with the first one's challenge
	out := drivers.ChannelStates{Known: map[int]drivers.ChannelState{}}
	states, err := getKV(ctx, c, t, "/cgi-bin/LogicDeviceManager.cgi?action=getCameraState&uniqueChannels[0]=-1")
	if err != nil && !errors.Is(err, drivers.ErrUnsupported) {
		return out, err
	}
	for k, v := range states {
		i, field, ok := indexed(k, "states[")
		if !ok || field != "connectionState" {
			continue
		}
		// Without its channel a state may be of any input: better none than
		// the wrong camera.
		n, cerr := strconv.Atoi(states["states["+strconv.Itoa(i)+"].channel"])
		if cerr != nil || n < 0 {
			continue
		}
		switch strings.ToLower(v) {
		case "connected":
			out.Known[n+1] = drivers.StateUp
		case "emptychannel", "disable":
			out.Known[n+1] = drivers.StateUnused
		default: // Unconnect, Connecting
			out.Known[n+1] = drivers.StateDown
		}
	}

	r, lerr := httpauth.Get(ctx, c, httpauth.BaseURL(t, 80)+"/cgi-bin/eventManager.cgi?action=getEventIndexes&code=VideoLoss")
	if lerr != nil {
		return out, lerr
	}
	if r.Status != http.StatusUnauthorized && strings.Contains(strings.ToLower(string(r.Body)), "no events") {
		out.Others = drivers.StateUp // an "Error" that means: none now
		return out, nil
	}
	if lerr = check(r); lerr != nil {
		if err == nil && !errors.Is(lerr, drivers.ErrUnreachable) {
			return out, nil // the login works; this question is not for it
		}
		return out, lerr
	}
	for k, v := range parseKV(r.Body) {
		if !strings.HasPrefix(k, "channels[") {
			continue
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			continue
		}
		out.Others = drivers.StateUp
		if out.Known[n+1] != drivers.StateUnused {
			out.Known[n+1] = drivers.StateDown
		}
	}
	return out, nil
}
