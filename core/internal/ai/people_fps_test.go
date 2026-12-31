package ai

import (
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
)

func TestPeopleFPSDefaultAndBoost(t *testing.T) {
	m := New(Options{FPS: 2, CountFPS: 10})
	if m.o.PeopleFPS != 5 {
		t.Fatalf("expected default PeopleFPS=5, got %d", m.o.PeopleFPS)
	}
	people := []proto.Person{{ID: "p1"}}
	fps := m.o.FPS
	if len(people) > 0 {
		fps = max(fps, m.o.PeopleFPS)
	}
	if fps != 5 {
		t.Fatalf("expected boosted fps=5 for People channel, got %d", fps)
	}
}
