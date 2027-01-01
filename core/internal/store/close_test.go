package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// Close waits for a statement under way, and not for ever.
func TestCloseWaits(t *testing.T) {
	s, err := OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO settings (key, value) VALUES ('a', 'b')`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { time.Sleep(200 * time.Millisecond); done <- tx.Commit() }()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("closed before the write ended")
	}
	from := time.Now()
	_ = s.Close()
	if time.Since(from) > time.Second {
		t.Fatal("closing twice waits")
	}
}
