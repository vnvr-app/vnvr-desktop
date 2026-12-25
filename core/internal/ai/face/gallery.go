package face

import "sort"

// Person is somebody enrolled, with the vectors of their pictures.
type Person struct {
	ID      string
	Name    string
	Vectors []Vector
	// Not are faces the user said are not this person: somebody who looks
	// alike and keeps walking past is then left out.
	Not []Vector
}

// Gallery is the memory of enrolled people. Vectors of different models do
// not compare: changing the model means enrolling from the pictures again.
type Gallery struct{ People []Person }

// Match compares one face with everybody enrolled.
type Match struct {
	ID    string // the most similar person
	Score float64
	Next  float64 // the second most similar person's score (-1: nobody else)
}

// topK: a person's score is the mean of their best few pictures, so one odd
// picture (blurred, somebody else's face) does not decide alone.
const topK = 3

// Best returns the most similar person; ok is false with an empty gallery.
func (g *Gallery) Best(v Vector) (Match, bool) {
	m := Match{Score: -1, Next: -1}
	for _, p := range g.People {
		s, ok := p.score(v)
		if !ok || p.ruledOut(v, s) {
			continue
		}
		if s > m.Score {
			m.ID, m.Next, m.Score = p.ID, m.Score, s
		} else if s > m.Next {
			m.Next = s
		}
	}
	return m, m.ID != ""
}

// ruledOut: v is clearly more like a face that is not p than like p.
func (p Person) ruledOut(v Vector, score float64) bool {
	for _, n := range p.Not {
		if len(n) == len(v) && v.Cos(n) > score+0.05 {
			return true
		}
	}
	return false
}

func (p Person) score(v Vector) (float64, bool) {
	var s []float64
	for _, x := range p.Vectors {
		if len(x) == len(v) {
			s = append(s, v.Cos(x))
		}
	}
	if len(s) == 0 {
		return 0, false
	}
	sort.Sort(sort.Reverse(sort.Float64Slice(s)))
	s = s[:min(topK, len(s))]
	var t float64
	for _, x := range s {
		t += x
	}
	return t / float64(len(s)), true
}

// AlikePeople returns pairs whose pictures look alike at score or above:
// the user is told when enrolling, because these are the likely mix-ups.
func (g *Gallery) AlikePeople(score float64) [][2]string {
	var out [][2]string
	for i, a := range g.People {
		for _, b := range g.People[i+1:] {
			best := -1.0
			for _, v := range b.Vectors {
				if s, ok := a.score(v); ok {
					best = max(best, s)
				}
			}
			if best >= score {
				out = append(out, [2]string{a.ID, b.ID})
			}
		}
	}
	return out
}

// Level is how sure the answer is.
type Level int

const (
	None  Level = iota // no enrolled person
	Maybe              // looks like somebody: ask the user, send nothing
	Sure               // may be announced by name
)

func (l Level) String() string { return [...]string{"none", "maybe", "sure"}[l] }

// Rule decides from the faces of one person walking past (one track).
type Rule struct {
	Sure   float64 // mean score needed to name somebody
	Maybe  float64 // mean score for "looks like"
	Margin float64 // lead over the next person, for Sure
	Faces  int     // faces that must agree, for Sure
}

// Answer is the result for one track.
type Answer struct {
	Level Level
	ID    string
	Score float64
	Faces int // faces that agree
}

// Vote is one track's faces so far.
type Vote struct{ ms []Match }

// Add counts one face.
func (v *Vote) Add(m Match) { v.ms = append(v.ms, m) }

// Decide applies the rule. The person most faces point to wins, and must
// have most of all faces, not only of the good ones.
func (v *Vote) Decide(r Rule) Answer {
	type sum struct {
		n           int
		score, lead float64
	}
	by := map[string]*sum{}
	for _, m := range v.ms {
		if m.Score < r.Maybe {
			continue
		}
		s := by[m.ID]
		if s == nil {
			s = &sum{}
			by[m.ID] = s
		}
		s.n++
		s.score += m.Score
		s.lead += m.Score - max(m.Next, 0)
	}
	var id string
	var best sum
	for k, s := range by {
		if s.n > best.n || s.n == best.n && (s.score > best.score || s.score == best.score && k < id) {
			id, best = k, *s
		}
	}
	if best.n == 0 {
		return Answer{}
	}
	n := float64(best.n)
	a := Answer{Level: Maybe, ID: id, Score: best.score / n, Faces: best.n}
	if best.n >= max(r.Faces, 1) && 2*best.n > len(v.ms) && a.Score >= r.Sure && best.lead/n >= r.Margin {
		a.Level = Sure
	}
	return a
}
