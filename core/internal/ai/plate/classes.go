package plate

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/color"
)

// Plate classes: what a plate's background colour (and, if need be, its
// text) means where the cameras are. Nothing is built into the search: the
// user picks a country's preset or writes their own classes, so a country
// whose colours mean something else, or that adds a pattern (diplomatic
// plates, "*NG*"), needs no new release.

// Schemes of Classes.
const (
	SchemeOff    = "off"    // no classes: plates show their colour only
	SchemeCustom = "custom" // Classes.Classes as the user wrote them
	SchemeVN     = "vn"     // Vietnam's preset
)

// Class is one kind of plate. A plate is in the first class whose Colors
// hold its background colour (empty: any) and whose Pattern matches its
// text (empty: any).
type Class struct {
	ID   string `json:"id"`   // [a-z0-9_-]{1,24}, unique
	Name string `json:"name"` // shown as is; presets give English the UI translates
	// Colors are background colours of PlateColors.
	Colors []string `json:"colors,omitempty"`
	// Pattern is a plate pattern ("?" one character, "*" any number).
	Pattern string `json:"pattern,omitempty"`
}

// Classes is the user's choice, kept in the setting ai.plateClasses.
type Classes struct {
	Scheme  string  `json:"scheme"`
	Classes []Class `json:"classes,omitempty"` // SchemeCustom only
}

// Preset is a country's classes.
type Preset struct {
	Scheme  string  `json:"scheme"`
	Name    string  `json:"name"`
	Classes []Class `json:"classes"`
}

// Presets are the countries VNVR knows. Vietnam: red military, blue state
// bodies, white private, yellow commercial transport and services.
var Presets = []Preset{
	{Scheme: SchemeVN, Name: "Vietnam", Classes: []Class{
		{ID: "military", Name: "Military", Colors: []string{"red"}},
		{ID: "state", Name: "State", Colors: []string{"blue"}},
		{ID: "private", Name: "Private", Colors: []string{"white"}},
		{ID: "service", Name: "Commercial service", Colors: []string{"yellow"}},
	}},
}

// MaxClasses bounds a custom list.
const MaxClasses = 16

var classID = regexp.MustCompile(`^[a-z0-9_-]{1,24}$`)

// Check validates c and normalises its patterns.
func (c *Classes) Check() error {
	switch c.Scheme {
	case "", SchemeOff:
		c.Scheme, c.Classes = SchemeOff, nil
		return nil
	case SchemeCustom:
	default:
		if presetOf(c.Scheme) == nil {
			return fmt.Errorf("%w: scheme %q", ErrInvalid, c.Scheme)
		}
		c.Classes = nil
		return nil
	}
	if len(c.Classes) > MaxClasses {
		return fmt.Errorf("%w: at most %d classes", ErrInvalid, MaxClasses)
	}
	seen := map[string]bool{}
	for i := range c.Classes {
		k := &c.Classes[i]
		if !classID.MatchString(k.ID) || seen[k.ID] {
			return fmt.Errorf("%w: class id %q", ErrInvalid, k.ID)
		}
		seen[k.ID] = true
		if k.Name == "" || len([]rune(k.Name)) > 40 {
			return fmt.Errorf("%w: class name", ErrInvalid)
		}
		for _, col := range k.Colors {
			if !slices.Contains(PlateColors, color.Name(col)) {
				return fmt.Errorf("%w: plate colour %q", ErrInvalid, col)
			}
		}
		if k.Pattern != "" {
			// A class may be one letter wide ("T*": trial plates), unlike
			// a search.
			q := Query{Text: k.Pattern, Mode: ModePattern}
			q.Check()
			if strings.Trim(q.Text, "*?") == "" || len(q.Text) > 16 {
				return fmt.Errorf("%w: pattern %q", ErrInvalid, k.Pattern)
			}
			k.Pattern = q.Text
		}
		if len(k.Colors) == 0 && k.Pattern == "" {
			return fmt.Errorf("%w: class %q needs colours or a pattern", ErrInvalid, k.ID)
		}
	}
	return nil
}

func presetOf(scheme string) *Preset {
	for i := range Presets {
		if Presets[i].Scheme == scheme {
			return &Presets[i]
		}
	}
	return nil
}

// List is the classes in effect.
func (c Classes) List() []Class {
	if c.Scheme == SchemeCustom {
		return c.Classes
	}
	if p := presetOf(c.Scheme); p != nil {
		return p.Classes
	}
	return nil
}

// Classify returns the class of a plate (nil: none), from its background
// colour and normalised text. An unknown colour matches only classes with
// no colours (pattern alone).
func (c Classes) Classify(colour, text string) *Class {
	for _, k := range c.List() {
		if len(k.Colors) > 0 && !slices.Contains(k.Colors, colour) {
			continue
		}
		if k.Pattern != "" {
			if _, ok := (Query{Text: k.Pattern, Mode: ModePattern}).MatchText(text); !ok {
				continue
			}
		}
		return &k
	}
	return nil
}
