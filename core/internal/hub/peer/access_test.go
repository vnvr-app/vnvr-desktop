package peer_test

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/peer"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/session"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

type fakeAdmin struct {
	mu      sync.Mutex
	revoked []string
	by      rpc.Actor
}

func (f *fakeAdmin) AccessList(_ context.Context, caller string) (proto.AccessList, error) {
	return proto.AccessList{Clients: []proto.AccessEntry{{ID: caller, Self: true}, {ID: "inst", Access: "maintenance"}}}, nil
}
func (f *fakeAdmin) AccessRevoke(_ context.Context, a rpc.Actor, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revoked, f.by = append(f.revoked, id), a
	return nil
}

type auditLog struct {
	mu    sync.Mutex
	kinds []string
}

func (a *auditLog) rec(_ context.Context, act rpc.Actor, kind, _ string, _ map[string]any) {
	a.mu.Lock()
	a.kinds = append(a.kinds, kind+"|"+act.Kind+"|"+act.Name)
	a.mu.Unlock()
}

func (a *auditLog) list() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.kinds...)
}

func TestOwnerAccessRemote(t *testing.T) {
	adm, al := &fakeAdmin{}, &auditLog{}
	e := setupWith(t, store.HubClient{Role: "owner"}, func(o *peer.Options) { o.Admin = adm; o.Audit = al.rec })
	s, err := e.dial(t)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var l proto.AccessList
	if err := s.RPC.Call(ctx, proto.MethodAccessList, struct{}{}, &l); err != nil || len(l.Clients) != 2 || !l.Clients[0].Self {
		t.Fatalf("list %+v %v", l, err)
	}
	if err := s.RPC.Call(ctx, proto.MethodAccessRevoke, proto.AccessRevoke{ID: "inst"}, nil); err != nil {
		t.Fatal(err)
	}
	adm.mu.Lock()
	if len(adm.revoked) != 1 || adm.by.Kind != rpc.ActorRemote || adm.by.Name != "Laptop" {
		t.Fatalf("revoke %+v %+v", adm.revoked, adm.by)
	}
	adm.mu.Unlock()
	s.Close()
	for i := 0; i < 200; i++ {
		if k := al.list(); len(k) == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if k := al.list(); len(k) != 2 || k[0] != "session.start|remote|Laptop" || k[1] != "session.end|remote|Laptop" {
		t.Fatalf("audit %v", k)
	}
}

func TestOperatorNoAccessAdmin(t *testing.T) {
	e := setupWith(t, store.HubClient{Role: "operator"}, func(o *peer.Options) { o.Admin = &fakeAdmin{} })
	s, err := e.dial(t)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	err = s.RPC.Call(context.Background(), proto.MethodAccessList, struct{}{}, nil)
	var re *rpc.Error
	if !errors.As(err, &re) || re.Code != rpc.CodeForbidden {
		t.Fatalf("operator: %v", err)
	}
}

func TestExpiredMaintenanceRefused(t *testing.T) {
	e := setupWith(t, store.HubClient{Role: "operator", Access: store.AccessMaintenance, ExpiresAt: time.Now().Add(-time.Minute)}, nil)
	if _, err := e.dial(t); !errors.Is(err, session.ErrNotPaired) {
		t.Fatalf("expired: %v", err)
	}
}

// The owner changes what a connected phone may do: it is told at once, and
// its next list holds only the cameras and groups it may see.
func TestAccessChangeReachesTheClient(t *testing.T) {
	e := setup(t, "owner", nil)
	s, err := e.dial(t)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var dl rpc.DevicesListResult
	if err := s.RPC.Call(t.Context(), "devices.list", struct{}{}, &dl); err != nil || len(dl.Groups) != 2 || len(dl.Order["d1"]) != 2 {
		t.Fatalf("owner list %+v %v", dl, err)
	}
	c, err := e.st.GetHubClient(t.Context(), proto.ID(e.cl.Public().(ed25519.PublicKey)))
	if err != nil {
		t.Fatal(err)
	}
	c.Role, c.Channels = "viewer", []store.HubChan{{DeviceID: "d1", Channel: 2}}
	e.mgr.UpdateClient(c)
	timeout := time.After(5 * time.Second)
	for {
		select {
		case n := <-s.Notifications():
			if n.Method != rpc.NotifyDevicesChanged {
				continue
			}
			b, _ := json.Marshal(n.Params)
			var a proto.AccessNow
			if json.Unmarshal(b, &a) != nil || a.Role != proto.RoleViewer || len(a.Perms) != 1 {
				t.Fatalf("params %s", b)
			}
		case <-timeout:
			t.Fatal("not told")
		}
		break
	}
	dl = rpc.DevicesListResult{}
	if err := s.RPC.Call(t.Context(), "devices.list", struct{}{}, &dl); err != nil {
		t.Fatal(err)
	}
	if len(dl.Devices) != 1 || len(dl.Groups) != 0 || len(dl.Order) != 1 || len(dl.Order["d1"]) != 1 {
		t.Fatalf("viewer list %+v", dl)
	}
}

// A phone that may talk reaches talk.* with its own session (the app ties a
// talk to the session that opened it); a viewer does not.
func TestTalkNeedsItsPermission(t *testing.T) {
	for role, want := range map[string]bool{"operator": true, "viewer": false} {
		t.Run(role, func(t *testing.T) {
			e := setup(t, role, nil)
			var opened, wrote uint64
			e.srv.Handle("talk.open", func(_ context.Context, x *rpc.Session, _ json.RawMessage) (any, error) {
				opened = x.ID
				return rpc.TalkOpenResult{TalkID: "k1", SampleRate: 8000}, nil
			})
			e.srv.Handle("talk.data", func(_ context.Context, x *rpc.Session, _ json.RawMessage) (any, error) {
				wrote = x.ID
				return struct{}{}, nil
			})
			s, err := e.dial(t)
			if err != nil {
				t.Fatal(err)
			}
			err = s.RPC.Call(context.Background(), "talk.open", rpc.PTZChannelParams{DeviceID: "d1", Channel: 1}, nil)
			err2 := s.RPC.Call(context.Background(), "talk.data", rpc.TalkDataParams{TalkID: "k1", Data: []byte{0, 0}}, nil)
			if (err == nil) != want || (err2 == nil) != want {
				t.Fatalf("talk.open: %v, talk.data: %v", err, err2)
			}
			if want && (opened == 0 || opened != wrote) {
				t.Fatalf("sessions %d and %d", opened, wrote)
			}
		})
	}
}
