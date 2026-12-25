package plate

import (
	"reflect"
	"testing"
)

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"27h-2222": "27H2222", "27H 2222": "27H2222", "51F-123.45": "51F12345",
		"59-X1 / 234.56": "59X123456", "đ": "D", "": "",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFix(t *testing.T) {
	for in, want := range map[string]string{
		"3OE23510":  "30E23510",  // O in the province is 0
		"308235I0":  "30B23510",  // 8 in the series is B, I in the number 1
		"29B1623I5": "29B162315", // two-row motorbike plate
		"51LD12345": "51LD12345", // two-letter series kept
		"5S2Z2222":  "55Z22222",
		"ABC":       "ABC", // too short: unchanged
	} {
		if got := Fix(in); got != want {
			t.Errorf("Fix(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidDisplay(t *testing.T) {
	cases := []struct {
		in        string
		motorbike bool
		valid     bool
		display   string
	}{
		{"30E23510", false, true, "30E-235.10"},
		{"51F12345", false, true, "51F-123.45"},
		{"27H2222", false, true, "27H-2222"},
		{"51LD12345", false, true, "51LD-123.45"},
		{"59X123456", true, true, "59X1-234.56"},
		{"29B12345", true, true, "29B1-2345"},
		{"NG1234", false, false, "NG1234"},
		{"3E23510", false, false, "3E23510"},
	}
	for _, c := range cases {
		if v := Valid(c.in); v != c.valid {
			t.Errorf("Valid(%q) = %v", c.in, v)
		}
		if d := Display(c.in, c.motorbike); d != c.display {
			t.Errorf("Display(%q) = %q, want %q", c.in, d, c.display)
		}
	}
}

func probs(n int, p float32) []float32 {
	out := make([]float32, n)
	for i := range out {
		out[i] = p
	}
	return out
}

func TestVoteAgreement(t *testing.T) {
	r := Vote([]Read{
		{Text: "30E23510", Probs: probs(8, 0.95)},
		{Text: "30E-235.10", Probs: probs(8, 0.97)},
		{Text: "3OE23S10", Probs: probs(8, 0.9)}, // fixed to 30E23510 except S (pos 5 digit -> 5)
	})
	if r.Text != "30E23510" {
		t.Fatalf("text %q", r.Text)
	}
	if r.Confidence != High {
		t.Errorf("confidence %s score %.2f", r.Confidence, r.Score)
	}
}

func TestVotePerPosition(t *testing.T) {
	// Two reads say 1 at the end, one says 7 with low probability.
	r := Vote([]Read{
		{Text: "51F12341", Probs: probs(8, 0.9)},
		{Text: "51F12341", Probs: probs(8, 0.9)},
		{Text: "51F12347", Probs: []float32{.9, .9, .9, .9, .9, .9, .9, .4}},
	})
	if r.Text != "51F12341" || r.Agree != 2 || r.Reads != 3 {
		t.Fatalf("%+v", r)
	}
	if len(r.Alts) != 1 || r.Alts[0].Text != "51F12347" {
		t.Errorf("alts %+v", r.Alts)
	}
	if r.Confidence != Medium { // 0.9 * 2/3 = 0.6
		t.Errorf("confidence %s (%.2f)", r.Confidence, r.Score)
	}
}

func TestVoteLength(t *testing.T) {
	// The length most reads have wins; the short read is dropped.
	r := Vote([]Read{
		{Text: "29B162315", Probs: probs(9, 0.9)},
		{Text: "29B162315", Probs: probs(9, 0.9)},
		{Text: "29B16231", Probs: probs(8, 0.99)},
	})
	if r.Text != "29B162315" {
		t.Fatalf("%+v", r)
	}
}

func TestVoteSingleReadIsNotHigh(t *testing.T) {
	r := Vote([]Read{{Text: "30E23510", Probs: probs(8, 0.99)}})
	if r.Confidence != Medium {
		t.Fatalf("%+v", r)
	}
}

func TestVoteUnreadable(t *testing.T) {
	if r := Vote(nil); r.Confidence != Unreadable || r.Text != "" {
		t.Fatalf("%+v", r)
	}
	if r := Vote([]Read{{Text: "30E", Probs: probs(3, 0.99)}}); r.Confidence != Unreadable {
		t.Fatalf("short: %+v", r)
	}
	r := Vote([]Read{{Text: "30E23510", Probs: probs(8, 0.3)}})
	if r.Confidence != Unreadable || r.Text != "" || len(r.Alts) == 0 || r.Alts[0].Text != "30E23510" {
		t.Fatalf("low: %+v", r)
	}
}

func TestVoteInvalidShapeIsLow(t *testing.T) {
	r := Vote([]Read{{Text: "ABCDEFG", Probs: probs(7, 0.99)}, {Text: "ABCDEFG", Probs: probs(7, 0.99)}})
	if r.Confidence != Low {
		t.Fatalf("%+v", r)
	}
}

func TestDistance(t *testing.T) {
	cases := []struct {
		want, got string
		dist      float64
		edits     []Edit
	}{
		{"27H2222", "27H2222", 0, nil},
		{"27H2222", "27H2Z22", 0.3, []Edit{{Pos: 4, Want: "2", Got: "Z", Kind: EditConfusable}}},
		{"51F12341", "51F12343", 1, []Edit{{Pos: 7, Want: "1", Got: "3", Kind: EditOther}}},
		{"51F12341", "51F12347", 0.3, []Edit{{Pos: 7, Want: "1", Got: "7", Kind: EditConfusable}}},
		{"51F1234", "51F12345", 0.8, []Edit{{Pos: 7, Got: "5", Kind: EditInsert}}},
		{"51F12345", "51F1245", 0.8, []Edit{{Pos: 5, Want: "3", Kind: EditDelete}}},
	}
	for _, c := range cases {
		d, e := Distance(c.want, c.got)
		if d != c.dist || !reflect.DeepEqual(e, c.edits) {
			t.Errorf("Distance(%s, %s) = %v %+v, want %v %+v", c.want, c.got, d, e, c.dist, c.edits)
		}
	}
}

func TestQueryModes(t *testing.T) {
	q := Query{Text: "27h-2222", Mode: ModeExact}
	if !q.Check() {
		t.Fatal("check")
	}
	if _, ok := q.MatchText("27H2222"); !ok {
		t.Error("exact")
	}
	if _, ok := q.MatchText("27H2Z22"); ok {
		t.Error("exact matched a look-alike")
	}
	q = Query{Text: "51F", Mode: ModePrefix}
	q.Check()
	if _, ok := q.MatchText("51F12345"); !ok {
		t.Error("prefix")
	}
	q = Query{Text: "*2222", Mode: ModePattern}
	q.Check()
	if _, ok := q.MatchText("27H2222"); !ok {
		t.Error("pattern *")
	}
	q = Query{Text: "27?2222", Mode: ModePattern}
	q.Check()
	if _, ok := q.MatchText("27H2222"); !ok {
		t.Error("pattern ?")
	}
	q = Query{Text: "27H2222"} // fuzzy by default
	q.Check()
	m, ok := q.MatchText("27H2Z22")
	if !ok || m.Mode != ModeFuzzy || m.Distance != 0.3 {
		t.Errorf("fuzzy %+v %v", m, ok)
	}
	if _, ok := q.MatchText("27H8888"); ok {
		t.Error("fuzzy too far matched")
	}
	if _, ok := q.MatchText("30E23510"); ok {
		t.Error("fuzzy unrelated matched")
	}
	m, ok = q.MatchPlate("27H8888", []string{"27H2222"})
	if !ok || m.Mode != ModeExact || m.Alt != "27H2222" {
		t.Errorf("alt %+v", m)
	}
	if (&Query{Text: "2"}).Check() {
		t.Error("one character should not search")
	}
	if (&Query{Text: "**", Mode: ModePattern}).Check() {
		t.Error("empty pattern should not search")
	}
}

func TestVoteIgnoresBlurryReads(t *testing.T) {
	sure := []float32{0.99, 0.99, 0.98, 0.99, 0.99, 0.97, 0.99, 0.98, 0.99}
	blur := []float32{0.3, 0.25, 0.2, 0.3, 0.2, 0.3, 0.25, 0.2}
	reads := []Read{
		{Text: "59L265587", Probs: sure}, {Text: "59L265587", Probs: sure}, {Text: "59L265587", Probs: sure},
		{Text: "11S55170", Probs: blur}, {Text: "91T55117", Probs: blur}, {Text: "11T11100", Probs: blur},
		{Text: "00E77590", Probs: blur},
	}
	r := Vote(reads)
	if r.Text != "59L265587" || r.Confidence != High {
		t.Fatalf("got %+v", r)
	}
}
