package app

import (
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
)

func TestFlowFaceStrangerThreshold(t *testing.T) {
	// Stranger with cosine 0.36 (below Maybe 0.42), 13 px eyes, turn 0.40:
	// review UI still treats Score 0.35 as "near", while flowFace must emit Stranger.
	sMsg := proto.Message{Type: proto.TypeStranger, Key: 7, FaceFound: 3, FaceEyes: 13, FaceTurn: 0.4, Score: 0.36}
	if !isStrangerFace(sMsg) {
		t.Fatalf("expected isStrangerFace=true for clear non-matching face: %+v", sMsg)
	}
	if whyNot(proto.Message{FaceFound: 3, Person: "con", Score: 0.35, FaceEyes: 19, FaceTurn: 0.3}) != "near" {
		t.Fatal("whyNot must stay near at score 0.35 for review UI")
	}
	// Masked / back-turned intruder with no usable face must remain Unsure.
	masked := proto.Message{Type: proto.TypePasser, Key: 8, FaceFound: 0, Score: 0}
	if isStrangerFace(masked) {
		t.Fatalf("expected isStrangerFace=false when no face found: %+v", masked)
	}
	// Close match inside Maybe band stays Unsure (not Stranger).
	maybe := proto.Message{Type: proto.TypePasser, Key: 9, FaceFound: 3, FaceEyes: 20, FaceTurn: 0.2, Score: 0.45}
	if isStrangerFace(maybe) {
		t.Fatalf("expected isStrangerFace=false inside Maybe band: %+v", maybe)
	}
	// Single-frame glitch must never trigger Stranger.
	oneFrame := proto.Message{Type: proto.TypePasser, Key: 10, FaceFound: 1, FaceEyes: 20, FaceTurn: 0.2, Score: 0.2}
	if isStrangerFace(oneFrame) {
		t.Fatalf("expected isStrangerFace=false for single frame: %+v", oneFrame)
	}
	// Quick 2-frame exit passer with clear frontal face triggers Stranger.
	quickExit := proto.Message{Type: proto.TypePasser, Key: 11, FaceFound: 2, FaceEyes: 15, FaceTurn: 0.3, Score: 0.34}
	if !isStrangerFace(quickExit) {
		t.Fatalf("expected isStrangerFace=true for clear 2-frame exit passer: %+v", quickExit)
	}
}
