package scan

import (
	"sort"
	"time"
)

// Range is [Start, End).
type Range struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

func (r Range) Dur() time.Duration { return r.End.Sub(r.Start) }

// Clip cuts ranges to [from, to) and drops empty ones.
func Clip(in []Range, from, to time.Time) []Range {
	var out []Range
	for _, r := range in {
		if r.Start.Before(from) {
			r.Start = from
		}
		if r.End.After(to) {
			r.End = to
		}
		if r.End.After(r.Start) {
			out = append(out, r)
		}
	}
	return out
}

// Merge sorts ranges and joins those at most gap apart.
func Merge(in []Range, gap time.Duration) []Range {
	rs := append([]Range(nil), in...)
	sort.Slice(rs, func(i, j int) bool { return rs[i].Start.Before(rs[j].Start) })
	var out []Range
	for _, r := range rs {
		if n := len(out); n > 0 && !r.Start.After(out[n-1].End.Add(gap)) {
			if r.End.After(out[n-1].End) {
				out[n-1].End = r.End
			}
			continue
		}
		out = append(out, r)
	}
	return out
}

// Subtract returns the parts of [from, to) not in covered (merged, sorted).
func Subtract(from, to time.Time, covered []Range) []Range {
	var out []Range
	cur := from
	for _, c := range Merge(covered, 0) {
		if !c.End.After(cur) {
			continue
		}
		if !c.Start.Before(to) {
			break
		}
		if c.Start.After(cur) {
			out = append(out, Range{cur, c.Start})
		}
		cur = c.End
	}
	if to.After(cur) {
		out = append(out, Range{cur, to})
	}
	return out
}

// Total is the summed length of merged ranges.
func Total(rs []Range) time.Duration {
	var d time.Duration
	for _, r := range Merge(rs, 0) {
		d += r.Dur()
	}
	return d
}
