package app

import (
	"context"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// Debug mode ends 24 hours after it was turned on, across restarts too.
func TestDebugModeExpires(t *testing.T) {
	st, err := store.OpenSQLite(context.Background(), t.TempDir()+"/core.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var on bool
	start := func() *App {
		a := New(Deps{Store: st, SetDebug: func(v bool) { on = v }})
		t.Cleanup(func() { a.folStop(); a.folWG.Wait() })
		a.startDebug(context.Background())
		return a
	}
	a := start()
	a.diag.debugMu.Lock()
	err = a.setDebugLocked(context.Background(), time.Now().Add(debugFor))
	a.diag.debugMu.Unlock()
	if err != nil || !on {
		t.Fatal(err, on)
	}
	on = false
	a = start()
	if !on {
		t.Fatal("not resumed after a restart")
	}
	a.expireDebug(context.Background(), time.Now().Add(debugFor-time.Minute))
	if !on {
		t.Fatal("ended early")
	}
	a.expireDebug(context.Background(), time.Now().Add(debugFor+time.Minute))
	if on {
		t.Fatal("still on after 24 h")
	}
	if v, _ := st.GetSetting(context.Background(), debugKey); v != "" {
		t.Fatal("setting left:", v)
	}
}
