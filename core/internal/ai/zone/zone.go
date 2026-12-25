// Package zone holds a channel's detection filter: which classes count, how sensitive the tracker is, and the polygons a
// track's bottom-centre must be in. It has no dependencies so both the core
// (settings, validation) and vnvr-ai (filtering after the tracker) use it.
package zone

import (
	"errors"
	"fmt"
	"math"
	"regexp"
)

const (
	// MaxZones is the most polygons one channel may have.
	MaxZones = 4
	// MaxLines is the most counting lines one channel may have, besides
	// its polygons.
	MaxLines = 4
	// minLine is the shortest line, as a fraction of the frame.
	minLine = 0.02
	// MaxPoints is the most corners one polygon may have.
	MaxPoints = 12
	// MaxClasses bounds the class list.
	MaxClasses = 32
	// MaxCooldown is the longest AI cooldown, in seconds.
	MaxCooldown = 3600
	maxName     = 40
)

// Sensitivity levels.
const (
	Low    = "low"
	Medium = "medium"
	High   = "high"
)

// ErrInvalid wraps every validation error.
var ErrInvalid = errors.New("invalid detection filter")

var (
	idRE    = regexp.MustCompile(`^[a-z0-9]{1,16}$`)
	classRE = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)
)

// Point is a position in the frame, normalised to 0..1 (origin top-left).
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Zone types.
const (
	// TypeArea (or empty) is a polygon a track's bottom-centre must be in.
	TypeArea = "area"
	// TypeLine is a counting line of two points A and B. Crossing it towards the right-hand side of A->B, as seen on
	// the screen, is "in"; the other way is "out". A line filters nothing.
	TypeLine = "line"
)

// Zone is one polygon or one counting line.
type Zone struct {
	ID     string  `json:"id"`
	Type   string  `json:"type,omitempty"` // "" or "area", "line"
	Name   string  `json:"name,omitempty"`
	Points []Point `json:"points"`
}

// IsLine reports whether z is a counting line.
func (z Zone) IsLine() bool { return z.Type == TypeLine }

// Areas returns the polygons of zones (no lines).
func Areas(zones []Zone) []Zone {
	var out []Zone
	for _, z := range zones {
		if !z.IsLine() {
			out = append(out, z)
		}
	}
	return out
}

// Lines returns the counting lines of zones.
func Lines(zones []Zone) []Zone {
	var out []Zone
	for _, z := range zones {
		if z.IsLine() {
			out = append(out, z)
		}
	}
	return out
}

// Side is the signed distance of p from the line through z's two points,
// as a fraction of the frame: positive on the right-hand side of A->B as
// seen on the screen (y grows downwards), which is the "in" side.
func (z Zone) Side(p Point) float64 {
	if len(z.Points) != 2 {
		return 0
	}
	a, b := z.Points[0], z.Points[1]
	dx, dy := b.X-a.X, b.Y-a.Y
	l := math.Hypot(dx, dy)
	if l == 0 {
		return 0
	}
	return (dx*(p.Y-a.Y) - dy*(p.X-a.X)) / l
}

// Along is where the projection of p falls on the segment A->B: 0 at A,
// 1 at B, outside 0..1 beyond the ends.
func (z Zone) Along(p Point) float64 {
	if len(z.Points) != 2 {
		return -1
	}
	a, b := z.Points[0], z.Points[1]
	dx, dy := b.X-a.X, b.Y-a.Y
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return -1
	}
	return ((p.X-a.X)*dx + (p.Y-a.Y)*dy) / l2
}

// Filter is what vnvr-ai applies to a channel's tracks. The zero value lets
// everything through at medium sensitivity.
type Filter struct {
	// Classes are class names ("person", "car", "motorbike", ... or custom
	// ones); empty means every class the detector reports.
	Classes     []string `json:"classes,omitempty"`
	Sensitivity string   `json:"sensitivity,omitempty"`
	Zones       []Zone   `json:"zones,omitempty"`
}

// Contains reports whether p is inside the polygon (even-odd rule). A point
// on an edge or a corner counts as inside.
func (z Zone) Contains(p Point) bool {
	n := len(z.Points)
	if n < 3 {
		return false
	}
	in := false
	for i, j := 0, n-1; i < n; j, i = i, i+1 {
		a, b := z.Points[i], z.Points[j]
		if onSegment(a, b, p) {
			return true
		}
		if (a.Y > p.Y) != (b.Y > p.Y) {
			x := a.X + (p.Y-a.Y)*(b.X-a.X)/(b.Y-a.Y)
			if p.X < x {
				in = !in
			}
		}
	}
	return in
}

func onSegment(a, b, p Point) bool {
	const eps = 1e-9
	cross := (b.X-a.X)*(p.Y-a.Y) - (b.Y-a.Y)*(p.X-a.X)
	if math.Abs(cross) > eps {
		return false
	}
	return p.X >= math.Min(a.X, b.X)-eps && p.X <= math.Max(a.X, b.X)+eps &&
		p.Y >= math.Min(a.Y, b.Y)-eps && p.Y <= math.Max(a.Y, b.Y)+eps
}

// In returns the ids of the polygons that contain p, in zone order. Lines
// are skipped. With no polygons at all it returns nil and ok true: the
// whole frame counts.
func In(zones []Zone, p Point) (ids []string, ok bool) {
	areas := Areas(zones)
	if len(areas) == 0 {
		return nil, true
	}
	for _, z := range areas {
		if z.Contains(p) {
			ids = append(ids, z.ID)
		}
	}
	return ids, len(ids) > 0
}

// BottomCentre is the point of a box (pixels) that zones test: where feet
// or wheels touch the ground, normalised by the frame size.
func BottomCentre(x1, x2, y2 float64, w, h int) Point {
	if w <= 0 || h <= 0 {
		return Point{}
	}
	return Point{X: (x1 + x2) / 2 / float64(w), Y: y2 / float64(h)}
}

// Thresholds maps a sensitivity to the tracker's New and High scores. Unknown or empty means medium.
func Thresholds(s string) (newScore, high float32) {
	switch s {
	case Low:
		return 0.75, 0.65
	case High:
		return 0.45, 0.40
	}
	return 0.6, 0.5
}

// Allows reports whether class counts. Empty Classes allows every class;
// "motorbike" and "motorcycle" are the same class.
func (f *Filter) Allows(class string) bool {
	if f == nil || len(f.Classes) == 0 {
		return true
	}
	if class == "motorcycle" {
		class = "motorbike"
	}
	for _, c := range f.Classes {
		if c == "motorcycle" {
			c = "motorbike"
		}
		if c == class {
			return true
		}
	}
	return false
}

func invalidf(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
}

// NormalizeZones checks zones and returns them cleaned (never nil): at most
// MaxZones polygons of 3 to MaxPoints points and MaxLines lines of exactly
// two points.
func NormalizeZones(zones []Zone) ([]Zone, error) {
	if n := len(Areas(zones)); n > MaxZones {
		return nil, invalidf("at most %d zones", MaxZones)
	}
	if n := len(Lines(zones)); n > MaxLines {
		return nil, invalidf("at most %d lines", MaxLines)
	}
	out := make([]Zone, 0, len(zones))
	seen := map[string]bool{}
	for _, z := range zones {
		if !idRE.MatchString(z.ID) || seen[z.ID] {
			return nil, invalidf("zone id %q", z.ID)
		}
		seen[z.ID] = true
		if len([]rune(z.Name)) > maxName {
			return nil, invalidf("zone name too long")
		}
		typ := z.Type
		switch typ {
		case "", TypeArea:
			typ = ""
			if len(z.Points) < 3 || len(z.Points) > MaxPoints {
				return nil, invalidf("a zone has 3 to %d points", MaxPoints)
			}
		case TypeLine:
			if len(z.Points) != 2 {
				return nil, invalidf("a line has 2 points")
			}
		default:
			return nil, invalidf("zone type %q", z.Type)
		}
		pts := make([]Point, len(z.Points))
		for i, p := range z.Points {
			if math.IsNaN(p.X) || math.IsNaN(p.Y) || p.X < 0 || p.X > 1 || p.Y < 0 || p.Y > 1 {
				return nil, invalidf("zone point outside 0..1")
			}
			pts[i] = Point{X: round4(p.X), Y: round4(p.Y)}
		}
		if typ == TypeLine && math.Hypot(pts[1].X-pts[0].X, pts[1].Y-pts[0].Y) < minLine {
			return nil, invalidf("line too short")
		}
		out = append(out, Zone{ID: z.ID, Type: typ, Name: z.Name, Points: pts})
	}
	return out, nil
}

// NormalizeClasses checks class names, drops duplicates and maps
// "motorcycle" to "motorbike". Never nil.
func NormalizeClasses(classes []string) ([]string, error) {
	out := []string{}
	for _, c := range classes {
		if c == "motorcycle" {
			c = "motorbike"
		}
		if !classRE.MatchString(c) {
			return nil, invalidf("class %q", c)
		}
		dup := false
		for _, x := range out {
			dup = dup || x == c
		}
		if !dup {
			out = append(out, c)
		}
	}
	if len(out) > MaxClasses {
		return nil, invalidf("at most %d classes", MaxClasses)
	}
	return out, nil
}

// ValidSensitivity reports whether s is a known level ("" is not).
func ValidSensitivity(s string) bool { return s == Low || s == Medium || s == High }

func round4(v float64) float64 { return math.Round(v*1e4) / 1e4 }
