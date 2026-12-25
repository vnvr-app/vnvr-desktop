package hub

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/pairing"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

type fakeSessions struct {
	mu      sync.Mutex
	started string
	licence string
	usage   *proto.RelayUsage
	asked   int
	closed  []string
	updated []store.HubClient
}

func (f *fakeSessions) Start(_ ed25519.PrivateKey, url, licence string) {
	f.mu.Lock()
	f.started, f.licence = url, licence
	f.mu.Unlock()
}
func (f *fakeSessions) Usage() (*proto.RelayUsage, string, time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.usage, "", time.Time{}
}
func (f *fakeSessions) AskUsage()                    { f.mu.Lock(); f.asked++; f.mu.Unlock() }
func (f *fakeSessions) Stop(string)                  { f.mu.Lock(); f.started = ""; f.mu.Unlock() }
func (f *fakeSessions) RelayState() (string, string) { return "online", "" }
func (f *fakeSessions) List() []rpc.HubSession       { return nil }
func (f *fakeSessions) Close(string, string) bool    { return false }
func (f *fakeSessions) CloseClient(id, _ string) {
	f.mu.Lock()
	f.closed = append(f.closed, id)
	f.mu.Unlock()
}
func (f *fakeSessions) UpdateClient(c store.HubClient) {
	f.mu.Lock()
	f.updated = append(f.updated, c)
	f.mu.Unlock()
}
func (f *fakeSessions) Online(string) bool { return false }

type fakeRemote struct {
	mu   sync.Mutex
	link *RemoteLink
}

func (f *fakeRemote) Start(_ context.Context, l RemoteLink) { f.mu.Lock(); f.link = &l; f.mu.Unlock() }
func (f *fakeRemote) Stop()                                 { f.mu.Lock(); f.link = nil; f.mu.Unlock() }
func (f *fakeRemote) Status() *rpc.RemoteHub {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.link == nil {
		return nil
	}
	return &rpc.RemoteHub{HubID: f.link.HubID, Name: f.link.HubName, State: "connecting", Role: string(f.link.Role)}
}

func newService(t *testing.T) (*Service, *fakeSessions, *fakeRemote) {
	t.Helper()
	return newServiceWith(t, nil)
}

func newServiceWith(t *testing.T, mod func(*Options)) (*Service, *fakeSessions, *fakeRemote) {
	t.Helper()
	st, err := store.OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	fs, fr := &fakeSessions{}, &fakeRemote{}
	o := Options{Vault: fakes.NewMemVault(), Store: st, Sessions: fs, Remote: fr,
		Pairing: pairing.Options{Addrs: func() ([]net.IP, error) { return []net.IP{net.IPv4(127, 0, 0, 1)}, nil }}}
	if mod != nil {
		mod(&o)
	}
	s, err := New(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	s.Start()
	t.Cleanup(s.Close)
	return s, fs, fr
}

func call[T any](t *testing.T, h rpc.Handler, params any) (T, error) {
	t.Helper()
	var out T
	b, _ := json.Marshal(params)
	res, err := h(context.Background(), nil, b)
	if err != nil {
		return out, err
	}
	rb, _ := json.Marshal(res)
	if err := json.Unmarshal(rb, &out); err != nil {
		t.Fatal(err)
	}
	return out, nil
}

func ptr[T any](v T) *T { return &v }

func code(err error) int {
	var re *rpc.Error
	if errors.As(err, &re) {
		return re.Code
	}
	return 0
}

func TestConfig(t *testing.T) {
	s, fs, _ := newService(t)
	st, _ := call[rpc.HubStatus](t, func(ctx context.Context, x *rpc.Session, r json.RawMessage) (any, error) { return s.status(), nil }, nil)
	if st.Role != rpc.RoleStandalone || st.HubID != "" || st.Relay.Mode != rpc.RelayCloud {
		t.Fatalf("default %+v", st)
	}
	if _, err := call[rpc.HubStatus](t, s.configSet, rpc.HubConfigSetParams{Role: ptr(rpc.RoleClient)}); code(err) != rpc.CodeInvalid {
		t.Fatalf("client without hub: %v", err)
	}
	for _, u := range []string{"http://relay.example", "ws://relay.example", "wss://user:pw@relay.example", "relay.example"} {
		if _, err := call[rpc.HubStatus](t, s.configSet, rpc.HubConfigSetParams{RelayMode: ptr(rpc.RelaySelf), RelayURL: ptr(u)}); code(err) != rpc.CodeInvalid {
			t.Errorf("accepted %s: %v", u, err)
		}
	}
	st, err := call[rpc.HubStatus](t, s.configSet, rpc.HubConfigSetParams{Role: ptr(rpc.RoleHub), RelayMode: ptr(rpc.RelaySelf), RelayURL: ptr("ws://127.0.0.1:8090/")})
	if err != nil || st.Role != rpc.RoleHub || st.HubID == "" || st.Relay.URL != "ws://127.0.0.1:8090" {
		t.Fatalf("hub: %+v %v", st, err)
	}
	if fs.started != "ws://127.0.0.1:8090" {
		t.Fatalf("relay not started: %q", fs.started)
	}
	// The key survives a restart: same hub id.
	s2, err := New(context.Background(), s.o)
	if err != nil || s2.status().HubID != st.HubID || s2.Role() != rpc.RoleHub {
		t.Fatalf("reload: %+v", s2.status())
	}
	if _, err := call[rpc.HubStatus](t, s.configSet, rpc.HubConfigSetParams{Role: ptr(rpc.RoleStandalone)}); err != nil || fs.started != "" {
		t.Fatalf("standalone: %v %q", err, fs.started)
	}
}

func TestPairTwoMachines(t *testing.T) {
	hub, fs, _ := newService(t)
	cl, _, fr := newService(t)
	if _, err := call[rpc.HubStatus](t, hub.configSet, rpc.HubConfigSetParams{Role: ptr(rpc.RoleHub), Name: ptr("Nhà")}); err != nil {
		t.Fatal(err)
	}
	ps, err := call[rpc.PairingState](t, hub.pairStart, rpc.HubPairStartParams{Role: "viewer", Channels: []rpc.HubChan{{DeviceID: "d1", Channel: 1}}})
	if err != nil || ps.Link == "" {
		t.Fatalf("pair.start: %v", err)
	}
	pv, err := call[rpc.HubPreviewResult](t, cl.connectPreview, rpc.HubLinkParams{Link: ps.Link})
	if err != nil || pv.HubName != "Nhà" {
		t.Fatalf("preview: %+v %v", pv, err)
	}
	if _, err := call[rpc.HubPreviewResult](t, hub.connectPreview, rpc.HubLinkParams{Link: ps.Link}); code(err) != rpc.CodeInvalid {
		t.Fatalf("own link: %v", err)
	}
	go func() {
		for i := 0; i < 400; i++ {
			if st := hub.status(); st.Pairing != nil && st.Pairing.Request != nil {
				if st.Pairing.Request.SAS != pv.SAS {
					t.Errorf("SAS differs: %s vs %s", st.Pairing.Request.SAS, pv.SAS)
				}
				_, _ = hub.pairConfirm(context.Background(), nil, json.RawMessage(`{"accept":true}`))
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	st, err := call[rpc.HubStatus](t, cl.connectPair, rpc.HubLinkParams{Link: ps.Link})
	if err != nil || st.Role != rpc.RoleClient || st.Remote == nil || st.Remote.Name != "Nhà" || st.Remote.Role != "viewer" {
		t.Fatalf("pair: %+v %v", st, err)
	}
	if fr.link == nil || fr.link.Relay != DefaultCloudRelay {
		t.Fatalf("remote not started: %+v", fr.link)
	}
	clients, _ := call[rpc.HubClientsResult](t, hub.clientsList, nil)
	if len(clients.Clients) != 1 || clients.Clients[0].Role != "viewer" || len(clients.Clients[0].Channels) != 1 {
		t.Fatalf("clients %+v", clients)
	}
	id := clients.Clients[0].ID
	if _, err := call[struct{}](t, hub.clientsUpdate, rpc.HubClientUpdateParams{ID: id, Role: "operator", Channels: nil}); err != nil || len(fs.updated) != 1 {
		t.Fatalf("update: %v", err)
	}
	if _, err := call[struct{}](t, hub.clientsRevoke, rpc.HubIDParams{ID: id}); err != nil || len(fs.closed) != 1 || fs.closed[0] != id {
		t.Fatalf("revoke: %v %v", err, fs.closed)
	}
	if _, err := call[struct{}](t, hub.clientsRevoke, rpc.HubIDParams{ID: id}); code(err) != rpc.CodeNotFound {
		t.Fatalf("revoke twice: %v", err)
	}
	st, err = call[rpc.HubStatus](t, cl.connectForget, nil)
	if err != nil || st.Role != rpc.RoleStandalone || fr.link != nil {
		t.Fatalf("forget: %+v %v", st, err)
	}
}
