package offsite

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/recorder"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// How clips are cut. A long event is sent in parts while it goes on: what
// has left the computer is safe even if the computer is taken away.
const (
	before   = recorder.DefaultPreSeconds * time.Second
	after    = recorder.DefaultPostSeconds * time.Second
	joinGap  = 5 * time.Second
	partLen  = time.Minute
	maxEvent = 30 * time.Minute
	// settle is how far the recorder's files may lag behind the clock.
	settle = 15 * time.Second
	// lookBack is how late an event may be told.
	lookBack = 2 * time.Hour
)

// plan is how far the events and recordings have been looked at.
type plan struct {
	// Since is when sending was turned on (Unix milliseconds, as the rest).
	Since int64 `json:"since"`
	// Covered is the end of the last clip, by channel.
	Covered map[string]int64 `json:"covered,omitempty"`
	// Files is the time up to which ended recording files were queued.
	Files int64 `json:"files,omitempty"`
}

func (s *Service) savePlan(ctx context.Context, p plan) error {
	b, _ := json.Marshal(p)
	return s.o.Store.SetSetting(ctx, keyPlan, string(b))
}

func camKey(c Camera) string { return c.DeviceID + "|" + strconv.Itoa(c.Channel) }

// window is a stretch of time worth a clip.
type window struct {
	from, to time.Time
	kinds    []string
	open     bool // may still grow
}

// windows joins events of one channel (oldest first) into stretches.
func windows(events []model.Event, now time.Time) []window {
	var out []window
	for _, e := range events {
		end, open := e.End, false
		if end.IsZero() {
			end, open = now, true
		}
		if last := e.Start.Add(maxEvent); end.After(last) {
			end, open = last, false
		}
		w := window{from: e.Start.Add(-before), to: end.Add(after), kinds: []string{string(e.Kind)}, open: open}
		if n := len(out) - 1; n >= 0 && !w.from.After(out[n].to.Add(joinGap)) {
			l := &out[n]
			if w.to.After(l.to) {
				l.to = w.to
			}
			l.open = l.open || w.open
			if !slices.Contains(l.kinds, w.kinds[0]) {
				l.kinds = append(l.kinds, w.kinds[0])
			}
			continue
		}
		out = append(out, w)
	}
	return out
}

// parts cuts what is ready of w after covered into clips.
func (w window) parts(covered, now time.Time) []window {
	from := w.from
	if covered.After(from) {
		from = covered
	}
	ready := now.Add(-settle)
	closed := !w.open && !w.to.Add(joinGap).After(ready)
	var out []window
	for {
		left := w.to.Sub(from)
		if closed && left <= partLen*3/2 {
			// A second or two more is not worth a file of its own.
			if left > 2*time.Second || len(out) == 0 && !covered.After(w.from) && left > 0 {
				out = append(out, window{from: from, to: w.to, kinds: w.kinds})
			}
			return out
		}
		to := from.Add(partLen)
		if to.After(ready) || to.After(w.to) {
			return out
		}
		out = append(out, window{from: from, to: to, kinds: w.kinds})
		from = to
	}
}

// Plan queues what has become ready since the last time.
func (s *Service) Plan(ctx context.Context) error {
	s.planMu.Lock()
	defer s.planMu.Unlock()
	c := s.Config(ctx)
	if !c.Enabled {
		return nil
	}
	_, tgt, err := s.dest(c)
	if err != nil {
		// Without the connection its account is unknown; what was recorded
		// meanwhile is queued when it is back.
		return nil
	}
	me, err := s.o.Install()
	if err != nil {
		return err
	}
	now := s.o.Now()
	var p plan
	if v, err := s.o.Store.GetSetting(ctx, keyPlan); err == nil {
		_ = json.Unmarshal([]byte(v), &p)
	}
	if p.Since == 0 || p.Since > now.UnixMilli() {
		p = plan{Since: now.UnixMilli()}
	}
	before, _ := json.Marshal(p)
	names, err := s.o.Cameras(ctx)
	if err != nil {
		return err
	}
	added := 0
	if len(c.Groups) > 0 {
		n, err := s.planClips(ctx, c, &p, now, me, tgt, names)
		if err != nil {
			return err
		}
		added += n
	}
	if c.Everyday {
		n, err := s.planFiles(ctx, c, &p, now, me, tgt, names)
		if err != nil {
			return err
		}
		added += n
	} else {
		p.Files = now.UnixMilli()
	}
	if b, _ := json.Marshal(p); string(b) != string(before) {
		if err := s.savePlan(ctx, p); err != nil {
			return err
		}
	}
	if added > 0 {
		s.newWork()
		s.changed(true)
	}
	return nil
}

func (s *Service) planClips(ctx context.Context, c Config, p *plan, now time.Time, me, tgt string, names map[Camera]string) (int, error) {
	if p.Covered == nil {
		p.Covered = map[string]int64{}
	}
	covered := func(cam Camera) time.Time { return time.UnixMilli(max(p.Covered[camKey(cam)], p.Since)) }
	oldest := now
	for cam := range names {
		if t := covered(cam); c.wants(cam.DeviceID, cam.Channel) && t.Before(oldest) {
			oldest = t
		}
	}
	events, err := s.o.Store.ListEvents(ctx, store.EventQuery{From: oldest.Add(-maxEvent - after), To: now.Add(time.Minute)})
	if err != nil {
		return 0, err
	}
	slices.Reverse(events)
	by := map[Camera][]model.Event{}
	for _, e := range events {
		cam := Camera{e.DeviceID, e.Channel}
		if _, ok := names[cam]; ok && c.wants(e.DeviceID, e.Channel) && slices.Contains(c.Groups, groups[e.Kind]) && c.open(e.Start) {
			by[cam] = append(by[cam], e)
		}
	}
	added := 0
	for cam, name := range names {
		if !c.wants(cam.DeviceID, cam.Channel) {
			continue
		}
		at, waits := covered(cam), false
		for _, w := range windows(by[cam], now) {
			if !w.to.After(at) {
				continue
			}
			for _, x := range w.parts(at, now) {
				ok, err := s.add(ctx, File{Install: me, Kind: KindClip, DeviceID: cam.DeviceID, Channel: cam.Channel, Camera: name,
					Label: strings.Join(x.kinds, ","), Start: x.from, End: x.to}, tgt)
				if err != nil {
					return added, err
				}
				if ok {
					added++
				}
				at = x.to
			}
			if w.open || w.to.Add(joinGap+settle).After(now) {
				waits = true
			} else if w.to.After(at) {
				at = w.to
			}
		}
		// Keep the search short when nothing happens for weeks.
		if t := now.Add(-lookBack); !waits && at.Before(t) {
			at = t
		}
		if at.After(covered(cam)) {
			p.Covered[camKey(cam)] = at.UnixMilli()
		}
	}
	for k := range p.Covered {
		id, n, _ := strings.Cut(k, "|")
		ch, _ := strconv.Atoi(n)
		if _, ok := names[Camera{id, ch}]; !ok {
			delete(p.Covered, k)
		}
	}
	return added, nil
}

func (s *Service) planFiles(ctx context.Context, c Config, p *plan, now time.Time, me, tgt string, names map[Camera]string) (int, error) {
	from := time.UnixMilli(max(p.Files, p.Since))
	// The recorder writes a file's end every few seconds: one not written to
	// for a while is complete.
	done := now.Add(-45 * time.Second)
	list, err := s.o.Store.ListRecordings(ctx, store.RecordingQuery{From: from, To: now})
	if err != nil {
		return 0, err
	}
	next, added := done, 0
	for _, r := range list {
		if r.End.After(done) {
			continue // still written: its end moves on past next
		}
		cam := Camera{r.DeviceID, r.Channel}
		name, ok := names[cam]
		if !ok || !c.wants(r.DeviceID, r.Channel) || !c.open(r.Start) {
			continue
		}
		ok, err := s.add(ctx, File{Install: me, Kind: KindRecording, DeviceID: cam.DeviceID, Channel: cam.Channel, Camera: name,
			Label: "recording", Start: r.Start, End: r.End}, tgt)
		if err != nil {
			return added, err
		}
		if ok {
			added++
		}
	}
	p.Files = next.UnixMilli()
	return added, nil
}
