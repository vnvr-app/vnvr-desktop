package detector

import "testing"

func TestCalibrate(t *testing.T) {
	for _, c := range []struct{ s, thr, want float32 }{{0.35, 0.35, 0.5}, {1, 0.35, 1}, {0.675, 0.35, 0.75}, {0.2, 0.4, 0.25}, {0.7, 0, 0.7}} {
		if got := Calibrate(c.s, c.thr); got < c.want-1e-5 || got > c.want+1e-5 {
			t.Errorf("Calibrate(%v, %v) = %v, want %v", c.s, c.thr, got, c.want)
		}
	}
}
