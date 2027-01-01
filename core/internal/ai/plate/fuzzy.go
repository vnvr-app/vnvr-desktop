package plate

import (
	"math"
	"strings"
)

// Search modes.
const (
	ModeExact  = "exact"  // the normalised plate equals the query
	ModePrefix = "prefix" // the plate starts with the query ("51F")
	ModeFuzzy  = "fuzzy"  // weighted edit distance ≤ MaxDistance (default)
	// ModePattern: "?" is one character, "*" any number ("27H*", "*2222").
	ModePattern = "pattern"
	// ModeAll matches every read plate: a search by plate class or colour
	// alone ("every red plate today"), with no text.
	ModeAll = "all"
)

// Costs of the weighted edit distance.
const (
	CostConfusable = 0.3
	CostOther      = 1.0
	CostIndel      = 0.8
	// MaxDistance is a fuzzy match's default limit: one wrong character,
	// or a few look-alikes.
	MaxDistance = 1.0
)

// Kinds of an edit.
const (
	EditConfusable = "confusable" // a look-alike was read: "1↔7"
	EditOther      = "other"      // another character was read: "1≠3"
	EditInsert     = "insert"     // the plate has a character the query has not
	EditDelete     = "delete"     // the plate lacks a character of the query
)

// Edit is one difference between the query and a plate. Pos is the
// 0-based position in the query (for an insert: before which query
// character). Want is the query's character, Got the plate's; one is empty
// for an insert or a delete.
type Edit struct {
	Pos  int    `json:"pos"`
	Want string `json:"want,omitempty"`
	Got  string `json:"got,omitempty"`
	Kind string `json:"kind"`
}

// Match explains why a plate is a result: the mode it matched in, the
// weighted distance (0 for exact and prefix) and the edits, so the UI can
// say "Sai 1 ký tự (1≠3)" or "Nhầm nhẹ 1↔7".
type Match struct {
	Mode     string  `json:"mode"`
	Distance float64 `json:"distance"`
	Edits    []Edit  `json:"edits,omitempty"`
	// Alt is set when an alternative read matched, not the voted plate.
	Alt string `json:"alt,omitempty"`
}

// confusable groups: characters inside one group are look-alikes.
var confusableGroups = []string{"0DQOU", "17IT", "2Z", "5S", "6G", "8B3", "4A"}

var confusable = func() map[[2]byte]bool {
	m := map[[2]byte]bool{}
	for _, g := range confusableGroups {
		for i := 0; i < len(g); i++ {
			for j := 0; j < len(g); j++ {
				if i != j {
					m[[2]byte{g[i], g[j]}] = true
				}
			}
		}
	}
	return m
}()

// Confusable reports whether OCR easily reads a as b.
func Confusable(a, b byte) bool { return confusable[[2]byte{a, b}] }

func subCost(a, b byte) float64 {
	switch {
	case a == b:
		return 0
	case Confusable(a, b):
		return CostConfusable
	}
	return CostOther
}

// Distance is the weighted edit distance from want (the query) to got (a
// plate), with the edits of one cheapest path. Both are normalised.
func Distance(want, got string) (float64, []Edit) {
	n, m := len(want), len(got)
	d := make([][]float64, n+1)
	for i := range d {
		d[i] = make([]float64, m+1)
		d[i][0] = float64(i) * CostIndel
	}
	for j := 0; j <= m; j++ {
		d[0][j] = float64(j) * CostIndel
	}
	for i := 1; i <= n; i++ {
		for j := 1; j <= m; j++ {
			d[i][j] = min(d[i-1][j-1]+subCost(want[i-1], got[j-1]),
				d[i-1][j]+CostIndel, d[i][j-1]+CostIndel)
		}
	}
	// Walk back for the edits (substitutions first, so "1≠3" is preferred
	// to a delete plus an insert of the same cost).
	var edits []Edit
	i, j := n, m
	const eps = 1e-9
	for i > 0 || j > 0 {
		switch {
		case i > 0 && j > 0 && math.Abs(d[i][j]-(d[i-1][j-1]+subCost(want[i-1], got[j-1]))) < eps:
			if want[i-1] != got[j-1] {
				kind := EditOther
				if Confusable(want[i-1], got[j-1]) {
					kind = EditConfusable
				}
				edits = append(edits, Edit{Pos: i - 1, Want: want[i-1 : i], Got: got[j-1 : j], Kind: kind})
			}
			i, j = i-1, j-1
		case i > 0 && math.Abs(d[i][j]-(d[i-1][j]+CostIndel)) < eps:
			edits = append(edits, Edit{Pos: i - 1, Want: want[i-1 : i], Kind: EditDelete})
			i--
		default:
			edits = append(edits, Edit{Pos: i, Got: got[j-1 : j], Kind: EditInsert})
			j--
		}
	}
	for a, b := 0, len(edits)-1; a < b; a, b = a+1, b-1 {
		edits[a], edits[b] = edits[b], edits[a]
	}
	return math.Round(d[n][m]*100) / 100, edits
}

// Query is a plate search.
type Query struct {
	Text string // as the user typed it; normalised by Check
	Mode string // ModeExact, ModePrefix, ModeFuzzy (default), ModePattern
	// MaxDistance limits fuzzy matches (0: MaxDistance; at most 2).
	MaxDistance float64
}

// normalizePattern is Normalize that keeps ? and *.
func normalizePattern(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '?' || r == '*' {
			b.WriteRune(r)
		} else {
			b.WriteString(Normalize(string(r)))
		}
	}
	return b.String()
}

// Check normalises q and fills its defaults; it reports whether q can
// match anything.
func (q *Query) Check() bool {
	if q.Mode == "" || q.Mode == "near" {
		q.Mode = ModeFuzzy
	}
	if q.Mode == ModePattern {
		q.Text = normalizePattern(q.Text)
	} else {
		q.Text = Normalize(q.Text)
	}
	if q.MaxDistance <= 0 {
		q.MaxDistance = MaxDistance
	}
	q.MaxDistance = min(q.MaxDistance, 2)
	switch q.Mode {
	case ModeExact, ModePrefix, ModeFuzzy:
		return len(q.Text) >= 2
	case ModePattern:
		return len(strings.Trim(q.Text, "*?")) >= 2
	case ModeAll:
		q.Text = ""
		return true
	}
	return false
}

// MatchText matches one stored plate (normalised) against a checked query.
func (q Query) MatchText(text string) (Match, bool) {
	if text == "" {
		return Match{}, false
	}
	switch q.Mode {
	case ModeExact:
		return Match{Mode: ModeExact}, text == q.Text
	case ModePrefix:
		return Match{Mode: ModePrefix}, strings.HasPrefix(text, q.Text)
	case ModePattern:
		return Match{Mode: ModePattern}, globMatch(q.Text, text)
	case ModeAll:
		return Match{Mode: ModeAll}, true
	}
	if text == q.Text {
		return Match{Mode: ModeExact}, true
	}
	// A query much shorter or longer than the plate cannot be within the
	// limit: skip the table.
	if math.Abs(float64(len(text)-len(q.Text)))*CostIndel > q.MaxDistance {
		return Match{}, false
	}
	dist, edits := Distance(q.Text, text)
	if dist > q.MaxDistance+1e-9 {
		return Match{}, false
	}
	return Match{Mode: ModeFuzzy, Distance: dist, Edits: edits}, true
}

// MatchPlate matches the voted plate, then its alternative reads, and
// returns the closest match.
func (q Query) MatchPlate(text string, alts []string) (Match, bool) {
	best, ok := q.MatchText(text)
	for _, a := range alts {
		m, aok := q.MatchText(a)
		if aok && (!ok || m.Distance < best.Distance) {
			m.Alt = a
			best, ok = m, true
		}
	}
	return best, ok
}

// globMatch matches "?" (one character) and "*" (any run).
func globMatch(p, s string) bool {
	if p == "" {
		return s == ""
	}
	switch p[0] {
	case '*':
		for i := 0; i <= len(s); i++ {
			if globMatch(p[1:], s[i:]) {
				return true
			}
		}
		return false
	case '?':
		return s != "" && globMatch(p[1:], s[1:])
	}
	return s != "" && s[0] == p[0] && globMatch(p[1:], s[1:])
}
