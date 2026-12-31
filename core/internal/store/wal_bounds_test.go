package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestOpenSQLiteWALBoundsAndFullSync(t *testing.T) {
	ctx := context.Background()
	st, err := OpenSQLite(ctx, filepath.Join(t.TempDir(), "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	var syncMode int
	if err := st.DB().QueryRowContext(ctx, `PRAGMA synchronous`).Scan(&syncMode); err != nil {
		t.Fatal(err)
	}
	if syncMode != 2 { // FULL = 2
		t.Fatalf("PRAGMA synchronous = %d, want 2 (FULL) for audit_log durability", syncMode)
	}
	var jlimit int64
	if err := st.DB().QueryRowContext(ctx, `PRAGMA journal_size_limit`).Scan(&jlimit); err != nil {
		t.Fatal(err)
	}
	if jlimit != 67108864 {
		t.Fatalf("PRAGMA journal_size_limit = %d, want 67108864", jlimit)
	}
	var autoCkpt int
	if err := st.DB().QueryRowContext(ctx, `PRAGMA wal_autocheckpoint`).Scan(&autoCkpt); err != nil {
		t.Fatal(err)
	}
	if autoCkpt != 1000 {
		t.Fatalf("PRAGMA wal_autocheckpoint = %d, want 1000", autoCkpt)
	}
}
