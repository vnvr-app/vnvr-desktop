package logfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.log")
	l, err := Open(path, 100, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range "abcdef" {
		if _, err := l.Write([]byte(strings.Repeat(string(c), 59) + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	l.Close()
	for name, want := range map[string]byte{path: 'f', path + ".1": 'e', path + ".2": 'd'} {
		b, err := os.ReadFile(name)
		if err != nil || len(b) != 60 || b[0] != want {
			t.Errorf("%s: %q %v", filepath.Base(name), b, err)
		}
	}
	if _, err := os.Stat(path + ".3"); !os.IsNotExist(err) {
		t.Error("kept a third old file")
	}
	// Reopening counts what is already there.
	l, err = Open(path, 100, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.Write([]byte(strings.Repeat("g", 59) + "\n"))
	if b, _ := os.ReadFile(path); b[0] != 'g' {
		t.Errorf("not rotated after reopening: %q", b)
	}
}
