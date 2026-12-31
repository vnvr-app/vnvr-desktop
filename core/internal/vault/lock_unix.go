//go:build !windows

package vault

import (
	"errors"
	"os"
	"syscall"
)

func lockFile(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
}

func unlockFile(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}

func fsyncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func openNoFollow(path string, flag int, perm os.FileMode) (*os.File, error) {
	return os.OpenFile(path, flag|syscall.O_NOFOLLOW, perm)
}

func checkPrivateRegularFile(fi os.FileInfo) error {
	if !fi.Mode().IsRegular() {
		return errors.New("must be a regular file")
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Nlink != 1 {
		return errors.New("must not have multiple hard links")
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return errors.New("insecure permissions (must not be group/world accessible)")
	}
	return nil
}

