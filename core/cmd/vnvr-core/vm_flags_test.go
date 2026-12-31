package main

import "testing"

func TestParseVMFlags(t *testing.T) {
	c, err := parseFlags([]string{
		"--data-dir", t.TempDir(),
		"--scan-subnets", "192.168.1.0/24,192.168.10.0/24",
		"--ai-threads", "2",
		"--ai-fps", "2",
		"--ai-model", "nano",
		"--min-free-gb", "5",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(c.ScanSubnets) != 2 || c.AIThreads != 2 || c.AIFPS != 2 || c.AIModel != "nano" || c.MinFreeGB != 5 {
		t.Fatalf("unexpected parsed config: %+v", c)
	}

	cases := [][]string{
		{"--data-dir", t.TempDir(), "--scan-subnets", "100.64.1.0/24"},
		{"--data-dir", t.TempDir(), "--scan-subnets", "192.168.1.1/24"},
		{"--data-dir", t.TempDir(), "--ai-threads", "64"},
		{"--data-dir", t.TempDir(), "--ai-fps", "20"},
		{"--data-dir", t.TempDir(), "--ai-model", "huge"},
		{"--data-dir", t.TempDir(), "--min-free-gb", "0"},
	}
	for _, args := range cases {
		if _, err := parseFlags(args); err == nil {
			t.Errorf("expected error for %v, got nil", args)
		}
	}
}
