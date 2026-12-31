package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/face"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/people"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notices"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// Recognising enrolled people: the
// core keeps the memory (package people), the sidecar compares faces.

// Embedder makes a picture's face vector (ai.Manager).
type Embedder interface {
	Embed(ctx context.Context, picture []byte) (proto.Embedding, error)
}

type peopleHost struct {
	store *people.Store
	emb   Embedder

	mu             sync.Mutex
	recent         []rpc.AIPasser // not recognised, newest last; never on disk
	nextID         int64
	seen           seenPeople
	autoLearnUntil time.Time
	autoLearnRead  bool
	candidates     []faceCandidate
	lastSelfCap    map[string]time.Time
	bodyProfiles   map[string]*bodyProfile
	lastFaceCam    map[string]time.Time // "<device>:<ch>:<personID>" -> last verified face time
}

// maxRecent bounds the people kept who were not recognised.
const maxRecent = 24

// dropOld forgets passers older than AIRecentMinutes. The caller holds mu.
func (h *peopleHost) dropOld(now time.Time) {
	cut := now.Add(-rpc.AIRecentMinutes * time.Minute)
	h.recent = slices.DeleteFunc(h.recent, func(p rpc.AIPasser) bool { return p.At.Before(cut) })
	if n := len(h.recent) - maxRecent; n > 0 {
		h.recent = slices.Delete(h.recent, 0, n)
	}
}

// whyNot says why somebody was not recognised.
func whyNot(m proto.Message) string {
	switch {
	case m.FaceFound == 0:
		return "no_face"
	case m.Person != "" && m.Score >= 0.3:
		return "near"
	case m.FaceEyes < 14:
		return "small"
	case m.FaceTurn > 0.55:
		return "turned"
	}
	return "nobody"
}

// SetPeople turns the feature on; without it every method answers unsupported.
func (a *App) SetPeople(s *people.Store, e Embedder) { a.people.Store(&peopleHost{store: s, emb: e}) }

var errNoPeople = rpc.NewError(rpc.CodeUnsupported, "Recognising people is not available")

func (a *App) registerPeople(s *rpc.Server) {
	s.Handle(rpc.MethodAIPeopleList, a.peopleList)
	s.Handle(rpc.MethodAIPeopleAdd, a.peopleAdd)
	s.Handle(rpc.MethodAIPeopleRename, a.peopleRename)
	s.Handle(rpc.MethodAIPeopleRemove, a.peopleRemove)
	s.Handle(rpc.MethodAIPeopleFaceAdd, a.peopleFaceAdd)
	s.Handle(rpc.MethodAIPeopleFaceRemove, a.peopleFaceRemove)
	s.Handle(rpc.MethodAIPeopleSeen, a.peopleSeen)
	s.Handle(rpc.MethodAIPeopleReview, a.peopleReview)
	s.Handle(rpc.MethodAIPeopleRecent, a.peopleRecent)
	s.Handle(rpc.MethodAIPeopleLearn, a.peopleLearn)
	s.Handle(rpc.MethodAIPeopleActions, a.peopleActions)
	s.Handle(rpc.MethodAIPeopleActionsTest, a.peopleActionsTest)
	s.Handle(rpc.MethodAIPeopleAutoLearn, a.peopleAutoLearn)
}

func peopleErr(err error) error {
	switch {
	case errors.Is(err, people.ErrNotFound):
		return rpc.NewError(rpc.CodeNotFound, "Not found")
	case errors.Is(err, people.ErrFull):
		return invalid("The memory is full")
	case errors.Is(err, people.ErrInvalid):
		return invalid("Invalid parameters")
	}
	return err
}

// peopleChanged gives running cameras the new memory and refreshes the UI.
func (a *App) peopleChanged() {
	if a.ai != nil {
		a.ai.Changed()
	}
	a.notify(rpc.NotifyAIPeople, struct{}{})
}

func (a *App) peopleParams(raw json.RawMessage, p any) (*peopleHost, error) {
	h := a.people.Load()
	if h == nil {
		return nil, errNoPeople
	}
	return h, rpc.DecodeParams(raw, p)
}

func (a *App) peopleList(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	h := a.people.Load()
	if h == nil {
		return nil, errNoPeople
	}
	ps, err := h.store.List(ctx, face.ModelName)
	if err != nil {
		return nil, err
	}
	n, err := h.store.ToReview(ctx)
	if err != nil {
		return nil, err
	}
	return a.buildPeopleList(ctx, h, ps, n), nil
}

func (a *App) peopleAdd(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIPeopleAddParams
	h, err := a.peopleParams(raw, &p)
	if err != nil {
		return nil, err
	}
	x, err := h.store.Add(ctx, p.Name, p.Agreed)
	if err != nil {
		return nil, peopleErr(err)
	}
	a.peopleChanged()
	return x, nil
}

func (a *App) peopleRename(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIPersonParams
	h, err := a.peopleParams(raw, &p)
	if err != nil {
		return nil, err
	}
	if err := h.store.Rename(ctx, p.ID, p.Name); err != nil {
		return nil, peopleErr(err)
	}
	a.peopleChanged()
	return struct{}{}, nil
}

func (a *App) peopleRemove(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIPersonParams
	h, err := a.peopleParams(raw, &p)
	if err != nil {
		return nil, err
	}
	if err := h.store.Remove(ctx, p.ID); err != nil {
		return nil, peopleErr(err)
	}
	a.peopleChanged()
	return struct{}{}, nil
}

// maxFacePicture bounds an uploaded picture (bytes); the UI shrinks a
// phone's picture first.
const maxFacePicture = 8 << 20

// pictureReason says why a face is not good enough to remember, or "".
func pictureReason(e proto.Embedding) string {
	switch {
	case e.Faces == 0:
		return "no_face"
	case e.Faces > 1:
		return "many_faces"
	case e.Eyes < 16: // 16 px accepts 1080p door-camera snapshots while keeping SFace alignment reliable
		return "small"
	case e.Turn > 0.75:
		return "turned"
	case e.Light < 40:
		return "dark"
	case e.Light > 225:
		return "bright"
	case e.Sharp < 25:
		return "blurred"
	}
	return ""
}

func (a *App) peopleFaceAdd(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIFaceAddParams
	h, err := a.peopleParams(raw, &p)
	if err != nil {
		return nil, err
	}
	if len(p.Data) == 0 || len(p.Data) > maxFacePicture {
		return nil, invalid("Invalid picture")
	}
	return a.enrol(ctx, h, p.PersonID, p.Data, pictureReason)
}

func (a *App) enrol(ctx context.Context, h *peopleHost, personID string, pic []byte, check func(proto.Embedding) string) (rpc.AIFaceAddResult, error) {
	var res rpc.AIFaceAddResult
	e, err := h.emb.Embed(ctx, pic)
	if err != nil {
		a.log.Warn("people: picture not read", "err", err)
		return res, rpc.NewError(rpc.CodeUnsupported, "The picture could not be checked. Try another picture, or check that AI works.")
	}
	if res.Reason = check(e); res.Reason != "" {
		return res, nil
	}
	vs, err := h.store.Vectors(ctx, e.Model)
	if err != nil {
		return res, err
	}
	best := func(id string) float64 {
		b := -1.0
		for _, v := range vs[id] {
			b = max(b, face.Vector(e.Vector).Cos(face.Vector(v)))
		}
		return b
	}
	var like string
	for id := range vs {
		if id != personID && best(id) >= face.DefaultRule.Maybe {
			like = id
		}
	}
	res.Unlike = len(vs[personID]) > 0 && best(personID) < 0.3
	f, err := h.store.AddFace(ctx, personID, e.Model, e.Vector, e.Portrait)
	if err != nil {
		return res, peopleErr(err)
	}
	res.Face = &f
	if like != "" {
		if ps, err := h.store.List(ctx, ""); err == nil {
			for _, x := range ps {
				if x.ID == like {
					res.Like = x.Name
				}
			}
		}
	}
	a.peopleChanged()
	return res, nil
}

func (a *App) peopleFaceRemove(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIFaceIDParams
	h, err := a.peopleParams(raw, &p)
	if err != nil {
		return nil, err
	}
	if err := h.store.RemoveFace(ctx, p.ID); err != nil {
		return nil, peopleErr(err)
	}
	a.peopleChanged()
	return struct{}{}, nil
}

func (a *App) peopleSeen(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIPeopleSeenParams
	h, err := a.peopleParams(raw, &p)
	if err != nil {
		return nil, err
	}
	q := people.Query{PersonID: p.PersonID, Before: p.Before, Limit: p.Limit, Statuses: []string{people.Sure, people.Right}}
	if p.Review {
		q.Statuses, q.Likest = []string{people.Review}, true
	}
	l, err := h.store.Seen(ctx, q)
	if err != nil {
		return nil, err
	}
	n, err := h.store.ToReview(ctx)
	return rpc.AIPeopleSeen{Seen: l, Review: n}, err
}

// cameraReason is pictureReason for a face cut from a camera: smaller than a
// portrait, it only has to hold one face that could be compared.
func cameraReason(e proto.Embedding) string {
	switch {
	case e.Faces == 0:
		return "no_face"
	case e.Faces > 1:
		return "many_faces"
	case e.Eyes < 12:
		return "small"
	case e.Turn > 0.9:
		return "turned"
	}
	return ""
}

func (a *App) peopleRecent(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	h := a.people.Load()
	if h == nil {
		return nil, errNoPeople
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.dropOld(time.Now())
	r := rpc.AIPeopleRecent{Recent: slices.Clone(h.recent), Minutes: rpc.AIRecentMinutes}
	if r.Recent == nil {
		r.Recent = []rpc.AIPasser{}
	}
	slices.Reverse(r.Recent)
	return r, nil
}

func (a *App) peopleLearn(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIPeopleLearnParams
	h, err := a.peopleParams(raw, &p)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	h.dropOld(time.Now())
	i := slices.IndexFunc(h.recent, func(x rpc.AIPasser) bool { return x.ID == p.ID })
	var x rpc.AIPasser
	if i >= 0 {
		x = h.recent[i]
	}
	h.mu.Unlock()
	if i < 0 || len(x.Picture) == 0 {
		return nil, peopleErr(people.ErrNotFound)
	}
	res, err := a.enrol(ctx, h, p.PersonID, x.Picture, cameraReason)
	if err != nil || res.Reason != "" {
		return res, err
	}
	// They were there: write it down as the user's own answer.
	if s, _, err := h.store.Record(ctx, people.Seen{PersonID: p.PersonID, DeviceID: x.DeviceID, Channel: x.Channel, At: x.At, Score: x.Score, Picture: x.Picture, Status: people.Review}); err == nil {
		_ = h.store.Answer(ctx, s.ID, true)
	}
	a.linkEvent(ctx, h, p.PersonID, x.DeviceID, x.Channel, x.At)
	h.mu.Lock()
	h.recent = slices.DeleteFunc(h.recent, func(y rpc.AIPasser) bool { return y.ID == p.ID })
	h.mu.Unlock()
	a.notify(rpc.NotifyAIPeople, struct{}{})
	return res, nil
}

func (a *App) applyPeopleReview(ctx context.Context, h *peopleHost, id int64, right, learn bool) (rpc.AIFaceAddResult, error) {
	var res rpc.AIFaceAddResult
	if right && learn {
		l, err := h.store.Seen(ctx, people.Query{ID: id, Limit: 1})
		if err != nil {
			return res, err
		}
		if len(l) == 0 {
			return res, peopleErr(people.ErrNotFound)
		}
		if res, err = a.enrol(ctx, h, l[0].PersonID, l[0].Picture, cameraReason); err != nil {
			return res, err
		}
	}
	if err := h.store.Answer(ctx, id, right); err != nil {
		return res, peopleErr(err)
	}
	if l, err := h.store.Seen(ctx, people.Query{ID: id, Limit: 1}); err == nil && len(l) == 1 {
		if right {
			a.linkEvent(ctx, h, l[0].PersonID, l[0].DeviceID, l[0].Channel, l[0].At)
		} else if e, err := h.emb.Embed(ctx, l[0].Picture); err == nil && e.Faces == 1 {
			if err := h.store.AddWrong(ctx, l[0].PersonID, e.Model, e.Vector); err != nil {
				a.log.Warn("people: wrong face not remembered", "err", err)
			} else if a.ai != nil {
				a.ai.Changed()
			}
		}
	}
	a.notify(rpc.NotifyAIPeople, struct{}{})
	return res, nil
}

func (a *App) peopleReview(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIPeopleReviewParams
	h, err := a.peopleParams(raw, &p)
	if err != nil {
		return nil, err
	}
	return a.applyPeopleReview(ctx, h, p.ID, p.Right, p.Learn)
}

// People gives the AI manager everybody's vectors, and a revision that
// changes with them (ai.Options.People).
func (a *App) People(ctx context.Context) ([]proto.Person, uint64) {
	h := a.people.Load()
	if h == nil {
		return nil, 0
	}
	rev := h.store.Rev()
	vs, err := h.store.Vectors(ctx, face.ModelName)
	if err != nil {
		a.log.Warn("people: memory not read", "err", err)
		return nil, rev
	}
	not, err := h.store.Wrong(ctx, face.ModelName)
	if err != nil {
		a.log.Warn("people: wrong faces not read", "err", err)
	}
	out := make([]proto.Person, 0, len(vs))
	for id, v := range vs {
		out = append(out, proto.Person{ID: id, Vectors: v, Not: not[id]})
	}
	return out, rev
}

// RecordPerson stores that somebody enrolled was seen, or remembers for a
// short while that somebody was not recognised (ai.Options.Person).
func (a *App) RecordPerson(deviceID string, channel int, msg proto.Message) {
	h := a.people.Load()
	if h == nil {
		return
	}
	if msg.Type == proto.TypeStranger { // still in view: only scenarios need to know now
		a.flowFace(deviceID, channel, msg, "")
		a.tryAutoDiscover(deviceID, channel, msg)
		return
	}
	if msg.Type == proto.TypePasser {
		if matched, ok := a.matchBodyProfile(deviceID, channel, msg); ok {
			a.recordBodyMatch(deviceID, channel, msg, matched)
			return
		}
		a.flowFace(deviceID, channel, msg, "")
		a.tryAutoDiscover(deviceID, channel, msg)
		h.mu.Lock()
		h.nextID++
		h.recent = append(h.recent, rpc.AIPasser{ID: h.nextID, DeviceID: deviceID, Channel: channel, At: msg.At, Picture: msg.JPEG, Why: whyNot(msg),
			LikeID: msg.Person, Score: float64(msg.Score), Looks: msg.FaceLooks, Found: msg.FaceFound, Eyes: msg.FaceEyes, Turn: msg.FaceTurn})
		h.dropOld(time.Now())
		h.mu.Unlock()
		a.log.Info("people: not recognised", "device", deviceID, "channel", channel, "why", whyNot(msg), "looks", msg.FaceLooks, "faces", msg.FaceFound,
			"eyes", int(msg.FaceEyes), "score", msg.Score)
		a.notify(rpc.NotifyAIPeople, struct{}{})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	x := people.Seen{PersonID: msg.Person, DeviceID: deviceID, Channel: channel, At: msg.At, Score: float64(msg.Score), Picture: msg.JPEG, Status: people.Review}
	if msg.Confidence == "sure" {
		x.Status = people.Sure
	}
	x, fresh, err := h.store.Record(ctx, x)
	if err != nil {
		if !errors.Is(err, people.ErrNotFound) {
			a.log.Warn("people: sighting not stored", "device", deviceID, "channel", channel, "err", err)
		}
		return
	}
	if x.Status == people.Sure {
		h.learnBodyProfile(deviceID, channel, x.PersonID, msg)
		a.tryAnchorSelfCapture(x.PersonID, msg)
		h.recognised(deviceID, channel, msg.Key, model.PersonRef{ID: x.PersonID, Name: x.Name})
		a.flowFace(deviceID, channel, msg, x.Name)
		a.linkEvent(ctx, h, x.PersonID, deviceID, channel, msg.At)
		a.actOn(ctx, h, x, msg)
	}
	a.log.Info("people: seen", "status", x.Status, "device", deviceID, "channel", channel, "new", fresh)
	a.notify(rpc.NotifyAIPeople, struct{}{})
}

// faceView grades how well a camera sees faces, once it looked at people often enough.
func faceView(c ai.ChannelState) string {
	switch {
	case c.FaceLooks < 30:
		return ""
	case c.FaceFound*10 < c.FaceLooks || c.FaceEyes < 13:
		return "poor" // hardly a face among the looks, or tiny ones
	case c.FaceEyes < 20 || c.FaceTurn > 0.55:
		return "fair"
	}
	return "good"
}

// SetNotices gives the app the notification centre.
func (a *App) SetNotices(raise func(store.Notice)) { a.raise.Store(&raise) }

// withPeople is fillPeople for one event.
func (a *App) withPeople(e model.Event) model.Event {
	es := []model.Event{e}
	a.fillPeople(es)
	return es[0]
}

// fillPeople adds who was recognised to events.
func (a *App) fillPeople(es []model.Event) {
	h := a.people.Load()
	if h == nil || len(es) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.store.Fill(ctx, es); err != nil {
		a.log.Warn("people: events not filled in", "err", err)
	}
}

// linkEvent ties a person to the event of that moment, and tells the UI. The
// event is not new: alert rules do not see it again.
func (a *App) linkEvent(ctx context.Context, h *peopleHost, personID, deviceID string, channel int, at time.Time) {
	id, err := h.store.Link(ctx, personID, deviceID, channel, at)
	if err != nil {
		a.log.Warn("people: event not linked", "err", err)
	}
	if id == 0 {
		return
	}
	e, err := a.d.Store.GetEvent(ctx, id)
	if err != nil {
		return
	}
	e = a.withPeople(e)
	a.notify(rpc.NotifyEventsNew, rpc.EventNotice{Event: e})
}

// actOn does what the user chose for somebody recognised.
func (a *App) actOn(ctx context.Context, h *peopleHost, x people.Seen, msg proto.Message) {
	act, ok, err := h.store.Tell(ctx, x.PersonID, time.Now())
	if err != nil {
		a.log.Warn("people: actions not read", "err", err)
	}
	if !ok {
		return
	}
	if raise := a.raise.Load(); act.Notice && raise != nil {
		camera := ""
		if d, err := a.d.Store.GetDevice(ctx, x.DeviceID); err == nil {
			if c, err := findChannel(d, x.Channel); err == nil {
				camera = c.Name
			}
		}
		n := store.Notice{Kind: notices.KindPersonSeen, Level: rpc.LevelInfo, Link: "ai/people", Params: map[string]string{
			"name": x.Name, "camera": camera, "deviceId": x.DeviceID, "channel": strconv.Itoa(x.Channel), "at": msg.At.Format(time.RFC3339)}}
		go (*raise)(n)
	}
	if act.Message {
		p := notify.PersonSeen{PersonID: x.PersonID, Name: x.Name, DeviceID: x.DeviceID, Channel: x.Channel, At: msg.At}
		if act.Picture {
			p.Picture = msg.JPEG
		}
		a.alerts.Person(ctx, p)
	}
}

func (a *App) peopleActions(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIPeopleActionsParams
	h, err := a.peopleParams(raw, &p)
	if err != nil {
		return nil, err
	}
	if err := h.store.SetActions(ctx, p.ID, p.Actions); err != nil {
		return nil, peopleErr(err)
	}
	a.notify(rpc.NotifyAIPeople, struct{}{})
	return struct{}{}, nil
}

func (a *App) peopleActionsTest(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIPeopleActionsParams
	h, err := a.peopleParams(raw, &p)
	if err != nil {
		return nil, err
	}
	l, err := h.store.List(ctx, face.ModelName)
	if err != nil {
		return nil, err
	}
	for _, x := range l {
		if x.ID != p.ID {
			continue
		}
		t := notify.PersonSeen{PersonID: x.ID, Name: x.Name, At: time.Now(), Test: true}
		if x.LastSeen != nil {
			t.DeviceID, t.Channel = x.LastSeen.DeviceID, x.LastSeen.Channel
		}
		if p.Actions.Picture && len(x.Faces) > 0 {
			t.Picture = x.Faces[0].Picture
		}
		return rpc.AIPeopleActionsTestResult{Sent: a.alerts.Person(ctx, t)}, nil
	}
	return nil, peopleErr(people.ErrNotFound)
}
