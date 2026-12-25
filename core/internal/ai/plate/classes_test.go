package plate

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestClassesVietnam(t *testing.T) {
	c := Classes{Scheme: SchemeVN}
	if err := c.Check(); err != nil {
		t.Fatal(err)
	}
	for colour, want := range map[string]string{"red": "military", "blue": "state", "white": "private", "yellow": "service", "green": "", "unknown": ""} {
		got := ""
		if k := c.Classify(colour, "51F12345"); k != nil {
			got = k.ID
		}
		if got != want {
			t.Errorf("%s: %q, want %q", colour, got, want)
		}
	}
	if (Classes{Scheme: SchemeOff}).Classify("red", "51F12345") != nil {
		t.Error("off classifies")
	}
}

func TestClassesCustom(t *testing.T) {
	// Another country: diplomatic plates by their letters first, then by
	// colour; a plate of any colour may match a pattern-only class.
	c := Classes{Scheme: SchemeCustom, Classes: []Class{
		{ID: "diplomatic", Name: "Diplomatic", Colors: []string{"white"}, Pattern: "*ng*"},
		{ID: "taxi", Name: "Taxi", Colors: []string{"yellow", "green"}},
		{ID: "trial", Name: "Trial", Pattern: "T*"},
	}}
	if err := c.Check(); err != nil {
		t.Fatal(err)
	}
	if c.Classes[0].Pattern != "*NG*" {
		t.Errorf("pattern not normalised: %q", c.Classes[0].Pattern)
	}
	for _, x := range []struct{ colour, text, want string }{
		{"white", "80NG12345", "diplomatic"},
		{"white", "51F12345", ""},
		{"green", "51F12345", "taxi"},
		{"unknown", "T1234", "trial"},
	} {
		got := ""
		if k := c.Classify(x.colour, x.text); k != nil {
			got = k.ID
		}
		if got != x.want {
			t.Errorf("%s %s: %q, want %q", x.colour, x.text, got, x.want)
		}
	}
	for _, bad := range []Classes{
		{Scheme: "xx"},
		{Scheme: SchemeCustom, Classes: []Class{{ID: "A B", Name: "x", Colors: []string{"red"}}}},
		{Scheme: SchemeCustom, Classes: []Class{{ID: "a", Name: "x", Colors: []string{"pink"}}}},
		{Scheme: SchemeCustom, Classes: []Class{{ID: "a", Name: "x"}}},
		{Scheme: SchemeCustom, Classes: []Class{{ID: "a", Name: "x", Colors: []string{"red"}}, {ID: "a", Name: "y", Colors: []string{"blue"}}}},
	} {
		if err := bad.Check(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

func TestSearchByClassAndColour(t *testing.T) {
	s := newStore(t)
	add(t, s, Record{Text: "51F12345", Confidence: High, Color: "white"})
	mil := add(t, s, Record{Text: "KA1234", Confidence: High, Color: "red", First: t0.Add(time.Minute)})
	add(t, s, Record{Text: "51B67890", Confidence: Medium, Color: "yellow", First: t0.Add(2 * time.Minute)})
	add(t, s, Record{Text: "", Confidence: Unreadable, Color: "red"})
	old := add(t, s, Record{Text: "30A11111", Confidence: High}) // read before colours were measured
	find := func(q SearchQuery) []Hit {
		t.Helper()
		q.Channels, q.From, q.To = []Channel{{"dev1", 1}}, t0.Add(-time.Hour), t0.Add(time.Hour)
		res, err := s.Search(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		return res.Results
	}
	vn := Classes{Scheme: SchemeVN}
	if h := find(SearchQuery{Classes: vn, ClassIDs: []string{"military"}, Query: Query{Mode: ModeAll}}); len(h) != 1 || h[0].ID != mil || h[0].ClassName != "Military" || h[0].Color != "red" {
		t.Fatalf("military: %+v", h)
	}
	if h := find(SearchQuery{Classes: vn, ClassIDs: []string{ClassNone}, Query: Query{Mode: ModeAll}}); len(h) != 1 || h[0].ID != old {
		t.Fatalf("none: %+v", h)
	}
	if h := find(SearchQuery{Colors: []string{"yellow", "white"}, Query: Query{Mode: ModeAll}}); len(h) != 2 || h[0].ClassID != "" {
		t.Fatalf("colours, no classes: %+v", h)
	}
	if h := find(SearchQuery{Classes: vn, Query: Query{Text: "51F12345"}}); len(h) != 1 || h[0].ClassID != "private" {
		t.Fatalf("text: %+v", h)
	}
	if _, err := s.Add(context.Background(), Record{DeviceID: "dev1", Channel: 1, First: t0, Text: "X1", Confidence: Low, Color: "pink"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("pink stored: %v", err)
	}
}
