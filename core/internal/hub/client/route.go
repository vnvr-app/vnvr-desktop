package client

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/session"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
)

var (
	errUnsupported = rpc.NewError(rpc.CodeUnsupported, "Not supported by this device")
	errOffline     = rpc.NewError(rpc.CodeUnreachable, "The Hub is not connected")
	errNoTrack     = rpc.NewError(rpc.CodeNotFound, "Track not found")
)

// Methods forwarded to the Hub for r- devices; other methods naming an r-
// device are refused with 1104.
var forwarded = map[string]bool{
	"live.open": true, "playback.open": true, "snapshot.get": true,
	"recordings.search": true, "ptz.move": true, "ptz.stop": true, "ptz.preset.goto": true,
	"events.list": true,
}

// target is what routing looks at in any params.
type target struct {
	DeviceID string `json:"deviceId"`
	TrackID  string `json:"trackId"`
	ID       int64  `json:"id"`
}

// wrap installs routing in front of the local handlers.
func (c *Client) wrap() {
	if c.o.RPC == nil {
		return
	}
	for _, m := range c.o.RPC.Methods() {
		switch {
		case m == "hello", strings.HasPrefix(m, "hub."), strings.HasPrefix(m, "settings."), strings.HasPrefix(m, "notify."), strings.HasPrefix(m, "alerts."),
			m == "discovery.scan", m == "devices.add":
			continue
		}
		method := m
		c.o.RPC.Wrap(method, func(next rpc.Handler) rpc.Handler {
			return func(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
				return c.route(ctx, x, method, raw, next)
			}
		})
	}
}

func (c *Client) route(ctx context.Context, x *rpc.Session, method string, raw json.RawMessage, next rpc.Handler) (any, error) {
	switch method {
	case "devices.list":
		return c.devicesList(ctx, x, raw, next)
	case "events.snapshot":
		var t target
		_ = json.Unmarshal(raw, &t)
		if t.ID < 0 {
			return c.eventSnapshot(ctx, t.ID)
		}
		return next(ctx, x, raw)
	case "live.close":
		var t target
		_ = json.Unmarshal(raw, &t)
		if c.remoteTrack(t.TrackID) {
			return c.liveClose(ctx, x, t.TrackID)
		}
		return next(ctx, x, raw)
	case "events.list":
		var t target
		_ = json.Unmarshal(raw, &t)
		if t.DeviceID == "" {
			return c.eventsMerged(ctx, x, raw, next)
		}
	}
	if len(raw) == 0 || raw[0] != '{' {
		return next(ctx, x, raw)
	}
	var t target
	_ = json.Unmarshal(raw, &t)
	if t.TrackID != "" && c.remoteTrack(t.TrackID) {
		return nil, errUnsupported // clip.start of a remote track: not in v0.3
	}
	// image.save only writes the picture the webview took to this computer.
	if !isRemote(t.DeviceID) || method == "image.save" {
		return next(ctx, x, raw)
	}
	if !forwarded[method] {
		return nil, errUnsupported
	}
	s := c.session()
	if s == nil {
		return nil, errOffline
	}
	params := map[string]any{}
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, rpc.NewError(rpc.CodeInvalid, "Invalid parameters")
	}
	params["deviceId"] = strings.TrimPrefix(t.DeviceID, Prefix)
	switch method {
	case "live.open", "playback.open":
		return c.open(ctx, x, s, method, params)
	case "events.list":
		var r rpc.EventsListResult
		if err := c.call(ctx, s, method, params, &r); err != nil {
			return nil, err
		}
		for i := range r.Events {
			c.localEvent(&r.Events[i])
		}
		return r, nil
	}
	var out json.RawMessage
	if err := c.call(ctx, s, method, params, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) session() *session.Session {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sess
}

// call forwards a call; the Hub's RPC errors pass through unchanged.
func (c *Client) call(ctx context.Context, s *session.Session, method string, params, out any) error {
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err := s.RPC.Call(cctx, method, params, out)
	if err == nil {
		return nil
	}
	var re *rpc.Error
	if errors.As(err, &re) {
		return re
	}
	return errOffline
}

func (c *Client) remoteTrack(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.tracks[id] != nil
}

func (c *Client) devicesList(ctx context.Context, x *rpc.Session, raw json.RawMessage, next rpc.Handler) (any, error) {
	res, err := next(ctx, x, raw)
	if err != nil {
		return nil, err
	}
	var r rpc.DevicesListResult
	if err := recode(res, &r); err != nil {
		return nil, err
	}
	c.mu.Lock()
	online := c.sess != nil
	for _, d := range c.devices {
		d.GroupID = "" // the Hub's camera groups are not shown here
		if !online {   // keep showing them, offline, while reconnecting
			chs := make([]model.Channel, len(d.Channels))
			copy(chs, d.Channels)
			for i := range chs {
				chs[i].Online = false
			}
			d.Channels = chs
		}
		r.Devices = append(r.Devices, d)
	}
	c.mu.Unlock()
	return r, nil
}

func (c *Client) eventsMerged(ctx context.Context, x *rpc.Session, raw json.RawMessage, next rpc.Handler) (any, error) {
	res, err := next(ctx, x, raw)
	if err != nil {
		return nil, err
	}
	var r rpc.EventsListResult
	if err := recode(res, &r); err != nil {
		return nil, err
	}
	s := c.session()
	if s == nil {
		return r, nil
	}
	var p rpc.EventsListParams
	_ = json.Unmarshal(raw, &p)
	var rr rpc.EventsListResult
	if err := c.call(ctx, s, "events.list", json.RawMessage(raw), &rr); err != nil {
		return r, nil // local events still show when the Hub cannot answer
	}
	for i := range rr.Events {
		c.localEvent(&rr.Events[i])
	}
	r.Events = append(r.Events, rr.Events...)
	sort.SliceStable(r.Events, func(i, j int) bool { return r.Events[i].Start.After(r.Events[j].Start) })
	limit := p.Limit
	if limit <= 0 {
		limit = 200
	}
	if len(r.Events) > limit {
		r.Events = r.Events[:limit]
	}
	return r, nil
}

func (c *Client) eventSnapshot(ctx context.Context, id int64) (any, error) {
	c.evMu.Lock()
	rid, ok := c.evLocal[id]
	c.evMu.Unlock()
	s := c.session()
	if !ok {
		return nil, rpc.NewError(rpc.CodeNotFound, "No picture for this event")
	}
	if s == nil {
		return nil, errOffline
	}
	var out json.RawMessage
	if err := c.call(ctx, s, "events.snapshot", rpc.EventsSnapshotParams{ID: rid}, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// open opens a track on the Hub and gives the UI a local gateway ticket whose
// WebSocket plays the track's media channel.
func (c *Client) open(ctx context.Context, x *rpc.Session, s *session.Session, method string, params map[string]any) (any, error) {
	if c.o.Gateway == nil {
		return nil, errUnsupported
	}
	// Converting is done here: the Hub, maybe an older one, is not asked.
	asked, _ := params["transcode"].(bool)
	delete(params, "transcode")
	convert := asked && c.o.Transcoder.Available()
	var r struct {
		TrackID string `json:"trackId"`
		Codec   string `json:"codec"`
		Quality string `json:"quality"`
	}
	if err := c.call(ctx, s, method, params, &r); err != nil {
		return nil, err
	}
	remote := r.TrackID
	media := func(ctx context.Context, codecs string) (stream.MSEStream, error) {
		m, err := s.OpenMedia(ctx, remote, codecs)
		if err != nil {
			return nil, err
		}
		return mediaStream{m}, nil
	}
	play := media
	if convert {
		play = func(ctx context.Context, _ string) (stream.MSEStream, error) {
			return c.o.Transcoder.Open(ctx, media)
		}
	}
	t, err := c.o.Gateway.IssueSource(play, c.o.TicketTTL)
	if err != nil {
		_ = s.RPC.Call(context.Background(), "live.close", rpc.LiveCloseParams{TrackID: remote}, nil)
		return nil, err
	}
	c.mu.Lock()
	c.tracks[t.TrackID] = &rtrack{local: t.TrackID, remote: remote, sess: s, ui: x}
	if !c.uiSess[x.ID] {
		c.uiSess[x.ID] = true
		id := x.ID
		x.OnClose(func() { c.closeUI(id) })
	}
	c.mu.Unlock()
	return rpc.LiveOpenResult{Ticket: t, Codec: r.Codec, Quality: r.Quality, Converted: convert}, nil
}

func (c *Client) liveClose(ctx context.Context, x *rpc.Session, local string) (any, error) {
	c.mu.Lock()
	t := c.tracks[local]
	if t == nil || t.ui.ID != x.ID {
		c.mu.Unlock()
		return nil, errNoTrack
	}
	delete(c.tracks, local)
	c.mu.Unlock()
	if c.o.Gateway != nil {
		c.o.Gateway.Close(local)
	}
	_ = c.call(ctx, t.sess, "live.close", rpc.LiveCloseParams{TrackID: t.remote}, nil)
	return struct{}{}, nil
}

// closeUI ends the remote tracks of a UI connection that closed.
func (c *Client) closeUI(id uint64) {
	c.mu.Lock()
	delete(c.uiSess, id)
	var list []*rtrack
	for k, t := range c.tracks {
		if t.ui.ID == id {
			list = append(list, t)
			delete(c.tracks, k)
		}
	}
	c.mu.Unlock()
	for _, t := range list {
		if c.o.Gateway != nil {
			c.o.Gateway.Close(t.local)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = t.sess.RPC.Call(ctx, "live.close", rpc.LiveCloseParams{TrackID: t.remote}, nil)
		cancel()
	}
}

// mediaStream adapts session.Media to stream.MSEStream.
type mediaStream struct{ m *session.Media }

func (s mediaStream) Mime() string { return s.m.Mime() }
func (s mediaStream) Next(ctx context.Context) ([]byte, error) {
	type res struct {
		b   []byte
		err error
	}
	ch := make(chan res, 1)
	go func() { b, err := s.m.Next(); ch <- res{b, err} }()
	select {
	case r := <-ch:
		return r.b, r.err
	case <-ctx.Done():
		s.m.Close()
		return nil, ctx.Err()
	}
}
func (s mediaStream) Close() { s.m.Close() }

// Call forwards one call to the Hub (access.* from the owner's UI).
func (c *Client) Call(ctx context.Context, method string, params, out any) error {
	s := c.session()
	if s == nil {
		return errOffline
	}
	return c.call(ctx, s, method, params, out)
}
