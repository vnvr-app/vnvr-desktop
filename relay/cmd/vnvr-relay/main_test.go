package main

import "testing"

func TestParseBytes(t *testing.T) {
	for in, want := range map[string]int64{"0": 0, "5000": 5000, "5GB": 5e9, "5 gb": 5e9, "500MB": 5e8, "1.5TB": 1.5e12, "10B": 10} {
		if got, err := parseBytes(in); err != nil || got != want {
			t.Fatalf("%q: %d %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "-1", "lots", "5XB"} {
		if _, err := parseBytes(bad); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
}
