package main

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// [VERIFIED-GOLDEN: vnvr-vm-ai-threads | 2026-12-31 | DO NOT MODIFY UNLESS TARGETED]
const (
	defaultMaxAutoThreads = 2
	defaultCgroupRoot     = "/sys/fs/cgroup"
	defaultProcCgroupPath = "/proc/self/cgroup"
)

// resolveThreads returns explicit when > 0, or derives a conservative cgroup v2
// aware intra-op thread count capped at 2 so multi-model/multi-camera CPU
// inference on shared VMs avoids CFS throttling.
func resolveThreads(explicit int) int {
	return resolveThreadsFromCgroup(explicit, runtime.NumCPU(), defaultProcCgroupPath, defaultCgroupRoot)
}

func resolveThreadsFromCgroup(explicit, numCPU int, procCgroupPath, cgroupRoot string) int {
	if explicit > 0 {
		return explicit
	}
	effective := effectiveCPUsFromCgroup(numCPU, procCgroupPath, cgroupRoot)
	t := effective / 4
	if t < 1 {
		t = 1
	}
	if t > defaultMaxAutoThreads {
		t = defaultMaxAutoThreads
	}
	return t
}

// effectiveCPUsFromCgroup resolves the process's cgroup v2 path and walks up
// to cgroupRoot, keeping the minimum finite cpu.max quota/period.
func effectiveCPUsFromCgroup(numCPU int, procCgroupPath, cgroupRoot string) int {
	if numCPU < 1 {
		numCPU = 1
	}
	if cgroupRoot == "" {
		return numCPU
	}
	rel := ""
	if procCgroupPath != "" {
		if b, err := os.ReadFile(procCgroupPath); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "0::"); ok {
					rel = strings.TrimPrefix(filepath.Clean(rest), "/")
					break
				}
			}
		}
	}
	best := numCPU
	for cur := rel; ; {
		dir := cgroupRoot
		if cur != "" && cur != "." {
			dir = filepath.Join(cgroupRoot, filepath.FromSlash(cur))
		}
		if q := parseCPUMaxFile(filepath.Join(dir, "cpu.max")); q > 0 && q < best {
			best = q
		}
		if cur == "" || cur == "." {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return best
}

func parseCPUMaxFile(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(b))
	if len(fields) != 2 || fields[0] == "max" {
		return 0
	}
	quota, err1 := strconv.ParseFloat(fields[0], 64)
	period, err2 := strconv.ParseFloat(fields[1], 64)
	if err1 != nil || err2 != nil || quota <= 0 || period <= 0 {
		return 0
	}
	capped := int(math.Floor(quota / period))
	if capped < 1 {
		return 1
	}
	return capped
}
// [/VERIFIED-GOLDEN]
