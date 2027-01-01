package peer

import "testing"

func TestToSub(t *testing.T) {
	for raw, want := range map[string]bool{
		`{"stream":"main"}`:                     true,
		`{"stream":"main","source":"recorder"}`: true,
		`{"stream":"main","source":"computer"}`: false,
		`{"stream":"sub"}`:                      false,
	} {
		if _, ok := toSub([]byte(raw)); ok != want {
			t.Errorf("%s: %v", raw, ok)
		}
	}
}
