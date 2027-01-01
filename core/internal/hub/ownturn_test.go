package hub

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/cfturn"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func TestOwnTURNKey(t *testing.T) {
	const id, token = "0123456789abcdef0123456789abcdef", "made-up-token"
	var status, asked atomic.Int32
	status.Store(201)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(401)
			return
		}
		w.WriteHeader(int(status.Load()))
		_, _ = io.WriteString(w, `{"iceServers":[{"urls":["turn:s:3478?transport=udp"],"username":"u","credential":"c"}]}`)
	}))
	defer srv.Close()
	now := time.Now()
	var opts Options
	s, _, _ := newServiceWith(t, func(o *Options) {
		o.TURN = &cfturn.Client{API: srv.URL}
		o.Now = func() time.Time { return now }
		opts = *o
	})
	ctx := context.Background()
	if s.OwnTURN(ctx) != nil || s.status().OwnTURN != nil {
		t.Fatal("TURN without a key")
	}
	for _, bad := range []rpc.HubTURNSetParams{{KeyID: "abc", Token: token}, {KeyID: id}, {Token: token}, {KeyID: id, Token: "a b"}, {KeyID: id, Token: "wrong"}} {
		if _, err := call[rpc.HubStatus](t, s.turnSet, bad); code(err) != rpc.CodeInvalid {
			t.Fatalf("%+v: %v", bad, err)
		}
	}
	status.Store(500)
	good := rpc.HubTURNSetParams{KeyID: " " + id, Token: token + "\n"}
	if _, err := call[rpc.HubStatus](t, s.turnSet, good); code(err) != rpc.CodeUnreachable || s.status().OwnTURN != nil {
		t.Fatalf("saved without an answer: %v", err)
	}
	status.Store(201)
	st, err := call[rpc.HubStatus](t, s.turnSet, good)
	if err != nil || st.OwnTURN == nil || st.OwnTURN.KeyID != id || st.OwnTURN.State != rpc.OwnTURNOK {
		t.Fatalf("%+v %v", st.OwnTURN, err)
	}
	if b, _ := json.Marshal(st); strings.Contains(string(b), token) {
		t.Fatal("the token is in the status")
	}
	if ice := s.OwnTURN(ctx); len(ice) != 1 || ice[0].Credential != "c" {
		t.Fatalf("%+v", ice)
	}

	// After a failure the relay's TURN is used without asking, for a while.
	status.Store(401)
	if s.OwnTURN(ctx) != nil || s.status().OwnTURN.State != rpc.OwnTURNRefused {
		t.Fatal("failure not reported")
	}
	status.Store(201)
	n := asked.Load()
	if s.OwnTURN(ctx) != nil || asked.Load() != n {
		t.Fatal("asked again at once")
	}
	now = now.Add(ownTURNPause)
	if s.OwnTURN(ctx) == nil || s.status().OwnTURN.State != rpc.OwnTURNOK {
		t.Fatal("not tried again")
	}

	// Kept over a restart, gone once removed.
	s2, err := New(ctx, opts)
	if err != nil || s2.OwnTURN(ctx) == nil {
		t.Fatal("not kept", err)
	}
	if st, err := call[rpc.HubStatus](t, s.turnSet, rpc.HubTURNSetParams{}); err != nil || st.OwnTURN != nil || s.OwnTURN(ctx) != nil {
		t.Fatal("not removed", err)
	}
	if _, err := opts.Vault.Get(keyOwnTURN); err == nil {
		t.Fatal("still in the vault")
	}
}
