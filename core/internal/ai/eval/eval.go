// Package eval scores line counting against hand-labelled test videos.
//
// A clip file (testdata/*.json) names a video under the samples folder, the
// span that was labelled, one counting line and every crossing a person saw:
// time, class and direction. The videos themselves are never in the
// repository. vnvr-ai-eval runs the pipeline on each video and calls Score
// with what it counted.
package eval

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

// Clip is one labelled video.
type Clip struct {
	Name    string `json:"clip"`
	Video   string `json:"video"` // relative to the samples folder
	Source  string `json:"source"`
	Licence string `json:"licence"`
	// Set groups clips of one scene or light; results are summed per set.
	Set   string `json:"set"`
	Light string `json:"light"` // "day" or "night"
	// Span is the labelled part, in seconds from the start of the video.
	Span      [2]float64 `json:"span"`
	Line      zone.Zone  `json:"line"`
	Crossings []Crossing `json:"crossings"`
}

// Crossing is one object crossing the line.
type Crossing struct {
	T     float64 `json:"t"` // seconds from the start of the video
	Class string  `json:"class"`
	Dir   string  `json:"dir"` // "in" or "out"
	// Along is where on the line (0 at A, 1 at B); labels only, for tools.
	Along float64 `json:"along,omitempty"`
}

// Load reads every clip file in dir, sorted by name.
func Load(dir string) ([]Clip, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	var out []Clip
	for _, n := range names {
		b, err := os.ReadFile(n)
		if err != nil {
			return nil, err
		}
		var c Clip
		if err := json.Unmarshal(b, &c); err != nil {
			return nil, fmt.Errorf("%s: %w", n, err)
		}
		if err := c.check(); err != nil {
			return nil, fmt.Errorf("%s: %w", n, err)
		}
		out = append(out, c)
	}
	return out, nil
}

func (c *Clip) check() error {
	if c.Name == "" || c.Video == "" || c.Set == "" {
		return fmt.Errorf("clip, video and set are needed")
	}
	if c.Line.Type != zone.TypeLine || len(c.Line.Points) != 2 {
		return fmt.Errorf("line must be a zone of type %q with two points", zone.TypeLine)
	}
	if c.Span[1] <= c.Span[0] {
		return fmt.Errorf("span %v is empty", c.Span)
	}
	for i, x := range c.Crossings {
		if x.Dir != "in" && x.Dir != "out" {
			return fmt.Errorf("crossing %d: dir %q", i, x.Dir)
		}
		if Group(x.Class) == "" {
			return fmt.Errorf("crossing %d: class %q", i, x.Class)
		}
	}
	return nil
}

// Groups are what is scored: cars (with buses and trucks, which a small
// model mixes up with cars), two-wheelers, people.
var Groups = []string{"car", "motorcycle", "person"}

// Group maps a class to its scored group ("" for classes not scored).
func Group(class string) string {
	switch class {
	case "car", "truck", "bus":
		return "car"
	case "motorcycle", "bicycle":
		return "motorcycle"
	case "person":
		return "person"
	}
	return ""
}

// Tally is the score of one group (or of all vehicles) on some clips.
type Tally struct {
	Labels, Counted, Matched int
}

// Add sums two tallies.
func (t Tally) Add(o Tally) Tally {
	return Tally{t.Labels + o.Labels, t.Counted + o.Counted, t.Matched + o.Matched}
}

// Precision is the share of counted crossings that match a label.
func (t Tally) Precision() float64 { return ratio(t.Matched, t.Counted) }

// Recall is the share of labels that were counted.
func (t Tally) Recall() float64 { return ratio(t.Matched, t.Labels) }

// CountError is (counted - labels) / labels: what a person reading the
// counter would see, misses and extras cancelling out.
func (t Tally) CountError() float64 {
	if t.Labels == 0 {
		return math.NaN()
	}
	return float64(t.Counted-t.Labels) / float64(t.Labels)
}

func ratio(a, b int) float64 {
	if b == 0 {
		return math.NaN()
	}
	return float64(a) / float64(b)
}

// Result is the score of one clip.
type Result struct {
	Clip  string
	Set   string
	By    map[string]Tally // per group
	Any   Tally            // every vehicle, class ignored: tracking alone
	Extra []Crossing       // counted, matched no label
	Miss  []Crossing       // labelled, not counted
}

// Tolerance is how far in time a counted crossing may be from its label.
const Tolerance = 1.0

// Score matches counted crossings with the clip's labels: same direction,
// same group, at most Tolerance seconds apart, nearest first. Counted
// crossings outside the labelled span (with Tolerance) are left out.
func Score(c Clip, counted []Crossing) Result {
	r := Result{Clip: c.Name, Set: c.Set, By: map[string]Tally{}}
	var in []Crossing
	for _, x := range counted {
		if Group(x.Class) == "" || x.T < c.Span[0]-Tolerance || x.T > c.Span[1]+Tolerance {
			continue
		}
		in = append(in, x)
	}
	// Matched by group.
	usedL, usedC := match(c.Crossings, in, true)
	for i, l := range c.Crossings {
		g := Group(l.Class)
		t := r.By[g]
		t.Labels++
		if usedL[i] {
			t.Matched++
		} else {
			r.Miss = append(r.Miss, l)
		}
		r.By[g] = t
	}
	for j, x := range in {
		g := Group(x.Class)
		t := r.By[g]
		t.Counted++
		r.By[g] = t
		if !usedC[j] {
			r.Extra = append(r.Extra, x)
		}
	}
	// Vehicles, class ignored.
	var lv, cv []Crossing
	for _, l := range c.Crossings {
		if Group(l.Class) != "person" {
			lv = append(lv, l)
		}
	}
	for _, x := range in {
		if Group(x.Class) != "person" {
			cv = append(cv, x)
		}
	}
	ul, _ := match(lv, cv, false)
	r.Any = Tally{Labels: len(lv), Counted: len(cv)}
	for _, u := range ul {
		if u {
			r.Any.Matched++
		}
	}
	return r
}

// match pairs labels and counted crossings greedily, nearest in time first.
func match(labels, counted []Crossing, byGroup bool) (usedL, usedC []bool) {
	type pair struct {
		i, j int
		dt   float64
	}
	var ps []pair
	for i, l := range labels {
		for j, x := range counted {
			if l.Dir != x.Dir || (byGroup && Group(l.Class) != Group(x.Class)) {
				continue
			}
			if dt := math.Abs(l.T - x.T); dt <= Tolerance {
				ps = append(ps, pair{i, j, dt})
			}
		}
	}
	sort.SliceStable(ps, func(a, b int) bool { return ps[a].dt < ps[b].dt })
	usedL, usedC = make([]bool, len(labels)), make([]bool, len(counted))
	for _, p := range ps {
		if usedL[p.i] || usedC[p.j] {
			continue
		}
		usedL[p.i], usedC[p.j] = true, true
	}
	return usedL, usedC
}

// Report is a markdown table of results, summed per set and over all.
func Report(title string, rs []Result) string {
	var b strings.Builder
	fmt.Fprintf(&b, "### %s\n\n", title)
	b.WriteString("| Bộ | Nhóm | Thật | Đếm | Khớp | Precision | Recall | Sai số đếm |\n|---|---|---|---|---|---|---|---|\n")
	sets := map[string][]Result{}
	var order []string
	for _, r := range rs {
		if _, ok := sets[r.Set]; !ok {
			order = append(order, r.Set)
		}
		sets[r.Set] = append(sets[r.Set], r)
	}
	row := func(set, g string, t Tally) {
		if t.Labels == 0 && t.Counted == 0 {
			return
		}
		fmt.Fprintf(&b, "| %s | %s | %d | %d | %d | %s | %s | %s |\n", set, g, t.Labels, t.Counted, t.Matched,
			pct(t.Precision()), pct(t.Recall()), signed(t.CountError()))
	}
	all := map[string]Tally{}
	var allAny Tally
	for _, s := range order {
		sum := map[string]Tally{}
		var any Tally
		for _, r := range sets[s] {
			for g, t := range r.By {
				sum[g] = sum[g].Add(t)
				all[g] = all[g].Add(t)
			}
			any = any.Add(r.Any)
			allAny = allAny.Add(r.Any)
		}
		for _, g := range Groups {
			row(s, g, sum[g])
		}
		row(s, "xe (bỏ qua lớp)", any)
	}
	if len(order) > 1 {
		for _, g := range Groups {
			row("**tất cả**", g, all[g])
		}
		row("**tất cả**", "xe (bỏ qua lớp)", allAny)
	}
	b.WriteString("\n<details><summary>Từng đoạn</summary>\n\n| Đoạn | Ô tô thật/đếm | Xe máy thật/đếm | Người thật/đếm | Thiếu | Thừa |\n|---|---|---|---|---|---|\n")
	for _, r := range rs {
		c, m, p := r.By["car"], r.By["motorcycle"], r.By["person"]
		fmt.Fprintf(&b, "| %s | %d/%d | %d/%d | %d/%d | %d | %d |\n", r.Clip, c.Labels, c.Counted, m.Labels, m.Counted,
			p.Labels, p.Counted, len(r.Miss), len(r.Extra))
	}
	b.WriteString("\n</details>\n")
	return b.String()
}

func pct(f float64) string {
	if math.IsNaN(f) {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", 100*f)
}

func signed(f float64) string {
	if math.IsNaN(f) {
		return "—"
	}
	return fmt.Sprintf("%+.1f%%", 100*f)
}
