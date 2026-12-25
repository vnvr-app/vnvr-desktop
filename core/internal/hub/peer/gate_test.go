package peer

import "testing"

func TestGOPGate(t *testing.T) {
	var g gopGate
	steps := []struct {
		key      bool
		buffered uint64
		want     bool
	}{
		{true, 0, true},
		{false, 100 << 10, true},
		{false, 3 << 20, false}, // backed up: drop
		{false, 100, false},     // buffer drained, but mid-GOP: still drop
		{true, 1 << 20, false},  // keyframe, buffer not low enough
		{true, 100 << 10, true}, // keyframe and drained: resume
		{false, 0, true},
	}
	for i, s := range steps {
		if got := g.pass(s.key, s.buffered); got != s.want {
			t.Fatalf("step %d: got %v", i, got)
		}
	}
}
