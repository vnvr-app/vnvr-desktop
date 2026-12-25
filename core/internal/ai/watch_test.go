package ai

import (
	"testing"
	"time"
)

func TestWatch(t *testing.T) {
	m := &Manager{}
	k := chanKey{"d", 1}
	if m.watched(k) {
		t.Fatal("watched before anyone asked")
	}
	m.Watch("d", 1, true)
	if !m.watched(k) || m.watched(chanKey{"d", 2}) {
		t.Fatal("only the asked channel is watched")
	}
	m.watches[k] = time.Now().Add(-time.Second)
	if m.watched(k) {
		t.Fatal("a watch must end by itself")
	}
	m.Watch("d", 1, true)
	m.Watch("d", 1, false)
	if m.watched(k) {
		t.Fatal("still watched after stop")
	}
}
