package stream

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// MSE is one stream read with go2rtc's MSE protocol (/api/ws): the mime
// first, then the init segment and one fragment per message. Remote access
// forwards these messages to a client unchanged.
type MSE struct {
	ws   *websocket.Conn
	mime string
	// ctx ends when the stream is replaced (stall.go).
	ctx  context.Context
	done func()
}

// MSEStream is an open MSE stream (*MSE, or a fake in tests).
type MSEStream interface {
	Mime() string
	Next(ctx context.Context) ([]byte, error)
	Close()
}

// MSESource opens MSE streams; *Sidecar implements it.
type MSESource interface {
	MSE(ctx context.Context, name, codecs string) (MSEStream, error)
}

// Mime is the MSE mime type go2rtc chose for the codecs offered.
func (m *MSE) Mime() string { return m.mime }

// Next returns the next binary message.
func (m *MSE) Next(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(m.ctx, cancel)()
	for {
		typ, b, err := m.ws.Read(ctx)
		if err != nil {
			if errors.Is(context.Cause(m.ctx), ErrStalled) {
				err = ErrStalled
			}
			return nil, err
		}
		if typ == websocket.MessageBinary {
			return b, nil
		}
		var msg struct{ Type, Value string }
		if json.Unmarshal(b, &msg) == nil && msg.Type == "error" {
			return nil, fmt.Errorf("stream: media server: %s", firstLine([]byte(msg.Value)))
		}
	}
}

// Close ends the stream.
func (m *MSE) Close() {
	m.done()
	m.ws.CloseNow()
}

// MSE opens stream name on go2rtc offering codecs (comma separated, as a
// webview's MSE probe lists them).
func (s *Sidecar) MSE(ctx context.Context, name, codecs string) (MSEStream, error) {
	ep, err := s.Endpoint()
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(ep.APIURL)
	if err != nil {
		return nil, err
	}
	u.Scheme = strings.Replace(u.Scheme, "http", "ws", 1)
	u.Path = "/api/ws"
	u.RawQuery = url.Values{"src": {name}}.Encode()
	h := http.Header{}
	h.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(ep.Username+":"+ep.Password)))
	dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(dctx, u.String(), &websocket.DialOptions{HTTPHeader: h, HTTPClient: &http.Client{Transport: loopbackTransport()}})
	if err != nil {
		return nil, errors.New("stream: cannot reach the media server")
	}
	ws.SetReadLimit(64 << 20)
	req, _ := json.Marshal(map[string]string{"type": "mse", "value": codecs})
	if err := ws.Write(dctx, websocket.MessageText, req); err != nil {
		ws.CloseNow()
		return nil, err
	}
	// go2rtc answers with the mime once the source has produced its tracks.
	rctx, rcancel := context.WithTimeout(ctx, 15*time.Second)
	defer rcancel()
	for {
		typ, b, err := ws.Read(rctx)
		if err != nil {
			ws.CloseNow()
			return nil, errors.New("stream: no answer from the media server")
		}
		if typ != websocket.MessageText {
			continue
		}
		var msg struct{ Type, Value string }
		if json.Unmarshal(b, &msg) != nil {
			continue
		}
		switch msg.Type {
		case "mse":
			sctx, done := s.stall.reading(context.Background(), name)
			return &MSE{ws: ws, mime: msg.Value, ctx: sctx, done: done}, nil
		case "error":
			ws.CloseNow()
			return nil, fmt.Errorf("stream: media server: %s", firstLine([]byte(msg.Value)))
		}
	}
}
