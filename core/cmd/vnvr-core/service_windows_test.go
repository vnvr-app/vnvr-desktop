//go:build windows

package main

import (
	"slices"
	"testing"

	"golang.org/x/sys/windows"
)

// The service command line must read back as the same arguments, spaces and
// trailing backslashes included.
func TestServiceCommandLineRoundTrip(t *testing.T) {
	want := []string{`C:\Program Files\VNVR\vnvr-core.exe`, "--data-dir", `C:\Users\An Nguyen\AppData\Local\VNVR\`,
		"--allow-sid", "S-1-5-21-1-2-3-1001", "--log-file"}
	got, err := windows.DecomposeCommandLine(commandLine(want[0], want[1:]...))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}
