package stream

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/coder/websocket"
)

// serveSource speaks go2rtc's MSE WebSocket protocol for a track served by
// an MSEOpener: the webview sends {"type":"mse","value":codecs}, gets
// {"type":"mse","value":mime} and then binary fMP4.
func (g *HTTPGateway) serveSource(w http.ResponseWriter, r *http.Request, t *track) {
	// The guard has checked Host and Origin already.
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(t.ctx, cancel)
	defer stop()

	var codecs string
	for codecs == "" {
		typ, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		var msg struct{ Type, Value string }
		if typ == websocket.MessageText && json.Unmarshal(b, &msg) == nil && msg.Type == "mse" {
			codecs = msg.Value
			if codecs == "" {
				codecs = "avc1.640029,hvc1.1.6.L153.B0,mp4a.40.2"
			}
		}
	}
	// Keep reading so a closed socket ends the stream.
	go func() {
		for {
			if _, _, err := ws.Read(ctx); err != nil {
				cancel()
				return
			}
		}
	}()
	src, err := t.src(ctx, codecs)
	if err != nil {
		b, _ := json.Marshal(map[string]string{"type": "error", "value": err.Error()})
		_ = ws.Write(ctx, websocket.MessageText, b)
		ws.Close(websocket.StatusNormalClosure, "")
		return
	}
	defer src.Close()
	b, _ := json.Marshal(map[string]string{"type": "mse", "value": src.Mime()})
	if err := ws.Write(ctx, websocket.MessageText, b); err != nil {
		return
	}
	for {
		frag, err := src.Next(ctx)
		if err != nil {
			ws.Close(websocket.StatusNormalClosure, "")
			return
		}
		if err := ws.Write(ctx, websocket.MessageBinary, frag); err != nil {
			return
		}
	}
}
