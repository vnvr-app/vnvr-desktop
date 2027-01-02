package notify

import (
	"fmt"
	"slices"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Troubles of a camera: lost video and a covered or moved camera. One is told
// when it begins and once more when it is over, with how long it lasted. Lost
// video waits a little first, so a short loss is a single message.

// trouble is one that an alert was decided for.
type trouble struct {
	ev    model.Event // latest state
	to    []string
	hold  *time.Timer // the alert itself waits
	over  *time.Timer // it ended; told unless it goes on soon
	told  time.Time   // the end the alert already gave
	since time.Time
}

func isTrouble(e model.Event) bool {
	return e.Source != model.SourceAI && (e.Kind == model.EventVideoLoss || e.Kind == model.EventTamper)
}

// startTrouble follows e, whose alert was decided, to its end. It reports
// whether it also takes care of the alert. n.mu is held.
func (n *Notifier) startTrouble(e model.Event, to []string, now time.Time) bool {
	for id, t := range n.troubles {
		if now.Sub(t.since) > 48*time.Hour {
			t.stop()
			delete(n.troubles, id)
		}
	}
	t := &trouble{ev: e, to: to, since: now}
	n.troubles[e.ID] = t
	if e.Kind != model.EventVideoLoss || n.o.LossWait < 0 {
		n.troubleState(t, e)
		return false
	}
	t.hold = n.after(n.o.LossWait, func() {
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.closed || n.troubles[e.ID] != t {
			return
		}
		t.hold = nil
		if !t.ev.Cut {
			t.told = t.ev.End
		}
		n.enqueue(job{event: t.ev, to: t.to})
		n.troubleState(t, t.ev)
	})
	return true
}

// troubleState is told of every later state of a trouble. n.mu is held.
func (n *Notifier) troubleState(t *trouble, e model.Event) {
	t.ev = e
	if t.over != nil {
		t.over.Stop()
		t.over = nil
	}
	// With the device gone nobody knows whether it is over.
	if t.hold != nil || e.End.IsZero() || e.Cut {
		return
	}
	t.over = n.after(n.o.OverAfter(e.Kind), func() {
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.closed || n.troubles[e.ID] != t || t.over == nil {
			return
		}
		delete(n.troubles, e.ID)
		if t.told.Equal(t.ev.End) {
			return
		}
		ready, lt := n.readyLocked(), n.o.Now().In(n.o.Location)
		to := slices.DeleteFunc(slices.Clone(t.to), func(id string) bool { return !slices.Contains(ready, id) || n.quietLocked(id, lt) })
		if len(to) > 0 {
			n.enqueue(job{event: t.ev, to: to, over: true})
		}
	})
}

func (t *trouble) stop() {
	for _, x := range []*time.Timer{t.hold, t.over} {
		if x != nil {
			x.Stop()
		}
	}
}

// ForgetTroubles stops following the troubles of a device: its events were
// turned off or it was removed.
func (n *Notifier) ForgetTroubles(deviceID string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for id, t := range n.troubles {
		if t.ev.DeviceID == deviceID {
			t.stop()
			delete(n.troubles, id)
		}
	}
}

// Awaits reports whether the alert of event id waits for its picture.
func (n *Notifier) Awaits(id int64) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	_, ok := n.waiting[id]
	return ok
}

var troubleWords = map[string]map[string]string{
	"en": {string(model.EventVideoLoss): "Video is back", string(model.EventTamper): "Camera no longer covered or moved",
		"lasted": "Duration", "h": "%d h", "m": "%d min", "s": "%d s"},
	"vi": {string(model.EventVideoLoss): "Camera đã có hình trở lại", string(model.EventTamper): "Camera không còn bị che hoặc xoay",
		"lasted": "Kéo dài", "h": "%d giờ", "m": "%d phút", "s": "%d giây"},
}

// troubleText is the alert of a trouble, with its length once it ended.
func troubleText(lang string, e model.Event, camera, device string, over bool) string {
	text := alertText(lang, e.Kind, camera, device, e.Start.Local())
	w := troubleWords[lang]
	if over {
		text = "✅ " + w[string(e.Kind)] + text[firstLine(text):] + " – " + e.End.Local().Format(words[lang]["timefmt"])
	}
	if !e.End.IsZero() && !e.Cut {
		text += "\n" + w["lasted"] + ": " + lasted(w, e.End.Sub(e.Start))
	}
	return text
}

func firstLine(s string) int {
	for i := range s {
		if s[i] == '\n' {
			return i
		}
	}
	return len(s)
}

func lasted(w map[string]string, d time.Duration) string {
	s := max(int(d.Round(time.Second)/time.Second), 1)
	h, m := s/3600, s/60%60
	two := func(a, b string, x, y int) string {
		if y == 0 {
			return fmt.Sprintf(w[a], x)
		}
		return fmt.Sprintf(w[a]+" "+w[b], x, y)
	}
	switch {
	case h > 0:
		return two("h", "m", h, m)
	case m > 0:
		return two("m", "s", m, s%60)
	}
	return fmt.Sprintf(w["s"], s)
}
