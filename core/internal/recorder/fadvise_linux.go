//go:build linux

package recorder

import (
	"os"

	"golang.org/x/sys/unix"
)

// [VERIFIED-GOLDEN: vnvr-vm-fadvise | 2026-12-31 | DO NOT MODIFY UNLESS TARGETED]
// dropPageCache hints the kernel to evict a finished recording segment from
// page cache so cgroup v2 memory.current stays bounded on shared VMs.
func dropPageCache(f *os.File) {
	if f == nil {
		return
	}
	_ = unix.Fadvise(int(f.Fd()), 0, 0, unix.FADV_DONTNEED)
}
// [/VERIFIED-GOLDEN]
