package hub

import (
	"crypto/ed25519"
	"sync"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

type fakeAnnouncer struct {
	mu   sync.Mutex
	on   bool
	info func() proto.DiscoverInfo
}

func (f *fakeAnnouncer) Start(_ ed25519.PrivateKey, info func() proto.DiscoverInfo) {
	f.mu.Lock()
	f.on, f.info = true, info
	f.mu.Unlock()
}
func (f *fakeAnnouncer) Stop() { f.mu.Lock(); f.on = false; f.mu.Unlock() }
func (f *fakeAnnouncer) state() (bool, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.on {
		return false, ""
	}
	return true, f.info().Name
}

func TestDiscoverableFollowsRoleAndSetting(t *testing.T) {
	fa := &fakeAnnouncer{}
	s, _, _ := newServiceWith(t, func(o *Options) { o.Announcer = fa })
	if on, _ := fa.state(); on {
		t.Fatal("standalone machine is announced")
	}
	hubRole, lan, name := rpc.RoleHub, rpc.RelayLAN, "Shop"
	st, err := call[rpc.HubStatus](t, s.configSet, rpc.HubConfigSetParams{Role: &hubRole, RelayMode: &lan, Name: &name})
	if err != nil || !st.Discoverable {
		t.Fatalf("set hub: %v %+v", err, st)
	}
	if on, n := fa.state(); !on || n != "Shop" {
		t.Fatalf("hub in LAN-only mode not announced: %v %q", on, n)
	}
	off := false
	if st, err = call[rpc.HubStatus](t, s.configSet, rpc.HubConfigSetParams{Discoverable: &off}); err != nil || st.Discoverable {
		t.Fatalf("turn off: %v %+v", err, st)
	}
	if on, _ := fa.state(); on {
		t.Fatal("still announced after turning off")
	}
	if v, _ := s.o.Store.GetSetting(t.Context(), keyDiscoverable); v != "false" {
		t.Fatalf("setting %q", v)
	}
	on := true
	if _, err = call[rpc.HubStatus](t, s.configSet, rpc.HubConfigSetParams{Discoverable: &on}); err != nil {
		t.Fatal(err)
	}
	standalone := rpc.RoleStandalone
	if _, err = call[rpc.HubStatus](t, s.configSet, rpc.HubConfigSetParams{Role: &standalone}); err != nil {
		t.Fatal(err)
	}
	if on, _ := fa.state(); on {
		t.Fatal("announced after leaving the Hub role")
	}
}

type fakeDirect struct {
	mu   sync.Mutex
	port int
	on   bool
}

func (f *fakeDirect) Start(_ ed25519.PrivateKey, port int) {
	f.mu.Lock()
	f.on, f.port = true, port
	f.mu.Unlock()
}
func (f *fakeDirect) Stop()     { f.mu.Lock(); f.on = false; f.mu.Unlock() }
func (f *fakeDirect) Port() int { f.mu.Lock(); defer f.mu.Unlock(); return f.port }
func (f *fakeDirect) Addrs() []string {
	return []string{"192.168.1.10:41234"}
}

func TestDirectPortSavedAndAnnounced(t *testing.T) {
	fa, fd := &fakeAnnouncer{}, &fakeDirect{}
	s, _, _ := newServiceWith(t, func(o *Options) { o.Announcer, o.Direct = fa, fd })
	hubRole, lan := rpc.RoleHub, rpc.RelayLAN
	if _, err := call[rpc.HubStatus](t, s.configSet, rpc.HubConfigSetParams{Role: &hubRole, RelayMode: &lan}); err != nil {
		t.Fatal(err)
	}
	if !fd.on {
		t.Fatal("LAN-only Hub does not accept direct connections")
	}
	fd.port = 41234
	s.DirectPort(41234)
	if fa.info().Port != 41234 {
		t.Fatalf("announced %+v", fa.info())
	}
	// The next start uses the saved port.
	s2, err := New(t.Context(), s.o)
	if err != nil || s2.directPort != 41234 {
		t.Fatalf("saved port %d %v", s2.directPort, err)
	}
	standalone := rpc.RoleStandalone
	if _, err := call[rpc.HubStatus](t, s.configSet, rpc.HubConfigSetParams{Role: &standalone}); err != nil || fd.on {
		t.Fatalf("still listening after leaving the Hub role: %v", err)
	}
}

func TestRemoteDirectSaved(t *testing.T) {
	s, _, _ := newService(t)
	s.mu.Lock()
	s.remote = &RemoteLink{HubID: "h1", HubName: "Shop"}
	s.mu.Unlock()
	s.RemoteDirect("other", []string{"192.168.1.9:1"})
	s.RemoteDirect("h1", []string{"192.168.1.10:41234"})
	s2, err := New(t.Context(), s.o)
	if err != nil || s2.remote == nil || s2.remote.HubName != "Shop" || len(s2.remote.Direct) != 1 || s2.remote.Direct[0] != "192.168.1.10:41234" {
		t.Fatalf("saved %+v %v", s2.remote, err)
	}
}
