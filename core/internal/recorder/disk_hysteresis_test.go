package recorder

import "testing"

func TestShouldPauseDiskHysteresis(t *testing.T) {
	const tenGiB = uint64(10 << 30)
	const fiveGiB = uint64(5 << 30)

	// Not paused: pauses below 10% or below minFreeBytes.
	if shouldPauseDisk(false, 10, tenGiB, tenGiB) {
		t.Fatal("should not pause at exact boundary")
	}
	if !shouldPauseDisk(false, 9, tenGiB, tenGiB) {
		t.Fatal("should pause below 10%")
	}
	if !shouldPauseDisk(false, 50, tenGiB-1, tenGiB) {
		t.Fatal("should pause below minFreeBytes")
	}
	if !shouldPauseDisk(false, 50, fiveGiB-1, fiveGiB) {
		t.Fatal("should honor custom minFreeBytes")
	}

	// Already paused: requires +1% AND +512 MiB before resuming.
	if !shouldPauseDisk(true, 10, tenGiB+(512<<20), tenGiB) {
		t.Fatal("must stay paused at 10% (needs 11%)")
	}
	if !shouldPauseDisk(true, 15, tenGiB+(256<<20), tenGiB) {
		t.Fatal("must stay paused until +512 MiB hysteresis")
	}
	if shouldPauseDisk(true, 11, tenGiB+(512<<20), tenGiB) {
		t.Fatal("should resume at >=11% and >=minFreeBytes+512MiB")
	}
}
