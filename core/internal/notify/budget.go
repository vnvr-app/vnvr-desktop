package notify

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// The hourly budget of violation alerts (alerts.DefaultMaxPerHour): per
// channel and rule type, the first MaxPerHour alerts of an hour go out as
// usual; later ones are held, and when the hour is over one summary says
// how many there were. The next violation after that opens a new hour.

type budget struct {
	start time.Time
	sent  int
	held  int
	last  model.Event // the latest held one
	timer *time.Timer
}

func budgetKey(e model.Event) string {
	return fmt.Sprintf("%s:%d:%s", e.DeviceID, e.Channel, e.Raw)
}

// spend reports whether e may go out now; if not, it is held. n.mu is held.
func (n *Notifier) spend(e model.Event, max int, now time.Time) bool {
	k := budgetKey(e)
	b := n.budgets[k]
	if b == nil || now.Sub(b.start) >= time.Hour {
		if b != nil && b.timer != nil {
			b.timer.Stop()
			n.flushBudgetLocked(k, b, now)
		}
		b = &budget{start: now}
		n.budgets[k] = b
	}
	if b.sent < max {
		b.sent++
		return true
	}
	b.held++
	b.last = e
	if b.timer == nil {
		b.timer = n.after(b.start.Add(time.Hour).Sub(now), func() { n.budgetDue(k, b) })
	}
	return false
}

// budgetDue ends an hour: the held alerts go out as one summary.
func (n *Notifier) budgetDue(k string, b *budget) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed || n.budgets[k] != b {
		return
	}
	delete(n.budgets, k)
	n.flushBudgetLocked(k, b, n.o.Now())
}

// flushBudgetLocked sends the summary of b's held alerts to the providers
// ready and not quiet now. n.mu is held.
func (n *Notifier) flushBudgetLocked(_ string, b *budget, now time.Time) {
	if b.held == 0 {
		return
	}
	lt := now.In(n.o.Location)
	to := slices.DeleteFunc(n.readyLocked(), func(id string) bool { return n.quietLocked(id, lt) })
	if len(to) > 0 {
		n.enqueue(job{event: b.last, to: to, held: b.held})
	}
	b.held = 0
}

func (n *Notifier) stopBudgets() {
	for k, b := range n.budgets {
		if b.timer != nil {
			b.timer.Stop()
		}
		delete(n.budgets, k)
	}
}

// ruleWords name the rule types in alerts (the UI has its own strings).
var ruleWords = map[string]map[string]string{
	"en": {"violation": "Violation", "held": "%d more in the last hour (alert budget)",
		"line_cross": "Line crossed", "loiter": "Loitering", "parked": "Parked too long", "crowd": "Crowd",
		"no_stopping": "No stopping", "no_parking": "No parking", "wrong_way": "Wrong way", "solid_line": "Solid line crossed",
		"red_light": "Red light", "no_helmet": "No helmet", "speeding": "Speeding"},
	"vi": {"violation": "Vi phạm", "held": "Thêm %d lần trong giờ qua (đã gộp để không gửi quá nhiều)",
		"line_cross": "Vượt đường kẻ", "loiter": "Lảng vảng", "parked": "Đỗ quá lâu", "crowd": "Tụ tập đông người",
		"no_stopping": "Dừng xe nơi cấm dừng", "no_parking": "Đỗ xe nơi cấm đỗ", "wrong_way": "Đi ngược chiều", "solid_line": "Đè vạch liền",
		"red_light": "Vượt đèn đỏ", "no_helmet": "Không đội mũ bảo hiểm", "speeding": "Quá tốc độ"},
}

// eventText is the alert of e; a violation names its rule type, and a
// budget summary says how many were held.
func eventText(lang string, e model.Event, camera, device string, held int) string {
	text := alertText(lang, e.Kind, camera, device, e.Start.Local())
	if e.Kind != model.EventViolation {
		return text
	}
	w := ruleWords[lang]
	if w == nil {
		w = ruleWords["en"]
	}
	label := w["violation"]
	if r := w[e.Raw]; r != "" {
		label += ": " + r
	}
	_, rest, _ := strings.Cut(text, "\n")
	text = "🚨 " + label + "\n" + rest
	if held > 0 {
		text = "🚨 " + label + "\n" + fmt.Sprintf(w["held"], held) + "\n" + rest
	}
	return text
}
