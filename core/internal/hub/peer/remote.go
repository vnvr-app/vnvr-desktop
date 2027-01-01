package peer

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"time"

	"github.com/pion/webrtc/v4"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/acl"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/dc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/recorder"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
)

// Congestion thresholds of a media channel's send buffer.
const (
	mediaHigh = 2 << 20
	mediaLow  = 512 << 10
)

var (
	errForbidden = rpc.NewError(rpc.CodeForbidden, "Not allowed")
	errNotFound  = rpc.NewError(rpc.CodeNotFound, "Channel not found")
)

func (m *Manager) dataChannel(s *session, d *webrtc.DataChannel) {
	label := d.Label()
	d.OnOpen(func() {
		raw, err := d.Detach()
		if err != nil {
			return
		}
		switch {
		case label == proto.ChannelRPC:
			go m.serveRPC(s, dc.NewStream(d, raw))
		default:
			if id, ok := proto.MediaTrack(label); ok {
				go m.serveMedia(s, d, raw, id)
				return
			}
			raw.Close()
		}
	})
}

func (s *session) grantNow(m *Manager) acl.Grant {
	m.mu.Lock()
	defer m.mu.Unlock()
	return s.grant
}

func (m *Manager) serveRPC(s *session, conn *dc.Stream) {
	m.mu.Lock()
	if s.rpcSess != nil || s.closed {
		m.mu.Unlock()
		conn.Close()
		return
	}
	m.mu.Unlock()
	base := m.o.RPC.Handler
	call := func(method string, ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
		h := base(method)
		if h == nil {
			return nil, rpc.NewError(rpc.CodeMethodNotFound, "Method not found")
		}
		return h(ctx, x, raw)
	}
	// opened runs live.open or playback.open. Over a TURN cap with the video
	// going through TURN, it asks for the sub stream instead of the main one
	// (falling back to what was asked if the channel has no sub stream) and
	// says so in the result, so the viewer can show "standard quality".
	opened := func(method string) rpc.Handler {
		return func(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
			var res any
			err := errNotLimited
			quality := ""
			if s.standard(m) {
				if sub, ok := toSub(raw); ok {
					if res, err = call(method, ctx, x, sub); err == nil {
						quality = proto.QualityStandard
					}
				}
			}
			if err != nil {
				if res, err = call(method, ctx, x, raw); err != nil {
					return nil, err
				}
			}
			var r rpc.LiveOpenResult
			if err := recode(res, &r); err != nil {
				return nil, err
			}
			m.o.OnSessions()
			// No URL: the media goes over a media:<trackId> channel.
			out := map[string]string{"trackId": r.TrackID, "codec": r.Codec}
			if quality != "" {
				out["quality"] = quality
			}
			return out, nil
		}
	}
	// ownJob runs a scan method only on a scan this session started; another
	// client's scan answers as if it did not exist.
	ownJob := func(method string) rpc.Handler {
		return func(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
			var p rpc.AIScanJobParams
			if err := rpc.DecodeParams(raw, &p); err != nil {
				return nil, err
			}
			m.mu.Lock()
			own := s.aiJobs[p.JobID]
			m.mu.Unlock()
			if !own {
				return nil, rpc.NewError(rpc.CodeNotFound, "Not found")
			}
			return call(method, ctx, x, raw)
		}
	}
	// ownViolation runs a violation method only on a violation of a
	// granted channel; another answers as if it did not exist.
	ownViolation := func(method string) rpc.Handler {
		return func(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
			var p rpc.AIViolationsPictureParams // {id}, like review's
			if err := rpc.DecodeParams(raw, &p); err != nil {
				return nil, err
			}
			if m.o.ViolationChannel == nil {
				return nil, errForbidden
			}
			dev, ch, ok := m.o.ViolationChannel(ctx, p.ID)
			if !ok || !s.grantNow(m).Channel(dev, ch) {
				return nil, rpc.NewError(rpc.CodeNotFound, "Violation not found")
			}
			return call(method, ctx, x, raw)
		}
	}
	// device answers devices.add and devices.update like devices.list shows
	// the device.
	device := func(method string) rpc.Handler {
		return func(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
			res, err := call(method, ctx, x, raw)
			if err != nil {
				return nil, err
			}
			var r rpc.DeviceResult
			if err := recode(res, &r); err != nil {
				return nil, err
			}
			devs := s.grantNow(m).Devices([]model.Device{r.Device})
			if len(devs) != 1 {
				return nil, errForbidden
			}
			return rpc.DeviceResult{Device: devs[0]}, nil
		}
	}
	handlers := map[string]rpc.Handler{
		"devices.list": func(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
			res, err := call("devices.list", ctx, x, raw)
			if err != nil {
				return nil, err
			}
			var r rpc.DevicesListResult
			if err := recode(res, &r); err != nil {
				return nil, err
			}
			g := s.grantNow(m)
			devs := g.Devices(r.Devices)
			return rpc.DevicesListResult{Devices: devs, Groups: g.Groups(r.Groups, devs), Order: g.Order(r.Order, devs)}, nil
		},
		rpc.MethodDevicesAdd: device(rpc.MethodDevicesAdd),
		"devices.update":     device("devices.update"),
		"live.open":          opened("live.open"),
		"playback.open":      opened("playback.open"),
		"live.close": func(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
			res, err := call("live.close", ctx, x, raw)
			m.o.OnSessions()
			return res, err
		},
		"events.list": func(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
			res, err := call("events.list", ctx, x, raw)
			if err != nil {
				return nil, err
			}
			var r rpc.EventsListResult
			if err := recode(res, &r); err != nil {
				return nil, err
			}
			g := s.grantNow(m)
			out := make([]model.Event, 0, len(r.Events))
			for _, e := range r.Events {
				if g.Event(e.DeviceID, e.Channel) {
					e.People = nil // names stay on the Hub
					out = append(out, e)
				}
			}
			return rpc.EventsListResult{Events: out}, nil
		},
		"events.snapshot": func(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
			var p rpc.EventsSnapshotParams
			if err := rpc.DecodeParams(raw, &p); err != nil {
				return nil, err
			}
			e, err := m.o.Store.GetEvent(ctx, p.ID)
			if err != nil || !s.grantNow(m).Event(e.DeviceID, e.Channel) {
				return nil, rpc.NewError(rpc.CodeNotFound, "No picture for this event")
			}
			return call("events.snapshot", ctx, x, raw)
		},
		// AI search (hub-remote-ai). ai.live.* run as they are: a watch is
		// tied to the connection that started it and ends with it.
		rpc.MethodAIStatus: func(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
			res, err := call(rpc.MethodAIStatus, ctx, x, raw)
			if err != nil {
				return nil, err
			}
			// Only whether the AI can run: detectors, plugins and per-camera
			// settings stay on the Hub.
			var st struct {
				State string `json:"state"`
			}
			if err := recode(res, &st); err != nil {
				return nil, err
			}
			return st, nil
		},
		rpc.MethodAISearch: func(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
			res, err := call(rpc.MethodAISearch, ctx, x, raw)
			if err != nil {
				return nil, err
			}
			var r struct {
				Results []struct {
					ID int64 `json:"id"`
				} `json:"results"`
				JobID string `json:"jobId"`
			}
			if err := recode(res, &r); err != nil {
				return nil, err
			}
			m.mu.Lock()
			if r.JobID != "" {
				s.aiJob(r.JobID)
			}
			for _, a := range r.Results {
				s.aiSaw(a.ID)
			}
			m.mu.Unlock()
			return res, nil
		},
		rpc.MethodAIScanStatus: ownJob(rpc.MethodAIScanStatus),
		rpc.MethodAIScanCancel: ownJob(rpc.MethodAIScanCancel),
		rpc.MethodAIScanNotify: ownJob(rpc.MethodAIScanNotify),
		rpc.MethodAIAppearancePicture: func(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
			var p rpc.AIAppearanceParams
			if err := rpc.DecodeParams(raw, &p); err != nil {
				return nil, err
			}
			m.mu.Lock()
			seen := s.aiSeen[p.ID]
			m.mu.Unlock()
			if !seen {
				return nil, rpc.NewError(rpc.CodeNotFound, "No picture for this result")
			}
			return call(rpc.MethodAIAppearancePicture, ctx, x, raw)
		},
		// Violations: a list is cut to the client's channels (the Guard
		// checked any it named); review and picture check the violation's.
		rpc.MethodAIViolationsList: func(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
			res, err := call(rpc.MethodAIViolationsList, ctx, x, raw)
			if err != nil {
				return nil, err
			}
			var r rpc.AIViolationsListResult
			if err := recode(res, &r); err != nil {
				return nil, err
			}
			g := s.grantNow(m)
			out := r.Violations[:0:0]
			for _, v := range r.Violations {
				if g.Channel(v.DeviceID, v.Channel) {
					out = append(out, v)
				}
			}
			if len(out) != len(r.Violations) {
				r.Unreviewed = -1 // counted over channels the client cannot see
			}
			r.Violations = out
			return r, nil
		},
		rpc.MethodAIViolationsReview:  ownViolation(rpc.MethodAIViolationsReview),
		rpc.MethodAIViolationsPicture: ownViolation(rpc.MethodAIViolationsPicture),
		proto.MethodEventsSubscribe: func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
			m.mu.Lock()
			s.subscribed = true
			m.mu.Unlock()
			return struct{}{}, nil
		},
		proto.MethodAccessList: func(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
			if m.o.Admin == nil {
				return nil, errForbidden
			}
			return m.o.Admin.AccessList(ctx, s.clientID)
		},
		proto.MethodAccessRevoke: func(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
			var p proto.AccessRevoke
			if err := rpc.DecodeParams(raw, &p); err != nil {
				return nil, err
			}
			if m.o.Admin == nil {
				return nil, errForbidden
			}
			if err := m.o.Admin.AccessRevoke(ctx, s.actor(), p.ID); err != nil {
				return nil, err
			}
			return struct{}{}, nil
		},
		proto.MethodEventsUnsubscribe: func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
			m.mu.Lock()
			s.subscribed = false
			m.mu.Unlock()
			return struct{}{}, nil
		},
	}
	opts := rpc.ConnOptions{
		Hello: func(raw json.RawMessage) (any, error) {
			var h proto.Hello
			if err := rpc.DecodeParams(raw, &h); err != nil {
				return nil, err
			}
			if h.Proto != proto.Version {
				return nil, rpc.NewError(rpc.CodeInvalid, "Unsupported protocol version")
			}
			g := s.grantNow(m)
			perms := g.Perms()
			m.mu.Lock()
			key := m.key
			m.mu.Unlock()
			if key == nil { // stopped meanwhile
				return nil, errForbidden
			}
			var addrs []string
			if m.o.DirectAddrs != nil {
				addrs = m.o.DirectAddrs()
			}
			return proto.HelloResult{Proto: proto.Version, HubID: proto.ID(key.Public().(ed25519.PublicKey)), HubName: m.o.HubName(),
				Version: m.o.Version, ClientID: s.clientID, Role: g.Role, Channels: g.Channels, Perms: perms, Direct: addrs,
				Caps: []string{proto.CapMSE, proto.CapAISearch, proto.CapAIStats, proto.CapAIViolations, proto.CapAIObjects, proto.CapPhoneCamera, proto.CapComputerRecordings}}, nil
		},
		Guard: func(method string, params json.RawMessage) error {
			err := s.grantNow(m).Check(method, params)
			switch {
			case errors.Is(err, acl.ErrForbidden):
				return errForbidden
			case errors.Is(err, acl.ErrNotFound):
				return errNotFound
			}
			return err
		},
		Handlers: handlers,
		Filter: func(method string, params any) (any, bool) {
			switch method {
			case rpc.NotifyDevicesChanged:
				return params, true
			case rpc.NotifyEventsNew:
				m.mu.Lock()
				sub, g := s.subscribed, s.grant
				m.mu.Unlock()
				if !sub {
					return nil, false
				}
				var n rpc.EventNotice
				if recode(params, &n) != nil {
					return nil, false
				}
				n.Event.People = nil // names stay on the Hub
				return n, g.Event(n.Event.DeviceID, n.Event.Channel)
			case rpc.NotifyAIResult, rpc.NotifyAIScanProgress:
				// Only the scans this session started; their results become
				// pictures it may fetch.
				var n struct {
					JobID      string `json:"jobId"`
					Appearance *struct {
						ID int64 `json:"id"`
					} `json:"appearance"`
				}
				if recode(params, &n) != nil {
					return nil, false
				}
				m.mu.Lock()
				defer m.mu.Unlock()
				if !s.aiJobs[n.JobID] {
					return nil, false
				}
				if n.Appearance != nil {
					s.aiSaw(n.Appearance.ID)
				}
				return params, true
			}
			return nil, false
		},
	}
	m.o.RPC.ServeConn(conn, opts, func(x *rpc.Session) {
		x.SetActor(s.actor())
		m.mu.Lock()
		s.rpcSess = x
		m.mu.Unlock()
	})
	// The rpc channel is the session: when it ends, so does the session.
	m.closeSession(s, proto.ReasonClosed)
}

var errNotLimited = errors.New("not limited")

// toSub rewrites open params that ask for the main stream to ask for the sub
// stream; ok is false when they ask for something else.
func toSub(raw json.RawMessage) (json.RawMessage, bool) {
	var p map[string]json.RawMessage
	if json.Unmarshal(raw, &p) != nil {
		return nil, false
	}
	// What this computer recorded has one quality: there is no lighter one to
	// ask for, and it must not be shown as "standard quality".
	var source string
	if json.Unmarshal(p["source"], &source); source == rpc.SourceComputer {
		return nil, false
	}
	var kind model.StreamKind
	if json.Unmarshal(p["stream"], &kind) != nil || kind != model.StreamMain {
		return nil, false
	}
	p["stream"], _ = json.Marshal(model.StreamSub)
	b, err := json.Marshal(p)
	return b, err == nil
}

// recode converts a handler result (a value or pointer) to T through JSON.
func recode(in any, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func (m *Manager) serveMedia(s *session, d *webrtc.DataChannel, raw interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	Close() error
}, trackID string) {
	defer raw.Close()
	fail := func(msg string) {
		_, _ = raw.Write(append([]byte{proto.MediaErrByte}, msg...))
		time.Sleep(50 * time.Millisecond)
	}
	m.mu.Lock()
	rs := s.rpcSess
	m.mu.Unlock()
	if rs == nil || m.o.Tracks == nil {
		fail("Track not found")
		return
	}
	tr, ok := m.o.Tracks.Track(trackID)
	if !ok || tr.Session != rs.ID || !s.grantNow(m).Channel(tr.DeviceID, tr.Channel) {
		fail("Track not found")
		return
	}
	if m.o.Media == nil && tr.Open == nil {
		fail(errNoMedia.Error())
		return
	}
	// The client's only message: the codecs its player supports.
	first := make(chan []byte, 1)
	go func() {
		buf := make([]byte, dc.ReadBuf)
		n, err := raw.Read(buf)
		if err != nil {
			close(first)
			return
		}
		first <- buf[:n]
		// Keep reading so a close from the client is noticed.
		for {
			if _, err := raw.Read(buf); err != nil {
				return
			}
		}
	}()
	var open proto.MediaOpen
	select {
	case b, ok := <-first:
		if !ok || len(b) < 1 || b[0] != proto.MediaOpenByte || json.Unmarshal(b[1:], &open) != nil {
			fail("Bad request")
			return
		}
	case <-time.After(10 * time.Second):
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d.OnClose(cancel)
	start := tr.Open
	if start == nil {
		start = func(ctx context.Context, codecs string) (stream.MSEStream, error) {
			return m.o.Media.MSE(ctx, tr.Stream, codecs)
		}
	}
	mse, err := start(ctx, open.Codecs)
	if err != nil {
		m.log.Info("remote media not started", "track", trackID, "err", err)
		fail("Camera not reachable")
		return
	}
	defer mse.Close()
	if _, err := raw.Write(append([]byte{proto.MediaMimeByte}, mse.Mime()...)); err != nil {
		return
	}
	var video uint32
	init := true
	var gate gopGate
	for {
		frag, err := mse.Next(ctx)
		if err != nil {
			if ctx.Err() == nil {
				fail("Stream ended")
			}
			return
		}
		if _, ok := m.o.Tracks.Track(trackID); !ok {
			return // live.close or the session ended
		}
		if init {
			video = recorder.VideoTrackID(frag)
			init = false
		} else if !gate.pass(recorder.FragmentKeyframe(frag, video), d.BufferedAmount()) {
			continue
		}
		if err := dc.WriteFragment(raw, frag); err != nil {
			return
		}
	}
}

// gopGate drops whole GOPs while a media channel is backed up: once the send
// buffer passes mediaHigh it drops fragments until a keyframe arrives with
// the buffer under mediaLow, so the client never gets half a GOP after a gap.
type gopGate struct{ dropping bool }

func (g *gopGate) pass(keyframe bool, buffered uint64) bool {
	switch {
	case g.dropping && keyframe && buffered < mediaLow:
		g.dropping = false
	case !g.dropping && buffered > mediaHigh:
		g.dropping = true
	}
	return !g.dropping
}

// Most scans and results one session remembers; past that it starts over
// (a client that searches all day loses its earlier scans and their
// pictures, and can only ever lose access, never gain it).
const (
	maxAIJobs = 64
	maxAISeen = 20000
)

// aiJob records a scan this session started. m.mu held.
func (s *session) aiJob(id string) {
	if s.aiJobs == nil || len(s.aiJobs) >= maxAIJobs {
		s.aiJobs = map[string]bool{}
	}
	s.aiJobs[id] = true
}

// aiSaw records a result this session was sent. m.mu held.
func (s *session) aiSaw(id int64) {
	if s.aiSeen == nil || len(s.aiSeen) >= maxAISeen {
		s.aiSeen = map[int64]bool{}
	}
	s.aiSeen[id] = true
}
