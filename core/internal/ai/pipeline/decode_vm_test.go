package pipeline

import (
	"slices"
	"testing"
)

func TestFFmpegArgsSoftwareThreadBounds(t *testing.T) {
	sw := ffmpegArgs("pipe:0", 2, "", 640, false)
	idxI := slices.Index(sw, "-i")
	idxThreads := slices.Index(sw, "-threads")
	if idxThreads < 0 || idxThreads+1 >= len(sw) || sw[idxThreads+1] != "2" {
		t.Fatalf("expected -threads 2 in %v", sw)
	}
	if idxThreads > idxI {
		t.Fatalf("-threads (%d) must appear before -i (%d): %v", idxThreads, idxI, sw)
	}
	idxFT := slices.Index(sw, "-filter_threads")
	idxVF := slices.Index(sw, "-vf")
	if idxFT < 0 || idxFT+1 >= len(sw) || sw[idxFT+1] != "1" || idxFT > idxVF {
		t.Fatalf("expected -filter_threads 1 before -vf in %v", sw)
	}

	// Hardware decode path must not force software -threads 2 / -filter_threads 1.
	hw := ffmpegArgs("pipe:0", 5, "videotoolbox", 640, false)
	if slices.Contains(hw, "-threads") || slices.Contains(hw, "-filter_threads") {
		t.Fatalf("unexpected software thread flags in hw args: %v", hw)
	}
}
