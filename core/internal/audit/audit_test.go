package audit

import (
	"bytes"
	"context"
	"encoding/csv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

type memVault struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (v *memVault) Put(k string, b []byte) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.m == nil {
		v.m = map[string][]byte{}
	}
	v.m[k] = append([]byte(nil), b...)
	return nil
}
func (v *memVault) Get(k string) ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	b, ok := v.m[k]
	if !ok {
		return nil, store.ErrNotFound
	}
	return b, nil
}
func (v *memVault) Delete(k string) error { delete(v.m, k); return nil }

func newLog(t *testing.T) (*Log, *store.SQLite, *time.Time) {
	t.Helper()
	st, err := store.OpenSQLite(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	now := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	l := New(Options{Store: st, Vault: &memVault{}, Now: func() time.Time { return now }})
	return l, st, &now
}

func TestChainAndVerify(t *testing.T) {
	ctx := context.Background()
	l, st, now := newLog(t)
	if r, _ := l.Verify(ctx); !r.OK {
		t.Fatalf("empty log: %+v", r)
	}
	remote := rpc.Actor{Kind: rpc.ActorRemote, ID: "c1", Name: "Phone"}
	for i := 0; i < 5; i++ {
		*now = now.Add(time.Minute)
		l.Record(ctx, rpc.Actor{}, KindDeviceAdd, "Cam", map[string]any{"n": i, "password": "hunter2", "nested": map[string]any{"token": "x", "ok": 1}})
	}
	l.Record(ctx, remote, KindPTZ, "Cam #1", nil)
	r, err := l.Verify(ctx)
	if err != nil || !r.OK || r.Checked != 6 {
		t.Fatalf("verify: %+v %v", r, err)
	}
	list, next, err := l.List(ctx, Query{Limit: 4})
	if err != nil || len(list) != 4 || next == 0 || list[0].Kind != KindPTZ || list[0].Actor.Name != "Phone" {
		t.Fatalf("list: %+v %d %v", list, next, err)
	}
	for _, e := range list {
		if _, bad := e.Detail["password"]; bad {
			t.Fatal("a password reached the log")
		}
		if n, ok := e.Detail["nested"].(map[string]any); ok {
			if _, bad := n["token"]; bad {
				t.Fatal("a nested token reached the log")
			}
		}
	}
	rest, next2, _ := l.List(ctx, Query{Before: next})
	if len(rest) != 2 || next2 != 0 {
		t.Fatalf("page 2: %d %d", len(rest), next2)
	}
	if got, _, _ := l.List(ctx, Query{Actor: "c1"}); len(got) != 1 {
		t.Fatalf("actor filter: %d", len(got))
	}
	if got, _, _ := l.List(ctx, Query{Kinds: []string{"device"}}); len(got) != 5 {
		t.Fatalf("kind filter: %d", len(got))
	}

	// Editing an entry is found.
	if _, err := st.DB().Exec(`UPDATE audit_log SET target = 'Other' WHERE id = 3`); err != nil {
		t.Fatal(err)
	}
	if r, _ := l.Verify(ctx); r.OK || r.BadID != 3 || r.Problem != ProblemEdited {
		t.Fatalf("edit: %+v", r)
	}
	st.DB().Exec(`UPDATE audit_log SET target = 'Cam' WHERE id = 3`)
	if r, _ := l.Verify(ctx); !r.OK {
		t.Fatalf("restored: %+v", r)
	}
	// Removing one in the middle is found.
	st.DB().Exec(`DELETE FROM audit_log WHERE id = 4`)
	if r, _ := l.Verify(ctx); r.OK || r.BadID != 5 || r.Problem != ProblemMissing {
		t.Fatalf("delete: %+v", r)
	}
}

func TestTruncateAndPrune(t *testing.T) {
	ctx := context.Background()
	l, st, now := newLog(t)
	for i := 0; i < 4; i++ {
		l.Record(ctx, rpc.Actor{}, KindSettings, "k", nil)
		*now = now.Add(100 * 24 * time.Hour)
	}
	// Removing the newest entry is found through the vault copy.
	st.DB().Exec(`DELETE FROM audit_log WHERE id = 4`)
	if r, _ := l.Verify(ctx); r.OK || r.Problem != ProblemTruncated {
		t.Fatalf("truncate: %+v", r)
	}
	// Fresh log: pruning keeps the chain checkable.
	l, st, now = newLog(t)
	for i := 0; i < 6; i++ {
		l.Record(ctx, rpc.Actor{}, KindSettings, "k", nil)
		*now = now.Add(100 * 24 * time.Hour)
	}
	// Entries at day 0,100,...,500; now = day 600; retention 365 removes 0,100,200.
	if err := l.Prune(ctx); err != nil {
		t.Fatal(err)
	}
	list, _, _ := l.List(ctx, Query{})
	if len(list) != 4 || list[0].Kind != KindAuditPruned || list[0].Actor.Kind != rpc.ActorSystem {
		t.Fatalf("after prune: %+v", list)
	}
	if r, _ := l.Verify(ctx); !r.OK || r.FirstID != 4 {
		t.Fatalf("verify after prune: %+v", r)
	}
	// Deleting the oldest kept entry is found.
	st.DB().Exec(`DELETE FROM audit_log WHERE id = 4`)
	if r, _ := l.Verify(ctx); r.OK || r.Problem != ProblemStart {
		t.Fatalf("start: %+v", r)
	}
	st.SetSetting(ctx, KeyRetention, "30")
	if l.Retention(ctx) != 30*24*time.Hour {
		t.Fatal("retention setting")
	}
}

func TestCSV(t *testing.T) {
	ctx := context.Background()
	l, _, _ := newLog(t)
	l.Record(ctx, rpc.Actor{Kind: rpc.ActorRemote, ID: "c", Name: "=HYPERLINK(1)"}, KindPTZ, "Cam", map[string]any{"a": 1})
	l.Record(ctx, rpc.Actor{}, KindDeviceRemove, "Cam 2", nil)
	var b bytes.Buffer
	n, err := l.WriteCSV(ctx, &b, Query{})
	if err != nil || n != 2 {
		t.Fatal(n, err)
	}
	rows, err := csv.NewReader(&b).ReadAll()
	if err != nil || len(rows) != 3 || strings.Join(rows[0], ",") != strings.Join(CSVHeader, ",") {
		t.Fatalf("%v %v", rows, err)
	}
	if rows[1][5] != "'=HYPERLINK(1)" || rows[1][0] != "1" || rows[2][8] != rows[1][9] {
		t.Fatalf("rows: %v", rows[1:])
	}
}
