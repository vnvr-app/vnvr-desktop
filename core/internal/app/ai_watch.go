package app

import (
	"context"
	"encoding/json"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func (a *App) aiWatch(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIWatchParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if err := a.aiChannel(ctx, p.DeviceID, p.Channel); err != nil {
		return nil, err
	}
	w, ok := a.ai.(interface{ Watch(string, int, bool) })
	if !ok {
		return nil, rpc.NewError(rpc.CodeUnsupported, "AI detection is not available for this computer")
	}
	w.Watch(p.DeviceID, p.Channel, p.On)
	return struct{}{}, nil
}

// LiveTracks sends what is in view on a watched camera (ai.Options.Tracks).
func (a *App) LiveTracks(deviceID string, channel int, msg proto.Message) {
	n := rpc.AITracks{DeviceID: deviceID, Channel: channel, Boxes: []rpc.AITrackBox{}}
	for _, b := range msg.Boxes {
		n.Boxes = append(n.Boxes, rpc.AITrackBox{ID: b.ID, Class: b.Class, Box: b.Box})
	}
	a.notify(rpc.NotifyAITracks, n)
}
