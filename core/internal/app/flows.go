package app

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/ask"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/rules"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
	"github.com/vnvr-app/vnvr-desktop/core/internal/flows"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notices"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
	"github.com/vnvr-app/vnvr-desktop/core/internal/pybox"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/speech"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// Settings of the scenarios: the list, and per scenario its last runs. Both
// are encrypted (store.Seal) and written only here.
const (
	flowsKey = "flows.list"
	// Set once the scenarios name who gets their messages.
	flowChatsKey = "flows.chats"
	flowRunsKey  = "flows.runs."
)

// flowHost keeps the scenarios and runs them.
type flowHost struct {
	a     *App
	eng   *flows.Engine
	say   *speech.Speaker
	calls *callServer
	py    *pybox.Box
	life  context.Context // of the service

	mu   sync.Mutex // the list, and runs as stored
	list []flows.Flow
	runs map[string][]flows.Run // newest first; loaded when first needed

	evMu   sync.Mutex
	events map[int64]time.Time // device events already told

	fails flowFails
}

// StartFlows loads the scenarios and runs them until stop is called.
func (a *App) StartFlows(ctx context.Context, say *speech.Speaker) (stop func()) {
	if say == nil {
		say = &speech.Speaker{}
	}
	if say.Account == nil {
		say.Account = a.speechAccount
	}
	h := &flowHost{a: a, say: say, py: a.d.Python, life: ctx, runs: map[string][]flows.Run{}, events: map[int64]time.Time{}}
	if v, err := a.d.Store.GetSetting(ctx, flowsKey); err == nil && v != "" {
		var l []flows.Flow
		err := json.Unmarshal([]byte(v), &l)
		if err == nil {
			a.nameFlowChats(ctx, l)
		}
		if err != nil {
			a.log.Warn("flows: saved scenarios unreadable", "err", err)
		}
		if err == nil && h.py != nil {
			blocks := map[string]*pybox.Repo{}
			for _, f := range l {
				for _, n := range f.Nodes {
					blocks[n.Cfg.Key] = n.Cfg.Repo
				}
			}
			h.py.Keep(blocks)
		}
		for _, f := range l {
			if err := f.Normalize(); err != nil { // of a newer version: kept, but off
				a.log.Warn("flows: scenario not understood", "flow", f.ID, "err", err)
				continue
			}
			h.list = append(h.list, f)
		}
	} else if err == nil || errors.Is(err, store.ErrNotFound) {
		a.nameFlowChats(ctx, nil)
	} else {
		a.log.Error("flows: saved scenarios cannot be read", "err", err)
	}
	if h.py == nil {
		h.py = &pybox.Box{}
	}
	h.eng = flows.New(flows.Options{Deps: flowDeps{h}, OnRun: h.ran, OnProgress: func(p flows.Progress) { a.notify(rpc.NotifyFlowsProgress, p) }, Logger: a.log, Paused: func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return ai.Paused(ctx, a.d.Store) || a.Away()
	}})
	h.eng.Set(h.list)
	h.eng.Start()
	h.calls = &callServer{h: h}
	h.listen(ctx)
	a.flows.Store(h)
	return func() { a.flows.Store(nil); h.calls.sync(false, 0); h.eng.Close() }
}

// nameFlowChats runs once. Up to 0.9 a block that named no chats sent to every
// one linked to its account; now it sends to nobody. Those saved before get the
// chats linked today written down, so they go on as they were.
func (a *App) nameFlowChats(ctx context.Context, l []flows.Flow) {
	if a.alerts == nil || !a.alerts.Loaded(ctx) {
		return // the accounts cannot be read now: at the next start
	}
	if v, err := a.d.Store.GetSetting(ctx, flowChatsKey); v != "" || err != nil && !errors.Is(err, store.ErrNotFound) {
		return
	}
	named := 0
	for _, f := range l {
		for i := range f.Nodes {
			n := &f.Nodes[i]
			block := n.Type
			if n.Type == flows.Start {
				block = n.Cfg.Alarm
			}
			to, id := sender(block, n.Cfg.Identity)
			if to == "" || len(n.Cfg.Chats) > 0 {
				continue
			}
			if by, ok := a.alerts.Identity(ctx, id); ok && by.Provider == to && len(by.Chats) > 0 {
				for _, c := range by.Chats {
					n.Cfg.Chats = append(n.Cfg.Chats, c.ID)
				}
				named++
			}
		}
	}
	if named > 0 {
		b, err := json.Marshal(l)
		if err == nil {
			err = a.d.Store.SetSetting(ctx, flowsKey, string(b))
		}
		if err != nil {
			a.log.Warn("flows: who gets the messages not saved yet", "err", err)
			return
		}
		a.log.Info("flows: blocks that sent to every chat now name them", "blocks", named)
	}
	if err := a.d.Store.SetSetting(ctx, flowChatsKey, "1"); err != nil {
		a.log.Warn("flows: not marked as done", "err", err)
	}
}

func (a *App) registerFlows(s *rpc.Server) {
	s.Handle(rpc.MethodFlowsList, a.flowsList)
	s.Handle(rpc.MethodFlowsSave, a.flowsSave)
	s.Handle(rpc.MethodFlowsTurn, a.flowsTurn)
	s.Handle(rpc.MethodFlowsRemove, a.flowsRemove)
	s.Handle(rpc.MethodFlowsRuns, a.flowsRuns)
	s.Handle(rpc.MethodFlowsTry, a.flowsTry)
	s.Handle(rpc.MethodFlowsSpeak, a.flowsSpeak)
	s.Handle(rpc.MethodFlowsRun, a.flowsRun)
	s.Handle(rpc.MethodFlowsSend, a.flowsSend)
	s.Handle(rpc.MethodFlowsStop, a.flowsStop)
	s.Handle(rpc.MethodFlowsPicture, a.flowsPicture)
	s.Handle(rpc.MethodFlowsCalls, a.flowsCalls)
	s.Handle(rpc.MethodFlowsCallsSet, a.flowsCallsSet)
	s.Handle(rpc.MethodPythonGet, a.pythonGet)
	s.Handle(rpc.MethodPythonAgree, a.pythonAgree)
	s.Handle(rpc.MethodPythonInstall, a.pythonInstall)
	s.Handle(rpc.MethodPythonTry, a.pythonTry)
	s.Handle(rpc.MethodPythonRepo, a.pythonRepo)
	s.Handle(rpc.MethodPythonFiles, a.pythonFiles)
	s.Handle(rpc.MethodSpeechGet, a.speechGet)
	s.Handle(rpc.MethodSpeechSet, a.speechSet)
	s.Handle(rpc.MethodSpeechKeySet, a.speechKeySet)
	s.Handle(rpc.MethodSpeechVoices, a.speechVoices)
}

// ---- what happens, told to the engine ----

// FlowAppear is ai.Options.Appear.
func (a *App) FlowAppear(deviceID string, channel int, msg proto.Message) {
	h := a.flows.Load()
	if h == nil {
		return
	}
	c, key := flows.Cam{Device: deviceID, Channel: channel}, strconv.FormatUint(msg.Key, 10)
	switch msg.Type {
	case "":
		h.eng.Gone(c, "")
	case proto.TypeEnd:
		h.eng.Gone(c, key)
	default:
		class := msg.Class
		if msg.Kind != "object" {
			class = msg.Kind // person or vehicle
		}
		ev := flows.Event{Cam: c, At: msg.Start, Class: class, Zones: msg.Zones, Picture: msg.JPEG}
		if box := msg.Box; len(msg.JPEG) > 0 && len(box) == 4 {
			ev.Object = func() []byte { return cutPicture(msg.JPEG, box) }
		}
		if msg.Type == proto.TypeStart {
			h.eng.Appear(key, ev)
		} else {
			h.eng.Better(key, ev)
		}
	}
}

// cutPicture is the part of a JPEG in box (0..1) with room around it, or nil.
func cutPicture(jpg []byte, box []float64) []byte {
	img, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil {
		return nil
	}
	r := img.Bounds()
	w, h := float64(r.Dx()), float64(r.Dy())
	mx, my := (box[2]-box[0])*0.15, (box[3]-box[1])*0.15
	cut := image.Rect(int((box[0]-mx)*w), int((box[1]-my)*h), int((box[2]+mx)*w), int((box[3]+my)*h)).Add(r.Min).Intersect(r)
	sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok || cut.Dx() < 16 || cut.Dy() < 16 {
		return nil
	}
	b, err := vision.FromImage(sub.SubImage(cut)).JPEG(88, 1280)
	if err != nil {
		return nil
	}
	return b
}

// flowEvent tells the engine about a stored event: a behaviour, or what a
// camera reports. AI's own detections arrive through FlowAppear, and what a
// scenario stores itself (kind other) never starts one.
func (a *App) flowEvent(e model.Event) {
	h := a.flows.Load()
	if h == nil {
		return
	}
	ev := flows.Event{At: e.Start, Cam: flows.Cam{Device: e.DeviceID, Channel: e.Channel}}
	switch e.Kind {
	case model.EventViolation:
		ev.Type, ev.Rule, ev.Zones = flows.Behave, e.Raw, e.Zones
	case model.EventVideoLoss:
		ev.Type, ev.Kind = flows.Device, flows.DeviceLoss
	case model.EventTamper:
		ev.Type, ev.Kind = flows.Device, flows.DeviceTamper
	case model.EventMotion, model.EventLine, model.EventIntrusion:
		ev.Type, ev.Kind = flows.Device, flows.DeviceMotion
	default:
		return
	}
	if !h.fresh(e) {
		return
	}
	if e.Snapshot {
		ev.Picture, _ = a.eventPicture(e.ID)
	}
	if e.Channel > 0 {
		h.eng.Observe(ev)
		return
	}
	// The device itself: each of its cameras.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if d, err := a.d.Store.GetDevice(ctx, e.DeviceID); err == nil {
		for _, ch := range d.Channels {
			ev.Cam.Channel = ch.Index
			h.eng.Observe(ev)
		}
	}
}

// fresh reports whether this is the first time e is told: it comes again
// when it gets its picture and when it ends.
func (h *flowHost) fresh(e model.Event) bool {
	now := time.Now()
	h.evMu.Lock()
	defer h.evMu.Unlock()
	if _, ok := h.events[e.ID]; ok || !e.Resumed.IsZero() || now.Sub(e.Start) > 10*time.Minute {
		return false
	}
	for id, t := range h.events {
		if now.Sub(t) > 15*time.Minute {
			delete(h.events, id)
		}
	}
	h.events[e.ID] = now
	return true
}

func (a *App) flowPlate(deviceID string, channel int, msg proto.Message) {
	if h := a.flows.Load(); h != nil && msg.Plate != "" {
		h.eng.Plate(flows.PlateSeen{Cam: flows.Cam{Device: deviceID, Channel: channel}, Key: msg.Key, At: msg.End, Text: msg.Plate, Final: true})
		h.eng.Observe(flows.Event{Type: flows.Plate, Cam: flows.Cam{Device: deviceID, Channel: channel}, At: msg.End, Plate: msg.Plate, Picture: msg.Vehicle()})
	}
}

// FlowTracks is ai.Options.Plates: plates read of vehicles still in view.
func (a *App) FlowTracks(deviceID string, channel int, msg proto.Message) {
	h := a.flows.Load()
	if h == nil {
		return
	}
	for _, b := range msg.Boxes {
		if b.Plate != "" {
			h.eng.Plate(flows.PlateSeen{Cam: flows.Cam{Device: deviceID, Channel: channel}, Key: b.ID, At: msg.Start, Text: b.Plate})
		}
	}
}

// flowFace passes on who was seen; name is empty for somebody not known.
func (a *App) flowFace(deviceID string, channel int, msg proto.Message, name string) {
	h := a.flows.Load()
	if h == nil {
		return
	}
	s := flows.FaceSeen{Cam: flows.Cam{Device: deviceID, Channel: channel}, At: msg.At, Result: flows.Unsure}
	if msg.Type == proto.TypePerson && msg.Confidence == "sure" {
		s.Result, s.Person, s.Name = flows.Known, msg.Person, name
	} else if msg.Type != proto.TypePerson && whyNot(msg) == "nobody" {
		s.Result = flows.Stranger
	}
	h.eng.Face(s)
}

// ---- what blocks do ----

type flowDeps struct{ h *flowHost }

func (d flowDeps) CameraName(ctx context.Context, c flows.Cam) string {
	dev, err := d.h.a.d.Store.GetDevice(ctx, c.Device)
	if err != nil {
		return ""
	}
	ch, err := findChannel(dev, c.Channel)
	if err != nil {
		return camLabel(dev, model.Channel{Index: c.Channel})
	}
	return camLabel(dev, *ch)
}

func camLabel(d *model.Device, ch model.Channel) string {
	switch {
	case ch.Name != "":
		return ch.Name
	case len(d.Channels) <= 1:
		return d.Name
	}
	return d.Name + " " + strconv.Itoa(ch.Index)
}

func (d flowDeps) Picture(ctx context.Context, c flows.Cam) ([]byte, error) {
	return d.h.a.cameraPicture(ctx, c.Device, c.Channel)
}

func (d flowDeps) Ask(ctx context.Context, service, question string, jpg []byte) (string, string, error) {
	r, err := d.h.a.needCloud()
	if err != nil {
		return "", "", err
	}
	x, err := r.Picture(ctx, service, question, jpg)
	switch x.Verdict {
	case ask.Yes:
		return flows.Yes, x.Reason, err
	case ask.No:
		return flows.No, x.Reason, err
	}
	return flows.Unsure, x.Reason, err
}

func (d flowDeps) ReadsPlates(ctx context.Context, c flows.Cam) bool {
	cs, err := ai.GetSettings(ctx, d.h.a.d.Store, c.Device, c.Channel)
	return err == nil && cs.Enabled && cs.Plates
}

func (d flowDeps) Word(ctx context.Context, what string) string {
	vi := d.h.a.speechLanguage(ctx) == "vi"
	switch {
	case what == flows.Plate && vi:
		return "chưa đọc được biển số"
	case what == flows.Plate:
		return "plate not read"
	case vi:
		return "người chưa nhận ra"
	}
	return "somebody not recognised"
}

func (d flowDeps) Listed(ctx context.Context, plate, group string) (bool, error) {
	gs := d.h.a.gates.Load()
	if gs == nil {
		return false, errUnsupported
	}
	return gs.Listed(ctx, plate, group)
}

func (d flowDeps) Chat(ctx context.Context, provider, identity string, chats []string, m flows.Message) error {
	to, id := sender(provider, identity)
	return d.h.a.alerts.Direct(ctx, to, id, chats, m.Text, m.Picture)
}

// sender gives the provider and the identity a block sends from. A block saved
// before there were identities means the only bot of then, whose id is the
// provider's: never another one, which has other chats.
func sender(block, identity string) (string, string) {
	to := map[string]string{flows.Tele: notify.Telegram, flows.Zalo: notify.Zalo, flows.ZaloChat: notify.ZaloChat}[block]
	return to, cmp.Or(identity, to)
}

// flowsSendingAs names the scenarios that send as identity id.
func (a *App) flowsSendingAs(id string) []string {
	out := []string{}
	h := a.flows.Load()
	if h == nil {
		return out
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, f := range h.list {
		if slices.ContainsFunc(f.Nodes, func(n flows.Node) bool {
			block := n.Type
			if n.Type == flows.Start {
				block = n.Cfg.Alarm
			}
			to, by := sender(block, n.Cfg.Identity)
			return to != "" && by == id
		}) {
			out = append(out, f.Name)
		}
	}
	return out
}

func (d flowDeps) Notice(_ context.Context, m flows.Message, loud bool) error {
	raise := d.h.a.raise.Load()
	if raise == nil {
		return errUnsupported
	}
	level := rpc.LevelInfo
	if loud {
		level = rpc.LevelWarn
	}
	p := map[string]string{"text": m.Text, "scenario": m.Flow.Name, "flow": m.Flow.ID, "run": strconv.FormatInt(m.Run, 10), "camera": m.Camera, "deviceId": m.Cam.Device, "channel": strconv.Itoa(m.Cam.Channel), "at": m.At.Format(time.RFC3339)}
	if loud {
		p["loud"] = "1"
	}
	(*raise)(store.Notice{Kind: notices.KindScenario, Level: level, Link: "scenarios", Params: p})
	return nil
}

func (d flowDeps) payload(m flows.Message) notify.WebhookPayload {
	p := notify.WebhookPayload{Type: "vnvr.scenario", Version: 1, Text: m.Text, Scenario: &notify.WebhookScenario{ID: m.Flow.ID, Name: m.Flow.Name,
		DeviceID: m.Cam.Device, Channel: m.Cam.Channel, Camera: m.Camera, At: m.At.UTC()}}
	if len(m.Picture) > 0 {
		p.Picture = base64.StdEncoding.EncodeToString(m.Picture)
	}
	return p
}

func (d flowDeps) Hook(ctx context.Context, url string, m flows.Message) error {
	if m.Limited {
		ctx = notify.Patient(ctx)
	}
	return d.h.a.alerts.Call(ctx, url, d.payload(m))
}

// Translated in the UI (ai-message-keys.ts).
var (
	errAPIAddress = errors.New("The address must start with http:// or https://.")
	errAPIReach   = errors.New("The other system could not be reached.")
	errAPICert    = errors.New("The certificate of the other system is not trusted.")
	errAPIPublic  = errors.New("A certificate can go unchecked only on your own network.")
)

// API calls an address of the user's. Its errors never hold the address or
// the headers, which may be secret.
func (d flowDeps) API(ctx context.Context, q flows.Request) (flows.Reply, error) {
	if !validFlowURL(q.URL) {
		return flows.Reply{}, errAPIAddress
	}
	req, err := http.NewRequestWithContext(ctx, q.Method, q.URL, bytes.NewReader(q.Body))
	if err != nil {
		return flows.Reply{}, errAPIAddress
	}
	req.Header = q.Header
	if h := q.Header.Get("Host"); h != "" {
		req.Host = h
	}
	if q.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "VNVR")
	}
	cl := http.Client{CheckRedirect: func(next *http.Request, via []*http.Request) error {
		// Headers with keys in them stay with the host they were written for.
		if len(via) > 5 || next.URL.Host != via[0].URL.Host || next.URL.Scheme != via[0].URL.Scheme {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	if _, ok := ctx.Deadline(); !ok || !q.Limited {
		cl.Timeout = 20 * time.Second
	}
	if q.SelfSigned {
		cl.Transport = atHome()
	}
	resp, err := cl.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return flows.Reply{}, ctx.Err()
		}
		if errors.Is(err, errAPIPublic) {
			return flows.Reply{}, errAPIPublic
		}
		if bad := (*tls.CertificateVerificationError)(nil); errors.As(err, &bad) {
			return flows.Reply{}, errAPICert
		}
		return flows.Reply{}, errAPIReach
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return flows.Reply{}, errAPIReach
	}
	return flows.Reply{Status: resp.StatusCode, Body: b}, nil
}

// atHome takes any certificate, but connects only to private addresses: on the
// internet an unchecked one would let anybody in between read the keys.
func atHome() *http.Transport {
	d := net.Dialer{Timeout: 15 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		if !nearby(address) {
			return errAPIPublic
		}
		return nil
	}}
	return &http.Transport{DialContext: d.DialContext, DisableKeepAlives: true, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
}

// validFlowURL: http(s), and the host is written out, not filled in by a run.
func validFlowURL(s string) bool {
	if !notify.ValidWebhookURL(s) {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && !strings.ContainsAny(u.Host, "{}%")
}

func (d flowDeps) Mark(ctx context.Context, label string, m flows.Message) error {
	a := d.h.a
	e, err := a.d.Store.PutEvent(ctx, model.Event{DeviceID: m.Cam.Device, Channel: m.Cam.Channel, Kind: model.EventOther, Start: m.At, End: m.At, Raw: label, Source: model.SourceAI})
	if err != nil {
		return err
	}
	e.Snapshot = a.saveEventPicture(ctx, e.ID, m.Picture) || e.Snapshot
	a.publishEvent(e)
	return nil
}

func (d flowDeps) Speak(ctx context.Context, c flows.Cfg, m flows.Message) error {
	if c.Where == flows.OnRemote {
		p := d.payload(m)
		p.Scenario.Speak, p.Scenario.Volume = true, c.Volume
		if m.Limited {
			ctx = notify.Patient(ctx)
		}
		return d.h.a.alerts.Call(ctx, c.URL, p)
	}
	instead, err := d.h.say.Say(ctx, d.h.a.sentence(ctx, m.Text, c.Voice, c.Rate, c.Volume))
	if instead != nil {
		d.h.a.log.Warn("flows: read with the computer's voice", "err", instead)
	}
	return err
}

func (a *App) speechLanguage(ctx context.Context) string {
	if l, err := a.d.Store.GetSetting(ctx, "ui.language"); err == nil && strings.HasPrefix(strings.ToLower(l), "vi") {
		return "vi"
	}
	return "en"
}

// ---- runs ----

// runsOf needs h.mu.
func (h *flowHost) runsOf(ctx context.Context, id string) []flows.Run {
	l, ok := h.runs[id]
	if !ok {
		if v, err := h.a.d.Store.GetSetting(ctx, flowRunsKey+id); err == nil && v != "" {
			_ = json.Unmarshal([]byte(v), &l)
		}
		h.runs[id] = l
	}
	return l
}

func (h *flowHost) ran(r flows.Run) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h.mu.Lock()
	i := slices.IndexFunc(h.list, func(f flows.Flow) bool { return f.ID == r.Flow })
	if i < 0 {
		h.mu.Unlock()
		return // removed meanwhile
	}
	f := h.list[i]
	l := append([]flows.Run{r}, h.runsOf(ctx, r.Flow)...)
	h.runs[r.Flow] = l[:min(len(l), flows.KeepRuns)]
	b, _ := json.Marshal(h.runs[r.Flow])
	err := h.a.d.Store.SetSetting(ctx, flowRunsKey+r.Flow, string(b))
	h.mu.Unlock()
	if err != nil {
		h.a.log.Warn("flows: run not stored", "err", err)
	}
	h.a.notify(rpc.NotifyFlows, rpc.FlowsChanged{ID: r.Flow})
	h.watch(f, r)
}

// ---- RPC ----

func (a *App) needFlows(raw json.RawMessage, p any) (*flowHost, error) {
	h := a.flows.Load()
	if h == nil {
		return nil, rpc.NewError(rpc.CodeUnsupported, "Scenarios are not available")
	}
	if p == nil {
		return h, nil
	}
	return h, rpc.DecodeParams(raw, p)
}

// flowSends lists what of f leaves this computer, or lets others in.
func (a *App) flowSends(ctx context.Context, f flows.Flow) []string {
	out := []string{}
	aloud := func(c flows.Cfg) bool {
		return c.Where == flows.OnRemote || speech.Online(a.sentence(ctx, "", c.Voice, 0, 0).Voice)
	}
	for _, n := range f.Nodes {
		t := n.Type
		if n.Off {
			continue
		}
		if (t == flows.Ask || t == flows.Zalo || t == flows.Tele || t == flows.ZaloChat || t == flows.Hook || t == flows.API || t == flows.Python || t == flows.Call || t == flows.Speak && aloud(n.Cfg)) && !slices.Contains(out, t) {
			out = append(out, t)
		}
		if by := n.Cfg.Alarm; t == flows.Start && by != "" && !slices.Contains(out, by) {
			out = append(out, by)
		}
	}
	return out
}

var vehicleKinds = []string{"bicycle", "car", "motorbike", "motorcycle", "bus", "truck", "vehicle"}

func finds(classes []string, class string) bool {
	if class == "vehicle" {
		return slices.ContainsFunc(classes, func(c string) bool { return slices.Contains(vehicleKinds, c) })
	}
	return slices.Contains(classes, class)
}

// flowNeeds lists what the cameras of f lack.
func (a *App) flowNeeds(ctx context.Context, f flows.Flow) []rpc.FlowNeed {
	out := []rpc.FlowNeed{}
	// A block switched off needs nothing.
	f.Nodes = slices.DeleteFunc(slices.Clone(f.Nodes), func(n flows.Node) bool { return n.Off })
	var cams []flows.Cam
	for _, n := range f.Nodes {
		if n.Type == flows.Start {
			cams = n.Cfg.Cams
		}
	}
	// Switched off for the whole computer, whatever the cameras say.
	for _, n := range f.Nodes {
		m := map[string]string{flows.Behave: ai.ModuleRules, flows.Face: ai.ModulePeople}[n.Type]
		if n.Type == flows.See && (n.Cfg.Class == ai.ModulePerson || n.Cfg.Class == ai.ModuleVehicle) {
			m = n.Cfg.Class
		}
		if m != "" && ai.IsOff(ctx, a.d.Store, m) && !slices.ContainsFunc(out, func(x rpc.FlowNeed) bool { return x.Class == m }) {
			out = append(out, rpc.FlowNeed{Node: n.ID, What: "module", Class: m})
		}
	}
	models := map[string][]string{}
	active := ai.BuiltinModel
	if a.aiReg != nil {
		active = a.aiReg.Active(ctx)
		if l, err := a.aiReg.List(ctx); err == nil {
			for _, d := range l {
				models[d.ID] = d.Classes
			}
		}
	}
	for _, c := range cams {
		if a.cameraExists(ctx, c.Device, c.Channel) != nil {
			out = append(out, rpc.FlowNeed{Cam: c, What: "camera"})
			continue
		}
		cs, err := ai.GetSettings(ctx, a.d.Store, c.Device, c.Channel)
		if err != nil {
			continue
		}
		uses := cs.Models
		if len(uses) == 0 {
			uses = []ai.ModelUse{{ID: active}}
		}
		off := false
		for _, n := range f.Nodes {
			need := rpc.FlowNeed{Cam: c, Node: n.ID}
			switch n.Type {
			case flows.See:
				need.Class = n.Cfg.Class
				if !slices.ContainsFunc(uses, func(u ai.ModelUse) bool { return finds(models[u.ID], n.Cfg.Class) }) {
					need.What = "model"
				} else if len(cs.Kinds) > 0 && !finds(cs.Kinds, n.Cfg.Class) {
					need.What = "kind"
				}
			case flows.Behave:
				need.Rule = n.Cfg.Rule
				if !slices.ContainsFunc(cs.Rules, func(r rules.Spec) bool {
					return r.Enabled && r.Type == n.Cfg.Rule && (n.Cfg.Zone == "" || slices.Contains(r.Zones, n.Cfg.Zone))
				}) {
					need.What = "rule"
				}
				if n.Cfg.Rule == "using_phone" && !slices.ContainsFunc(uses, func(u ai.ModelUse) bool { return finds(models[u.ID], rules.PhoneClass) }) {
					out = append(out, rpc.FlowNeed{Cam: c, Node: n.ID, What: "model", Class: rules.PhoneClass})
				}
			case flows.Plate:
				if !cs.Plates {
					need.What = "plates"
				}
			case flows.Face:
				if !cs.People {
					need.What = "people"
				}
			default:
				if !n.UsesPlate() {
					continue
				}
				if !cs.Plates {
					need.What = "plates"
				}
			}
			if !cs.Enabled && !off {
				off = true
				out = append(out, rpc.FlowNeed{Cam: c, Node: n.ID, What: "ai"})
			}
			if need.What != "" {
				out = append(out, need)
			}
		}
	}
	return out
}

func (h *flowHost) state(ctx context.Context, f flows.Flow) rpc.FlowState {
	s := rpc.FlowState{Flow: f, Problems: f.Problems(), Needs: h.a.flowNeeds(ctx, f), Sends: h.a.flowSends(ctx, f)}
	if l := h.runsOf(ctx, f.ID); len(l) > 0 {
		s.LastRun = &l[0]
	}
	return s
}

func (a *App) flowsList(ctx context.Context, x *rpc.Session, _ json.RawMessage) (any, error) {
	h, err := a.needFlows(nil, nil)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	out := rpc.FlowsListResult{Flows: []rpc.FlowState{}, Paused: ai.Paused(ctx, a.d.Store)}
	if s, ok := a.d.Store.(interface{ Sealed() bool }); ok {
		out.Sealed = s.Sealed()
	}
	for _, f := range h.list {
		out.Flows = append(out.Flows, shown(x, h.state(ctx, f)))
	}
	return out, nil
}

// put stores l and runs it. It needs h.mu.
func (h *flowHost) put(ctx context.Context, l []flows.Flow) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if err := h.a.d.Store.SetSetting(ctx, flowsKey, string(b)); err != nil {
		return err
	}
	h.list = l
	h.eng.Set(l)
	h.listen(ctx)
	return nil
}

// allow checks that f may be on: finished, and the user agreed to what
// leaves this computer.
func (a *App) allowFlow(ctx context.Context, x *rpc.Session, method string, f flows.Flow, accept bool) error {
	if !f.On {
		return nil
	}
	if !f.Ready() {
		return invalid("Finish the scenario before turning it on.")
	}
	if h := a.flows.Load(); h != nil {
		for _, n := range f.Nodes {
			if n.Type != flows.Python || n.Off {
				continue
			}
			if !h.py.Supported() {
				return invalid(pybox.ErrSystem.Error())
			}
			if !h.agreed(ctx, n.Cfg) {
				return invalid(errNotAgreed.Error())
			}
			if !h.py.Ready(n.Cfg.Key, n.Cfg.Packages, n.Cfg.Repo) {
				return invalid(pybox.ErrMissing.Error())
			}
		}
	}
	sends := a.flowSends(ctx, f)
	if method == rpc.MethodFlowsRun { // by hand: no port is opened for it
		for i := range f.Nodes { // and whoever runs it sees what fails
			if f.Nodes[i].Type == flows.Start {
				f.Nodes = slices.Clone(f.Nodes)
				f.Nodes[i].Cfg.Alarm = ""
			}
		}
		sends = slices.DeleteFunc(a.flowSends(ctx, f), func(s string) bool { return s == flows.Call })
	}
	if len(sends) == 0 {
		return nil
	}
	if !accept {
		return invalid("Confirm what this scenario sends out of this computer.")
	}
	return x.Confirm(method)
}

func (a *App) flowsSave(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.FlowsSaveParams
	h, err := a.needFlows(raw, &p)
	if err != nil {
		return nil, err
	}
	swap, bad := h.unmask(x)
	f := eachSecret(p.Flow, swap)
	if err := bad(); err != nil {
		return nil, err
	}
	fresh := f.ID == ""
	if fresh {
		if f.ID, err = newID(); err != nil {
			return nil, err
		}
	}
	if err := f.Normalize(); err != nil {
		a.log.Info("flows: refused", "err", err)
		return nil, invalid("Invalid parameters")
	}
	for _, n := range f.Nodes {
		if n.Cfg.URL != "" && !validFlowURL(n.Cfg.URL) {
			return nil, invalid("The address must start with http:// or https://.")
		}
	}
	if err := a.allowFlow(ctx, x, rpc.MethodFlowsSave, f, p.Accept); err != nil {
		return nil, err
	}
	f.Updated = time.Now().UTC()
	h.mu.Lock()
	defer h.mu.Unlock()
	l := slices.Clone(h.list)
	i := slices.IndexFunc(l, func(y flows.Flow) bool { return y.ID == f.ID })
	switch {
	case i >= 0:
		l[i] = f
	case !fresh:
		return nil, rpc.NewError(rpc.CodeNotFound, "This scenario no longer exists.")
	case len(l) >= flows.MaxFlows:
		return nil, invalid("Remove a scenario first: 50 is the most.")
	default:
		l = append(l, f)
	}
	if err := h.put(ctx, l); err != nil {
		return nil, err
	}
	a.flowChanged(ctx, x, f, map[string]any{"on": f.On, "blocks": len(f.Nodes), "sends": a.flowSends(ctx, f)})
	return shown(x, h.state(ctx, f)), nil
}

func (a *App) flowChanged(ctx context.Context, x *rpc.Session, f flows.Flow, d map[string]any) {
	a.audit(ctx, x, "flows.change", f.Name, d)
	a.notify(rpc.NotifyFlows, rpc.FlowsChanged{ID: f.ID})
}

func (a *App) flowsTurn(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.FlowsTurnParams
	h, err := a.needFlows(raw, &p)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	l := slices.Clone(h.list)
	i := slices.IndexFunc(l, func(f flows.Flow) bool { return f.ID == p.ID })
	if i < 0 {
		return nil, rpc.NewError(rpc.CodeNotFound, "This scenario no longer exists.")
	}
	l[i].On = p.On
	if err := a.allowFlow(ctx, x, rpc.MethodFlowsTurn, l[i], p.Accept); err != nil {
		return nil, err
	}
	if err := h.put(ctx, l); err != nil {
		return nil, err
	}
	a.flowChanged(ctx, x, l[i], map[string]any{"on": p.On, "sends": a.flowSends(ctx, l[i])})
	return shown(x, h.state(ctx, l[i])), nil
}

func (a *App) flowsRemove(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.FlowID
	h, err := a.needFlows(raw, &p)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	i := slices.IndexFunc(h.list, func(f flows.Flow) bool { return f.ID == p.ID })
	if i < 0 {
		return struct{}{}, nil
	}
	f := h.list[i]
	if err := h.put(ctx, slices.Delete(slices.Clone(h.list), i, i+1)); err != nil {
		return nil, err
	}
	delete(h.runs, p.ID)
	if err := a.d.Store.SetSetting(ctx, flowRunsKey+p.ID, ""); err != nil {
		a.log.Warn("flows: runs not cleared", "err", err)
	}
	a.flowChanged(ctx, x, f, map[string]any{"removed": true})
	return struct{}{}, nil
}

func (a *App) flowsRuns(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.FlowID
	h, err := a.needFlows(raw, &p)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return rpc.FlowsRunsResult{Runs: append([]flows.Run{}, h.runsOf(ctx, p.ID)...)}, nil
}

func (a *App) flowsTry(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.FlowsTryParams
	if _, err := a.needFlows(raw, &p); err != nil {
		return nil, err
	}
	if p.Flow.ID == "" {
		p.Flow.ID = "new"
	}
	if p.Flow.Normalize() != nil {
		return nil, invalid("Invalid parameters")
	}
	return rpc.FlowsTryResult{Steps: flows.Try(p.Flow, p.Event, p.Answers)}, nil
}

func (a *App) flowsRun(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.FlowsRunParams
	h, err := a.needFlows(raw, &p)
	if err != nil {
		return nil, err
	}
	swap, bad := h.unmask(x)
	f := eachSecret(p.Flow, swap)
	if err := bad(); err != nil {
		return nil, err
	}
	if f.ID == "" {
		f.ID = "new"
	}
	if f.Normalize() != nil || len(p.Plate) > 20 {
		return nil, invalid("Invalid parameters")
	}
	f.On = true
	if !f.Ready() {
		return nil, invalid("Finish the scenario before running it.")
	}
	if err := a.allowFlow(ctx, x, rpc.MethodFlowsRun, f, p.Accept); err != nil {
		return nil, err
	}
	var c flows.Cam
	for _, n := range f.Nodes {
		if n.Type == flows.Start {
			c = n.Cfg.Cams[0]
			for _, e := range f.Edges {
				if p.Event == "" && e.From == n.ID {
					if i := slices.IndexFunc(f.Nodes, func(n flows.Node) bool { return n.ID == e.To }); !f.Nodes[i].Off {
						p.Event = e.To
					}
				}
			}
		}
	}
	if p.Cam != nil {
		c = *p.Cam
	}
	if i := slices.IndexFunc(f.Nodes, func(n flows.Node) bool { return n.ID == p.Event && n.Type == flows.See }); i >= 0 && !p.Assume {
		// Say at once what waiting would not change.
		if ai.Paused(ctx, a.d.Store) {
			return nil, invalid("AI monitoring is paused, so the camera sees nothing. Resume it first.")
		}
		if slices.ContainsFunc(a.flowNeeds(ctx, f), func(x rpc.FlowNeed) bool { return x.Node == p.Event && (x.Cam == c || x.What == "module") }) {
			return nil, invalid("The AI of this camera does not look for this yet. Turn the scenario on to set the camera up, or run it as if it had been seen.")
		}
	}
	id, err := h.eng.Test(f, p.Event, c, p.Plate, !p.Assume, []byte(p.Data))
	if errors.Is(err, flows.ErrBusy) {
		return nil, invalid("Too many scenarios are running. Try again in a moment.")
	} else if err != nil {
		return nil, invalid("Invalid parameters")
	}
	a.audit(ctx, x, "flows.test", f.Name, map[string]any{"sends": a.flowSends(ctx, f)})
	return rpc.FlowsRunResult{Run: id}, nil
}

// flowsSend shows the user what the other system answers, before the
// scenario runs.
func (a *App) flowsSend(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.FlowsSendParams
	h, err := a.needFlows(raw, &p)
	if err != nil {
		return nil, err
	}
	swap, bad := h.unmask(x)
	c := cfgSecrets(p.Cfg, swap)
	if err := bad(); err != nil {
		return nil, err
	}
	if c.CheckAPI() != nil {
		return nil, invalid("Invalid parameters")
	}
	if !p.Accept {
		return nil, invalid("Confirm what this scenario sends out of this computer.")
	}
	if err := x.Confirm(rpc.MethodFlowsSend); err != nil {
		return nil, err
	}
	if c.Limit > 0 {
		var end context.CancelFunc
		ctx, end = context.WithTimeout(ctx, time.Duration(c.Limit)*time.Second)
		defer end()
	}
	d := flowDeps{h}
	var jpg []byte
	if c.UsesPicture() && p.Cam != nil {
		if jpg, err = d.Picture(ctx, *p.Cam); err != nil {
			return nil, invalid(err.Error())
		}
	}
	q, err := c.Fill(p.Values, jpg)
	if err != nil {
		return nil, invalid(err.Error())
	}
	at := time.Now()
	r, err := d.API(ctx, q)
	host := ""
	if u, err := url.Parse(q.URL); err == nil {
		host = u.Host
	}
	a.audit(ctx, x, "flows.send", host, map[string]any{"method": q.Method, "status": r.Status})
	if err != nil {
		if ctx.Err() != nil {
			err = flows.ErrSlow
		}
		return nil, invalid(err.Error())
	}
	const most = 256 << 10
	out := rpc.FlowsSendResult{Status: r.Status, Ms: time.Since(at).Milliseconds(), SentURL: q.URL, Cut: len(r.Body) > most}
	out.Body = strings.ToValidUTF8(string(r.Body[:min(len(r.Body), most)]), "")
	if c.Body != flows.BodyMulti {
		out.SentBody = strings.ToValidUTF8(string(q.Body[:min(len(q.Body), 16000)]), "")
	}
	return out, nil
}

func (a *App) flowsStop(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.FlowsStopParams
	h, err := a.needFlows(raw, &p)
	if err != nil {
		return nil, err
	}
	h.eng.Stop(p.Run)
	return struct{}{}, nil
}

func (a *App) flowsPicture(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.FlowsPictureParams
	h, err := a.needFlows(raw, &p)
	if err != nil {
		return nil, err
	}
	out := rpc.FlowsPictureResult{JPEG: h.eng.Picture(p.Run, p.Node)}
	if img, err := jpeg.Decode(bytes.NewReader(out.JPEG)); err == nil {
		if b, err := vision.FromImage(img).JPEG(80, 960); err == nil {
			out.JPEG = b
		}
	}
	return out, nil
}

func (a *App) flowsSpeak(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.FlowsSpeakParams
	h, err := a.needFlows(raw, &p)
	if err != nil {
		return nil, err
	}
	if p.Voice != "" && !speech.ValidVoice(p.Voice) {
		return nil, invalid("Invalid parameters")
	}
	instead, err := h.say.Say(ctx, a.sentence(ctx, p.Text, p.Voice, p.Rate, p.Volume))
	switch {
	case errors.Is(err, speech.ErrNoVoice):
		return nil, rpc.NewError(rpc.CodeUnsupported, "This computer has no voice for this language. Add one in the system's speech settings, then try again.")
	case err != nil:
		a.log.Warn("flows: not spoken", "err", err)
		return nil, rpc.NewError(rpc.CodeUnsupported, "This computer could not read the sentence aloud.")
	}
	return rpc.FlowsSpeakResult{Instead: insteadWhy(instead)}, nil
}

// flowUses reports whether a scenario asks an AI provider.
func (a *App) flowUses(service string) bool {
	h := a.flows.Load()
	if h == nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.ContainsFunc(h.list, func(f flows.Flow) bool {
		return slices.ContainsFunc(f.Nodes, func(n flows.Node) bool { return n.Type == flows.Ask && n.Cfg.Service == service })
	})
}
