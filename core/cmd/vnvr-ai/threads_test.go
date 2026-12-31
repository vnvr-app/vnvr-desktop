package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveThreadsFromCgroup(t *testing.T) {
	root := t.TempDir()
	proc := filepath.Join(t.TempDir(), "cgroup")

	// Explicit override wins.
	if got := resolveThreadsFromCgroup(4, 20, proc, root); got != 4 {
		t.Fatalf("explicit=4: got %d", got)
	}
	// Missing files on 20-vCPU VM caps at 2.
	if got := resolveThreadsFromCgroup(0, 20, proc, root); got != 2 {
		t.Fatalf("20vCPU auto: got %d, want 2", got)
	}
	// Nested service cgroup: root unlimited, parent 8 CPUs, leaf 6 CPUs -> floor(6/4)=1.
	leaf := filepath.Join(root, "system.slice", "vnvr.service")
	if err := os.MkdirAll(leaf, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(root, "cpu.max"), []byte("max 100000\n"), 0o600)
	_ = os.WriteFile(filepath.Join(root, "system.slice", "cpu.max"), []byte("800000 100000\n"), 0o600)
	_ = os.WriteFile(filepath.Join(leaf, "cpu.max"), []byte("600000 100000\n"), 0o600)
	_ = os.WriteFile(proc, []byte("0::/system.slice/vnvr.service\n"), 0o600)
	if got := resolveThreadsFromCgroup(0, 20, proc, root); got != 1 {
		t.Fatalf("nested 6-CPU quota: got %d, want 1", got)
	}
	// Ancestor limit tighter than leaf (leaf max, ancestor 4 CPUs -> floor(4/4)=1).
	_ = os.WriteFile(filepath.Join(leaf, "cpu.max"), []byte("max 100000\n"), 0o600)
	_ = os.WriteFile(filepath.Join(root, "system.slice", "cpu.max"), []byte("400000 100000\n"), 0o600)
	if got := resolveThreadsFromCgroup(0, 20, proc, root); got != 1 {
		t.Fatalf("ancestor 4-CPU quota: got %d, want 1", got)
	}
	// Relaxed ancestor and leaf (8 CPUs -> 2).
	_ = os.WriteFile(filepath.Join(root, "system.slice", "cpu.max"), []byte("800000 100000\n"), 0o600)
	if got := resolveThreadsFromCgroup(0, 20, proc, root); got != 2 {
		t.Fatalf("8-CPU quota: got %d, want 2", got)
	}
}
