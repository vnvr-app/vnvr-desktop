package plate

import (
	"sort"
)

// Confidence levels. Unreadable means the track's plate
// was looked for but nothing trustworthy was read: the UI says so rather
// than guessing.
const (
	High       = "high"
	Medium     = "medium"
	Low        = "low"
	Unreadable = "unreadable"
)

// Thresholds of the levels on Result.Score.
const (
	HighScore   = 0.85
	MediumScore = 0.6
	// UnreadableScore: below it the plate is reported as unreadable.
	UnreadableScore = 0.35
)

// Read is one OCR read of a track's plate.
type Read struct {
	Text  string    // as the OCR returned it
	Probs []float32 // per character of Text
	// Weight favours big, sharp plates (1 when unknown).
	Weight float64
}

// Alt is another way the plate was read.
type Alt struct {
	Text  string  `json:"text"`
	Score float64 `json:"score"`
}

// Result is a track's plate after the vote.
type Result struct {
	Text       string  // normalised; "" when unreadable
	Score      float64 // 0..1
	Confidence string  // High, Medium, Low or Unreadable
	Alts       []Alt   // at most 3
	Reads      int     // reads that took part
	Agree      int     // reads equal to Text
}

// MinChars is the least a read must have to be counted: fewer means the
// OCR saw part of a plate.
const MinChars = 6

// Vote combines a track's reads: fix each by position, keep the
// length most reads have, vote each position weighted by the character
// probability, and score the winner by its mean probability times the
// share of reads that agree with it; a read weighs its Weight times the
// square of its mean character probability. A single read is at most Medium, a
// plate that is not a civil plate's shape at most Low.
func Vote(reads []Read) Result {
	type fixed struct {
		text  string
		probs []float32
		w     float64
	}
	var rs []fixed
	for _, r := range reads {
		t := Normalize(r.Text)
		if len(t) < MinChars || len(t) != len(r.Probs) {
			continue
		}
		w := r.Weight
		if w <= 0 {
			w = 1
		}
		// A read counts as much as the OCR trusts it: the blurry reads of
		// a far-away plate must not outvote the few clear ones.
		p := meanProb(r.Probs)
		w *= p * p
		if w <= 0 {
			continue
		}
		rs = append(rs, fixed{Fix(t), r.Probs, w})
	}
	if len(rs) == 0 {
		return Result{Confidence: Unreadable, Reads: len(reads)}
	}
	// The length most (weighted) reads have; ties go to the valid shape,
	// then the longer.
	byLen := map[int]float64{}
	for _, r := range rs {
		byLen[len(r.text)] += r.w
	}
	n, best := 0, -1.0
	for l, w := range byLen {
		if w > best+1e-9 || (abs(w-best) <= 1e-9 && l > n) {
			n, best = l, w
		}
	}
	var same []fixed
	for _, r := range rs {
		if len(r.text) == n {
			same = append(same, r)
		}
	}
	text := make([]byte, n)
	var probSum float64
	for i := 0; i < n; i++ {
		score := map[byte]float64{}
		weight := map[byte]float64{}
		for _, r := range same {
			score[r.text[i]] += float64(r.probs[i]) * r.w
			weight[r.text[i]] += r.w
		}
		var c byte
		var cs float64 = -1
		for ch, s := range score {
			if s > cs || (s == cs && ch < c) {
				c, cs = ch, s
			}
		}
		text[i] = c
		// The winner's mean probability among the reads that chose it.
		probSum += cs / weight[c]
	}
	res := Result{Text: string(text), Reads: len(rs)}
	var agreeW, allW float64
	others := map[string]float64{}
	for _, r := range rs {
		allW += r.w
		if r.text == res.Text {
			res.Agree++
			agreeW += r.w
		} else {
			others[r.text] += r.w
		}
	}
	res.Score = probSum / float64(n) * agreeW / allW
	if res.Agree == 0 {
		// Every read differs from the per-position winner: it is a
		// blend nobody saw. Trust it a lot less.
		res.Score = probSum / float64(n) * 0.5
	}
	for t, w := range others {
		res.Alts = append(res.Alts, Alt{Text: t, Score: round2(w / allW)})
	}
	sort.Slice(res.Alts, func(i, j int) bool {
		if res.Alts[i].Score != res.Alts[j].Score {
			return res.Alts[i].Score > res.Alts[j].Score
		}
		return res.Alts[i].Text < res.Alts[j].Text
	})
	if len(res.Alts) > 3 {
		res.Alts = res.Alts[:3]
	}
	res.Score = round2(res.Score)
	switch {
	case res.Score >= HighScore && res.Agree >= 2:
		res.Confidence = High
	case res.Score >= MediumScore:
		res.Confidence = Medium
	default:
		res.Confidence = Low
	}
	if !Valid(res.Text) && res.Confidence != Low {
		res.Confidence = Low
	}
	if res.Score < UnreadableScore {
		// Too unsure to show as a plate: say it could not be read, but
		// keep the guess as an alternative so a fuzzy search still finds
		// it.
		res.Alts = append([]Alt{{Text: res.Text, Score: res.Score}}, res.Alts...)
		if len(res.Alts) > 3 {
			res.Alts = res.Alts[:3]
		}
		res.Text, res.Confidence = "", Unreadable
	}
	return res
}

func meanProb(p []float32) float64 {
	if len(p) == 0 {
		return 0
	}
	var s float64
	for _, v := range p {
		s += float64(v)
	}
	return s / float64(len(p))
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

func round2(x float64) float64 { return float64(int(x*100+0.5)) / 100 }
