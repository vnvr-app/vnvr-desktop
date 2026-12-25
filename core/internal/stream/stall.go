package stream

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

// A recorder whose camera drops off its network for a few seconds keeps the
// RTSP session open but never sends video on it again (seen on a Dahua NVR,
// 2026-12-22). go2rtc does not notice, because the session still carries
// other packets, and gives everybody who opens the stream later the same
// dead source. So the video bytes of every live stream in use are watched
// here, and a silent one is opened afresh.

// ErrStalled ends a Record or MSE whose source went silent and was replaced.
var ErrStalled = errors.New("stream: no video from the camera, reconnecting")

const (
	stallPoll = 2 * time.Second
	// stallAfter without a video byte, a stream is opened again; a camera
	// sends a frame every fraction of a second.
	stallAfter = 8 * time.Second
	// stallMax between two tries while the camera stays away.
	stallMax = 2 * time.Minute
	// stallSteady times stallAfter: video must flow this long before the
	// next silence is answered quickly again.
	stallSteady = 4
)

// stallWatch is the state of the watch.
type stallWatch struct {
	mu      sync.Mutex
	live    func(name string) bool
	on      func(name string)
	readers map[string]map[*reader]struct{}
	after   time.Duration // tests; 0: stallAfter
	poll    time.Duration
}

type reader struct{ cancel context.CancelCauseFunc }

// WatchStalls opens silent live streams again. live says whether a stream
// is one that never goes quiet by itself (a playback ends); on is told when
// one was replaced, so its viewers can be sent to the new source. Call it
// before Start.
func (s *Sidecar) WatchStalls(live func(name string) bool, on func(name string)) {
	s.stall.mu.Lock()
	s.stall.live, s.stall.on = live, on
	s.stall.mu.Unlock()
}

// reading ties ctx to stream name: it is cancelled with ErrStalled when the
// stream is replaced. Call done at the end.
func (w *stallWatch) reading(ctx context.Context, name string) (_ context.Context, done func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	r := &reader{cancel}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.readers == nil {
		w.readers = map[string]map[*reader]struct{}{}
	}
	if w.readers[name] == nil {
		w.readers[name] = map[*reader]struct{}{}
	}
	w.readers[name][r] = struct{}{}
	return ctx, func() {
		w.mu.Lock()
		delete(w.readers[name], r)
		if len(w.readers[name]) == 0 {
			delete(w.readers, name)
		}
		w.mu.Unlock()
		cancel(nil)
	}
}

// videoBytes sums the video received by a stream's sources. used is false
// while nobody watches or no source is connected.
func videoBytes(raw json.RawMessage) (n int64, used bool) {
	var st struct {
		Producers []struct {
			Receivers []struct {
				Codec struct {
					Type string `json:"codec_type"`
				} `json:"codec"`
				Bytes int64 `json:"bytes"`
			} `json:"receivers"`
		} `json:"producers"`
		Consumers []json.RawMessage `json:"consumers"`
	}
	if json.Unmarshal(raw, &st) != nil || len(st.Consumers) == 0 {
		return 0, false
	}
	for _, p := range st.Producers {
		for _, r := range p.Receivers {
			if strings.EqualFold(r.Codec.Type, "video") {
				n += r.Bytes
				used = true
			}
		}
	}
	return n, used
}

type stallState struct {
	bytes int64
	since time.Time     // of the last new byte (or the last try)
	flow  time.Time     // of the first byte since the last try
	wait  time.Duration // before the next try
}

// next reports whether a stream with n video bytes now has been silent for
// too long.
func (st *stallState) next(n int64, now time.Time, after time.Duration) bool {
	if st.since.IsZero() || n != st.bytes {
		if n > 0 && n != st.bytes {
			if st.flow.IsZero() {
				st.flow = now
			}
			// A source that dies again and again after a few seconds must
			// not be opened more and more often.
			if now.Sub(st.flow) >= stallSteady*after {
				st.wait = after
			}
		}
		if st.wait == 0 {
			st.wait = after
		}
		st.bytes, st.since = n, now
		return false
	}
	if now.Sub(st.since) < st.wait {
		return false
	}
	st.since, st.bytes, st.flow = now, 0, time.Time{}
	st.wait = min(st.wait*2, stallMax)
	return true
}

func (s *Sidecar) watchStalls() {
	s.stall.mu.Lock()
	live, on, after, poll := s.stall.live, s.stall.on, s.stall.after, s.stall.poll
	s.stall.mu.Unlock()
	if live == nil {
		return
	}
	if after <= 0 {
		after, poll = stallAfter, stallPoll
	}
	seen := map[string]*stallState{}
	t := time.NewTicker(poll)
	defer t.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-t.C:
		}
		api, err := s.client()
		if err != nil {
			clear(seen) // go2rtc is restarting
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		list, err := api.list(ctx)
		cancel()
		if err != nil {
			continue
		}
		now := time.Now()
		for name := range seen {
			if _, ok := list[name]; !ok {
				delete(seen, name)
			}
		}
		for name, raw := range list {
			n, used := videoBytes(raw)
			if !used || !live(name) {
				delete(seen, name)
				continue
			}
			st := seen[name]
			if st == nil {
				st = &stallState{}
				seen[name] = st
			}
			if !st.next(n, now, after) {
				continue
			}
			s.log.Warn("no video on a live stream, opening it again", "stream", name, "next", st.wait)
			if s.replace(api, name) && on != nil {
				on(name)
			}
		}
	}
}

// replace gives a stream a new source connection and ends what read the old
// one here (Record, MSE).
func (s *Sidecar) replace(api *apiClient, name string) bool {
	s.mu.Lock()
	src, ok := s.active[name]
	s.mu.Unlock()
	if !ok {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := api.delete(ctx, name); err != nil {
		return false
	}
	if err := api.put(ctx, name, src); err != nil {
		s.log.Warn("stream not opened again", "stream", name, "err", err)
		return false
	}
	s.stall.mu.Lock()
	for r := range s.stall.readers[name] {
		r.cancel(ErrStalled)
	}
	s.stall.mu.Unlock()
	return true
}
