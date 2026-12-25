// Package logfile is an append-only log file that is rotated by size.
package logfile

import (
	"fmt"
	"os"
	"sync"
)

// Defaults of the core's log: at most 3 files of 5 MB.
const (
	DefaultMaxSize = 5 << 20
	DefaultKeep    = 2
)

// File is an io.WriteCloser over path. When a write would take it over
// MaxSize, path moves to path.1 (path.1 to path.2, …) and a new file starts.
type File struct {
	path    string
	maxSize int64
	keep    int

	mu   sync.Mutex
	f    *os.File
	size int64
}

// Open opens path for appending. keep is how many old files stay.
func Open(path string, maxSize int64, keep int) (*File, error) {
	l := &File{path: path, maxSize: maxSize, keep: keep}
	if err := l.open(); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *File) open() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	l.f, l.size = f, st.Size()
	return nil
}

// Write appends b, rotating first when needed. A failed rotation never loses
// the line: it goes on into the current file.
func (l *File) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		if err := l.open(); err != nil {
			return 0, err
		}
	}
	if l.size > 0 && l.size+int64(len(b)) > l.maxSize {
		l.rotate()
		if l.f == nil {
			return 0, os.ErrClosed
		}
	}
	n, err := l.f.Write(b)
	l.size += int64(n)
	return n, err
}

func (l *File) rotate() {
	// Windows cannot rename an open file.
	_ = l.f.Close()
	l.f = nil
	for i := l.keep; i > 1; i-- {
		_ = os.Rename(fmt.Sprintf("%s.%d", l.path, i-1), fmt.Sprintf("%s.%d", l.path, i))
	}
	if l.keep > 0 {
		_ = os.Rename(l.path, l.path+".1")
	} else {
		_ = os.Remove(l.path)
	}
	_ = l.open()
}

// Close closes the file.
func (l *File) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}
