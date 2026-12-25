package ai

import (
	"testing"
	"time"
)

func TestDeviceGate(t *testing.T) {
	var g deviceGate
	now := time.Now()
	for range 20 { // one broken camera does not stop its recorder
		if g.failed("nvr", 7, now, time.Second) != 0 {
			t.Fatal("held for one channel")
		}
	}
	g.worked("nvr")
	var held time.Duration
	for i := range gateFailures {
		held = g.failed("nvr", i%3, now, time.Second)
	}
	if held != 2*time.Minute || g.wait("nvr", now) != held {
		t.Fatalf("hold = %v, wait = %v", held, g.wait("nvr", now))
	}
	if g.failed("nvr", 1, now, time.Second) != 0 {
		t.Error("failures during a hold must not lengthen it")
	}
	for range 6 {
		now = now.Add(held)
		held = g.failed("nvr", 2, now, time.Second)
	}
	if held != 10*time.Minute {
		t.Errorf("longest hold = %v", held)
	}
	g.worked("nvr")
	if g.wait("nvr", now) != 0 || g.wait("other", now) != 0 {
		t.Error("a device that works is not held")
	}
}
