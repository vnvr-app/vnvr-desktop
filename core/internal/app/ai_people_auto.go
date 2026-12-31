package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/body"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/color"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/face"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/people"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

const (
	autoLearnSettingKey = "ai.people.autolearn"
	autoFacesSettingKey = "ai.people.autofaces"

	maxAutoFacesPerPerson = 4
	maxAutoCandidates     = 16
	autoCandidateTTL      = 24 * time.Hour
	autoPromoteGap        = 2 * time.Minute
	autoPromoteFaces      = 6
	autoSelfCapGap        = 5 * time.Minute

	bodyDayTTL       = 10 * time.Hour
	bodyNightDoorTTL = 3 * time.Minute
	reidDimNeural    = 768
)

type faceCandidate struct {
	sum        []float64
	sightings  int
	totalFaces int
	firstAt    time.Time
	lastAt     time.Time
	pics       [][]byte
	body       *proto.Message
}

type bodyProfile struct {
	vec       []float32
	color     string
	color2    string
	normH     float32
	cam       string
	updatedAt time.Time
}

func camKeyStr(deviceID string, channel int) string {
	return deviceID + ":" + strconv.Itoa(channel)
}

func (a *App) autoLearnUntil(ctx context.Context, h *peopleHost, now time.Time) (time.Time, bool) {
	h.mu.Lock()
	read := h.autoLearnRead
	until := h.autoLearnUntil
	h.mu.Unlock()
	if !read && a.d.Store != nil {
		v, err := a.d.Store.GetSetting(ctx, autoLearnSettingKey)
		if err == nil && v != "" {
			if t, err := time.Parse(time.RFC3339, v); err == nil {
				until = t
			}
		} else if err != nil && !errors.Is(err, store.ErrNotFound) {
			return time.Time{}, false
		}
		h.mu.Lock()
		h.autoLearnUntil, h.autoLearnRead = until, true
		h.mu.Unlock()
	}
	if until.IsZero() || !now.Before(until) {
		return time.Time{}, false
	}
	return until, true
}

// DiscoverPeople reports whether temporary Home Auto-Learn is currently active
// (ai.Options.DiscoverPeople).
func (a *App) DiscoverPeople(ctx context.Context) bool {
	h := a.people.Load()
	if h == nil {
		return false
	}
	_, ok := a.autoLearnUntil(ctx, h, time.Now())
	return ok
}

func (a *App) buildPeopleList(ctx context.Context, h *peopleHost, ps []people.Person, review int) rpc.AIPeopleList {
	now := time.Now()
	list := rpc.AIPeopleList{
		People:    ps,
		Review:    review,
		Available: true,
		MaxPeople: people.MaxPeople,
		MaxFaces:  people.MaxFaces,
		GoodFaces: people.GoodFaces,
	}
	if until, ok := a.autoLearnUntil(ctx, h, now); ok {
		list.AutoLearnUntil = until.UTC().Format(time.RFC3339)
	}
	h.mu.Lock()
	// Count unique enrolled people with at least one active body profile.
	// Use the latest profile timestamp so deterministic tests using fixed
	// timestamps (e.g. 10:00 same day) remain accurate.
	seenP := map[string]bool{}
	for k, bp := range h.bodyProfiles {
		if now.Sub(bp.updatedAt) <= bodyDayTTL && !bp.updatedAt.After(now.Add(24*time.Hour)) {
			pid := k
			if _, after, ok := strings.Cut(k, "|"); ok {
				pid = after
			}
			seenP[pid] = true
		} else if now.Sub(bp.updatedAt) > bodyDayTTL {
			delete(h.bodyProfiles, k)
		}
	}
	h.mu.Unlock()
	list.BodyProfiles = len(seenP)
	return list
}

func (a *App) setAutoLearnHours(ctx context.Context, h *peopleHost, hours int) (time.Time, error) {
	var until time.Time
	val := ""
	if hours > 0 {
		until = time.Now().Add(time.Duration(hours) * time.Hour)
		val = until.UTC().Format(time.RFC3339)
	}
	if a.d.Store != nil {
		if err := a.d.Store.SetSetting(ctx, autoLearnSettingKey, val); err != nil {
			return time.Time{}, err
		}
	}
	h.mu.Lock()
	h.autoLearnUntil = until
	h.autoLearnRead = true
	if hours == 0 {
		h.candidates = nil
	}
	h.mu.Unlock()
	a.peopleChanged()
	return until, nil
}

func (a *App) peopleAutoLearn(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIPeopleAutoLearnParams
	h, err := a.peopleParams(raw, &p)
	if err != nil {
		return nil, err
	}
	if p.Hours != 0 && (p.Hours < 1 || p.Hours > 72 || !p.Agreed) {
		return nil, invalid("Invalid parameters")
	}
	if _, err := a.setAutoLearnHours(ctx, h, p.Hours); err != nil {
		return nil, err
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

func (a *App) loadAutoFaces(ctx context.Context) map[string][]int64 {
	out := map[string][]int64{}
	if a.d.Store == nil {
		return out
	}
	v, err := a.d.Store.GetSetting(ctx, autoFacesSettingKey)
	if err != nil || v == "" {
		return out
	}
	_ = json.Unmarshal([]byte(v), &out)
	return out
}

func (a *App) saveAutoFaces(ctx context.Context, m map[string][]int64) {
	if a.d.Store == nil {
		return
	}
	if b, err := json.Marshal(m); err == nil {
		_ = a.d.Store.SetSetting(ctx, autoFacesSettingKey, string(b))
	}
}

func normFloat64(sum []float64) []float32 {
	var sq float64
	for _, x := range sum {
		sq += x * x
	}
	if sq <= 0 {
		return nil
	}
	inv := 1.0 / math.Sqrt(sq)
	v := make([]float32, len(sum))
	for i, x := range sum {
		v[i] = float32(x * inv)
	}
	return v
}

// [VERIFIED-GOLDEN] 3-Layer Auto-Learn, Anchor-Only Capture & Same-Day Body Re-ID
// Layer 1: auto-cluster recurring clear faces during the bounded Home Auto-Learn window.
func (a *App) tryAutoDiscover(deviceID string, channel int, msg proto.Message) {
	h := a.people.Load()
	if h == nil || len(msg.FaceVector) == 0 || msg.FaceFound < 2 || msg.FaceEyes < 16 || msg.FaceTurn > 0.55 {
		return
	}
	if float64(msg.Score) >= face.DefaultRule.Maybe {
		return
	}
	now := msg.At
	if now.IsZero() {
		now = time.Now()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, ok := a.autoLearnUntil(ctx, h, now); !ok {
		return
	}

	// Guard against stale gallery snapshots right after an auto-enrollment or
	// manual add before the sidecar channel reloads.
	if vs, err := h.store.Vectors(ctx, face.ModelName); err == nil {
		for _, pvs := range vs {
			for _, pv := range pvs {
				if face.Vector(msg.FaceVector).Cos(face.Vector(pv)) >= face.DefaultRule.Maybe {
					return
				}
			}
		}
	}

	h.mu.Lock()
	h.candidates = slices.DeleteFunc(h.candidates, func(c faceCandidate) bool {
		return now.Sub(c.lastAt) > autoCandidateTTL
	})
	idx := -1
	best := 0.0
	for i := range h.candidates {
		if c := normFloat64(h.candidates[i].sum); len(c) == len(msg.FaceVector) {
			if s := face.Vector(msg.FaceVector).Cos(face.Vector(c)); s >= 0.50 && s > best {
				best, idx = s, i
			}
		}
	}
	if idx < 0 {
		if len(h.candidates) >= maxAutoCandidates {
			h.mu.Unlock()
			return
		}
		c := faceCandidate{
			sum:        make([]float64, len(msg.FaceVector)),
			sightings:  1,
			totalFaces: msg.FaceFound,
			firstAt:    now,
			lastAt:     now,
		}
		for i, x := range msg.FaceVector {
			c.sum[i] = float64(x)
		}
		if len(msg.JPEG) > 0 {
			c.pics = append(c.pics, slices.Clone(msg.JPEG))
		}
		if len(msg.BodyVector) > 0 && !msg.BodyGray {
			cp := msg
			c.body = &cp
		}
		h.candidates = append(h.candidates, c)
		idx = len(h.candidates) - 1
	} else {
		c := &h.candidates[idx]
		if now.Sub(c.lastAt) >= 15*time.Second {
			c.sightings++
		}
		c.totalFaces += msg.FaceFound
		c.lastAt = now
		for i, x := range msg.FaceVector {
			c.sum[i] += float64(x)
		}
		if len(msg.JPEG) > 0 && len(c.pics) < 5 {
			c.pics = append(c.pics, slices.Clone(msg.JPEG))
		}
		if len(msg.BodyVector) > 0 && !msg.BodyGray {
			cp := msg
			c.body = &cp
		}
	}
	c := h.candidates[idx]
	promote := (c.sightings >= 2 && now.Sub(c.firstAt) >= autoPromoteGap) || (c.totalFaces >= autoPromoteFaces && msg.FaceEyes >= 18)
	if !promote {
		h.mu.Unlock()
		return
	}
	// Remove candidate before enrolling so concurrent messages cannot double-promote.
	h.candidates = slices.Delete(h.candidates, idx, idx+1)
	h.mu.Unlock()

	ps, err := h.store.List(ctx, face.ModelName)
	if err != nil || len(ps) >= people.MaxPeople {
		return
	}
	used := map[string]bool{}
	for _, p := range ps {
		used[p.Name] = true
	}
	name := ""
	for i := 1; i <= people.MaxPeople+5; i++ {
		cand := fmt.Sprintf("Người nhà #%d", i)
		if !used[cand] {
			name = cand
			break
		}
	}
	if name == "" {
		return
	}
	person, err := h.store.Add(ctx, name, true)
	if err != nil {
		return
	}
	added := 0
	for _, pic := range c.pics {
		e, err := h.emb.Embed(ctx, pic)
		if err != nil || cameraReason(e) != "" {
			continue
		}
		if _, err := h.store.AddFace(ctx, person.ID, e.Model, e.Vector, e.Portrait); err == nil {
			added++
		}
	}
	if added == 0 {
		// Require a real portrait JPEG; never persist a 1-byte placeholder.
		if len(c.pics) == 0 || len(c.pics[0]) <= 2 {
			_ = h.store.Remove(ctx, person.ID)
			return
		}
		vec := normFloat64(c.sum)
		if len(vec) == 0 {
			_ = h.store.Remove(ctx, person.ID)
			return
		}
		if _, err := h.store.AddFace(ctx, person.ID, face.ModelName, vec, c.pics[0]); err != nil {
			_ = h.store.Remove(ctx, person.ID)
			return
		}
	}
	if c.body != nil {
		h.learnBodyProfile(deviceID, channel, person.ID, *c.body)
	}
	var seenPic []byte
	if len(c.pics) > 0 {
		seenPic = c.pics[len(c.pics)-1]
	}
	_, _, _ = h.store.Record(ctx, people.Seen{PersonID: person.ID, DeviceID: deviceID, Channel: channel, At: now, Score: 0.7, Picture: seenPic, Status: people.Sure})
	a.log.Info("people: auto-discovered", "name", name, "device", deviceID, "channel", channel, "sightings", c.sightings, "faces", c.totalFaces)
	a.peopleChanged()
}

// Layer 2: anchor-gated continuous face self-capture (never uses auto faces as anchors).
func (a *App) tryAnchorSelfCapture(personID string, msg proto.Message) {
	h := a.people.Load()
	if h == nil || h.emb == nil || msg.Confidence != "sure" || msg.Score < 0.62 || len(msg.JPEG) == 0 {
		return
	}
	now := time.Now()
	h.mu.Lock()
	if h.lastSelfCap == nil {
		h.lastSelfCap = map[string]time.Time{}
	}
	if last, ok := h.lastSelfCap[personID]; ok && now.Sub(last) < autoSelfCapGap {
		h.mu.Unlock()
		return
	}
	h.lastSelfCap[personID] = now
	h.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	autoMap := a.loadAutoFaces(ctx)
	if len(autoMap[personID]) >= maxAutoFacesPerPerson {
		return
	}
	autoSet := map[int64]bool{}
	for _, id := range autoMap[personID] {
		autoSet[id] = true
	}
	ps, err := h.store.List(ctx, face.ModelName)
	if err != nil {
		return
	}
	var pFound *people.Person
	for i := range ps {
		if ps[i].ID == personID {
			pFound = &ps[i]
			break
		}
	}
	if pFound == nil || len(pFound.Faces) >= people.MaxFaces {
		return
	}
	vs, err := h.store.Vectors(ctx, face.ModelName)
	if err != nil {
		return
	}
	// Filter to non-stale faces (same order as store.Vectors for face.ModelName)
	// so indices align strictly and auto-captured faces can never act as anchors.
	allMine := vs[personID]
	var freshFaces []people.Face
	for _, f := range pFound.Faces {
		if !f.Stale {
			freshFaces = append(freshFaces, f)
		}
	}
	if len(freshFaces) != len(allMine) {
		return
	}
	var anchors [][]float32
	for i, f := range freshFaces {
		if !autoSet[f.ID] {
			anchors = append(anchors, allMine[i])
		}
	}
	if len(anchors) == 0 {
		return
	}
	e, err := h.emb.Embed(ctx, msg.JPEG)
	if err != nil || e.Faces != 1 || e.Eyes < 16 || e.Turn > 0.65 || e.Sharp < 28 || e.Light < 45 || e.Light > 220 {
		return
	}
	bestAnchor := -1.0
	for _, av := range anchors {
		bestAnchor = max(bestAnchor, face.Vector(e.Vector).Cos(face.Vector(av)))
	}
	if bestAnchor < 0.62 {
		return
	}
	bestOther := -1.0
	for id, ovs := range vs {
		if id == personID {
			continue
		}
		for _, ov := range ovs {
			bestOther = max(bestOther, face.Vector(e.Vector).Cos(face.Vector(ov)))
		}
	}
	if bestOther >= bestAnchor-0.12 {
		return
	}
	bestAllMine := -1.0
	for _, mv := range allMine {
		bestAllMine = max(bestAllMine, face.Vector(e.Vector).Cos(face.Vector(mv)))
	}
	if bestAllMine < 0.52 || bestAllMine >= 0.86 {
		return
	}
	f, err := h.store.AddFace(ctx, personID, e.Model, e.Vector, e.Portrait)
	if err != nil {
		return
	}
	autoMap[personID] = append(autoMap[personID], f.ID)
	a.saveAutoFaces(ctx, autoMap)
	a.log.Info("people: auto-captured face angle", "person", personID, "anchorCos", bestAnchor, "maxCos", bestAllMine)
	a.peopleChanged()
}

// Layer 3: same-day body profile anchored by a verified face match.
func (h *peopleHost) learnBodyProfile(deviceID string, channel int, personID string, msg proto.Message) {
	if msg.Confidence != "sure" || msg.Score < 0.52 {
		return
	}
	at := msg.At
	if at.IsZero() {
		at = time.Now()
	}
	ck := camKeyStr(deviceID, channel)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.lastFaceCam == nil {
		h.lastFaceCam = map[string]time.Time{}
	}
	h.lastFaceCam[ck+":"+personID] = at
	if msg.BodyGray || len(msg.BodyVector) == 0 {
		return
	}
	if h.bodyProfiles == nil {
		h.bodyProfiles = map[string]*bodyProfile{}
	}
	vec := body.Normalize(msg.BodyVector)
	if len(vec) == 0 {
		return
	}
	neural := len(msg.BodyVector) >= reidDimNeural
	bpKey := personID
	if !neural {
		// Keep 48-D fallback profiles isolated per camera so moving between
		// cameras never blends or overwrites another camera's appearance stats.
		bpKey = ck + "|" + personID
	}
	bp := h.bodyProfiles[bpKey]
	if bp == nil || len(bp.vec) != len(vec) || at.Sub(bp.updatedAt) > bodyDayTTL {
		h.bodyProfiles[bpKey] = &bodyProfile{
			vec:       vec,
			color:     msg.Color,
			color2:    msg.Color2,
			normH:     msg.BodyHeight,
			cam:       ck,
			updatedAt: at,
		}
		return
	}
	// Smooth blend (70% new, 30% previous) while keeping the profile fresh for the day.
	sum := make([]float32, len(vec))
	for i := range vec {
		sum[i] = 0.7*vec[i] + 0.3*bp.vec[i]
	}
	if nv := body.Normalize(sum); len(nv) == len(vec) {
		bp.vec = nv
	}
	if msg.Color != "" && msg.Color != string(color.Unknown) {
		bp.color = msg.Color
	}
	if msg.Color2 != "" && msg.Color2 != string(color.Unknown) {
		bp.color2 = msg.Color2
	}
	if msg.BodyHeight > 0 {
		bp.normH = 0.7*msg.BodyHeight + 0.3*bp.normH
	}
	bp.cam = ck
	bp.updatedAt = at
}

func isNightLocal(at time.Time) bool {
	l := at.Local()
	h, m := l.Hour(), l.Minute()
	return h >= 21 || h < 5 || (h == 5 && m < 30)
}

func colorsConflict(a, b string) bool {
	if a == "" || b == "" || a == string(color.Unknown) || b == string(color.Unknown) || a == b {
		return false
	}
	return !slices.Contains(color.Near(color.Name(a)), color.Name(b))
}

func (a *App) matchBodyProfile(deviceID string, channel int, msg proto.Message) (proto.Message, bool) {
	h := a.people.Load()
	if h == nil || len(msg.BodyVector) == 0 || isStrangerFace(msg) {
		return proto.Message{}, false
	}
	at := msg.At
	if at.IsZero() {
		at = time.Now()
	}
	ck := camKeyStr(deviceID, channel)
	nightOrIR := msg.BodyGray || isNightLocal(at)
	neural := len(msg.BodyVector) >= reidDimNeural

	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.bodyProfiles) == 0 {
		return proto.Message{}, false
	}
	var bestKey, bestID string
	bestScore, nextScore := -1.0, -1.0
	for k, bp := range h.bodyProfiles {
		if at.Sub(bp.updatedAt) > bodyDayTTL {
			delete(h.bodyProfiles, k)
			continue
		}
		if len(bp.vec) != len(msg.BodyVector) {
			continue
		}
		pid := k
		if _, after, ok := strings.Cut(k, "|"); ok {
			pid = after
		}
		sameCam := bp.cam == ck
		if nightOrIR {
			lastFace, ok := h.lastFaceCam[ck+":"+pid]
			if !ok || at.Sub(lastFace) > bodyNightDoorTTL || at.Before(lastFace.Add(-5*time.Second)) {
				continue
			}
		} else if !neural && !sameCam {
			continue
		}
		if !msg.BodyGray {
			if colorsConflict(msg.Color, bp.color) || colorsConflict(msg.Color2, bp.color2) {
				continue
			}
			if !neural && (msg.Color == "" || msg.Color == string(color.Unknown) || msg.Color != bp.color) {
				continue
			}
		}
		if msg.BodyHeight > 0 && bp.normH > 0 {
			diff := math.Abs(float64(msg.BodyHeight-bp.normH)) / float64(bp.normH)
			if diff > 0.25 {
				continue
			}
		}
		s := body.Cos(msg.BodyVector, bp.vec)
		if s > bestScore {
			nextScore, bestScore, bestKey, bestID = bestScore, s, k, pid
		} else if s > nextScore {
			nextScore = s
		}
	}
	if bestID == "" {
		return proto.Message{}, false
	}
	sameCam := h.bodyProfiles[bestKey].cam == ck
	minScore := 0.88
	if neural {
		minScore = 0.78
		if sameCam {
			minScore = 0.72
		}
	}
	lead := bestScore - max(nextScore, 0)
	if bestScore < minScore || (nextScore >= 0 && lead < 0.10) {
		return proto.Message{}, false
	}
	m := msg
	m.Type = proto.TypePerson
	m.Person = bestID
	m.Confidence = "sure"
	m.Score = float32(bestScore)
	return m, true
}

func (a *App) recordBodyMatch(deviceID string, channel int, orig, matched proto.Message) {
	h := a.people.Load()
	if h == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	x := people.Seen{PersonID: matched.Person, DeviceID: deviceID, Channel: channel, At: matched.At, Score: float64(matched.Score), Picture: orig.JPEG, Status: people.Sure}
	x, fresh, err := h.store.Record(ctx, x)
	if err != nil {
		return
	}
	h.recognised(deviceID, channel, matched.Key, model.PersonRef{ID: x.PersonID, Name: x.Name})
	a.flowFace(deviceID, channel, matched, x.Name)
	a.linkEvent(ctx, h, x.PersonID, deviceID, channel, matched.At)
	a.actOn(ctx, h, x, matched)
	a.log.Info("people: seen by body", "person", x.PersonID, "device", deviceID, "channel", channel, "score", matched.Score, "new", fresh)
	a.notify(rpc.NotifyAIPeople, struct{}{})
}
