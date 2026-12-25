package hub

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/identity"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/pairing"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

type auditRec struct {
	mu      sync.Mutex
	entries []string
}

func (a *auditRec) record(_ context.Context, act rpc.Actor, kind, target string, _ map[string]any) {
	a.mu.Lock()
	a.entries = append(a.entries, kind+"|"+act.Kind+"|"+target)
	a.mu.Unlock()
}

func (a *auditRec) has(prefix string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, e := range a.entries {
		if strings.HasPrefix(e, prefix) {
			return true
		}
	}
	return false
}

// pairVia pairs cl with hub through link, confirming on the hub.
func pairVia(t *testing.T, hub, cl *Service, link string, allow bool) (rpc.HubStatus, *rpc.PairAsk, error) {
	t.Helper()
	var ask *rpc.PairAsk
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 600; i++ {
			if st := hub.status(); st.Pairing != nil && st.Pairing.Request != nil {
				r := *st.Pairing.Request
				ask = &r
				_, _ = hub.pairConfirm(context.Background(), nil, json.RawMessage(`{"accept":true}`))
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	st, err := call[rpc.HubStatus](t, cl.connectPair, rpc.HubLinkParams{Link: link, AllowMaintenance: allow})
	<-done
	return st, ask, err
}

type handoverEnv struct {
	hub                 *Service
	fs                  *fakeSessions
	installer, customer *Service
	family              *Service
	audit               *auditRec
	now                 time.Time
	mu                  sync.Mutex
	installerOn         bool
	handedTo            string
}

func newHandoverEnv(t *testing.T) *handoverEnv {
	e := &handoverEnv{audit: &auditRec{}, now: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), installerOn: true}
	e.hub, e.fs, _ = newServiceWith(t, func(o *Options) {
		o.Audit = e.audit.record
		o.InstallerMode = func() bool { e.mu.Lock(); defer e.mu.Unlock(); return e.installerOn }
		o.OnHandedOver = func(n string) { e.mu.Lock(); e.installerOn, e.handedTo = false, n; e.mu.Unlock() }
		o.Now = func() time.Time { e.mu.Lock(); defer e.mu.Unlock(); return e.now }
	})
	e.installer, _, _ = newService(t)
	e.customer, _, _ = newService(t)
	e.family, _, _ = newService(t)
	for _, s := range []*Service{e.installer, e.customer, e.family} {
		s.mu.Lock()
		s.name = map[*Service]string{e.installer: "Installer laptop", e.customer: "Customer PC", e.family: "Family tablet"}[s]
		s.mu.Unlock()
	}
	if _, err := call[rpc.HubStatus](t, e.hub.configSet, rpc.HubConfigSetParams{Role: ptr(rpc.RoleHub), Name: ptr("Shop")}); err != nil {
		t.Fatal(err)
	}
	// The installer pairs their own laptop as owner while installing.
	ps, err := call[rpc.PairingState](t, e.hub.pairStart, rpc.HubPairStartParams{Role: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := pairVia(t, e.hub, e.installer, ps.Link, false); err != nil {
		t.Fatal(err)
	}
	// A viewer for the family, paired after installer mode is off.
	e.mu.Lock()
	e.installerOn = false
	e.mu.Unlock()
	ps, _ = call[rpc.PairingState](t, e.hub.pairStart, rpc.HubPairStartParams{Role: "viewer"})
	if _, _, err := pairVia(t, e.hub, e.family, ps.Link, false); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	e.installerOn = true
	e.mu.Unlock()
	return e
}

func (e *handoverEnv) clients(t *testing.T) map[string]rpc.HubClient {
	t.Helper()
	r, err := call[rpc.HubClientsResult](t, e.hub.clientsList, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]rpc.HubClient{}
	for _, c := range r.Clients {
		out[c.Name] = c
	}
	return out
}

func TestHandoverKeepsMaintenance(t *testing.T) {
	e := newHandoverEnv(t)
	cs := e.clients(t)
	if cs["Installer laptop"].Access != store.AccessInstaller || cs["Family tablet"].Access != "" {
		t.Fatalf("tags: %+v", cs)
	}
	ps, err := call[rpc.PairingState](t, e.hub.handoverStart, HandoverStartParams{MaintenanceDays: 30, Installer: "Anh Tú"})
	if err != nil || ps.Handover == nil || ps.Role != "owner" || !strings.Contains(ps.Link, "ho=1") {
		t.Fatalf("start: %+v %v", ps.Handover, err)
	}
	if _, err := call[rpc.PairingState](t, e.hub.handoverStart, HandoverStartParams{MaintenanceDays: 5}); code(err) != rpc.CodeInvalid {
		t.Fatalf("5 days accepted: %v", err)
	}
	ps, _ = call[rpc.PairingState](t, e.hub.handoverStart, HandoverStartParams{MaintenanceDays: 30, Installer: "Anh Tú"})
	pv, err := call[rpc.HubPreviewResult](t, e.customer.connectPreview, rpc.HubLinkParams{Link: ps.Link})
	if err != nil || pv.Handover == nil || pv.Handover.MaintenanceDays != 30 || pv.Handover.Installer != "Anh Tú" {
		t.Fatalf("preview: %+v %v", pv, err)
	}
	st, ask, err := pairVia(t, e.hub, e.customer, ps.Link, true)
	if err != nil || st.Remote == nil || st.Remote.Role != "owner" || st.Remote.Handover == nil {
		t.Fatalf("pair: %+v %v", st, err)
	}
	if ask == nil || ask.Name != "Customer PC" {
		t.Fatalf("ask %+v", ask)
	}
	until := e.now.Add(30 * 24 * time.Hour)
	if !st.Remote.Handover.MaintenanceUntil.Equal(until) {
		t.Fatalf("until %v", st.Remote.Handover.MaintenanceUntil)
	}
	if hs := e.hub.status(); hs.Pairing == nil || hs.Pairing.Handover == nil || !hs.Pairing.Handover.Done ||
		hs.Pairing.Handover.MaintenanceAllowed == nil || !*hs.Pairing.Handover.MaintenanceAllowed {
		t.Fatalf("hub status %+v", hs.Pairing.Handover)
	}
	cs = e.clients(t)
	ins, cust, fam := cs["Installer laptop"], cs["Customer PC"], cs["Family tablet"]
	if cust.Role != "owner" || cust.Access != "" || !cust.ExpiresAt.IsZero() {
		t.Fatalf("customer %+v", cust)
	}
	if ins.Role != "operator" || ins.Access != store.AccessMaintenance || !ins.ExpiresAt.Equal(until) {
		t.Fatalf("installer %+v", ins)
	}
	if fam.Role != "viewer" || fam.Access != "" {
		t.Fatalf("family %+v", fam)
	}
	owners := 0
	for _, c := range cs {
		if c.Role == "owner" {
			owners++
		}
	}
	if owners != 1 {
		t.Fatalf("owners %d", owners)
	}
	e.mu.Lock()
	on, to := e.installerOn, e.handedTo
	e.mu.Unlock()
	if on || to != "Customer PC" || !e.audit.has("hub.handover|local|Customer PC") {
		t.Fatalf("after: %v %q %v", on, to, e.audit.entries)
	}

	// The customer lists access remotely and sees the installer's expiry.
	al, err := e.hub.AccessList(context.Background(), cust.ID)
	if err != nil || len(al.Clients) != 3 {
		t.Fatalf("access list %+v %v", al, err)
	}
	for _, c := range al.Clients {
		if c.ID == cust.ID && !c.Self || c.ID == ins.ID && c.ExpiresAt != until.Unix() {
			t.Fatalf("entry %+v", c)
		}
	}
	// Expiry ends it by itself.
	e.mu.Lock()
	e.now = until.Add(time.Second)
	e.mu.Unlock()
	e.hub.sweep(context.Background())
	cs = e.clients(t)
	if _, ok := cs["Installer laptop"]; ok || len(cs) != 2 {
		t.Fatalf("not expired: %+v", cs)
	}
	if !e.audit.has("hub.maintenanceEnd|system|Installer laptop") {
		t.Fatalf("audit %v", e.audit.entries)
	}
	e.fs.mu.Lock()
	closed := e.fs.closed
	e.fs.mu.Unlock()
	if len(closed) == 0 || closed[len(closed)-1] != ins.ID {
		t.Fatalf("sessions not closed: %v", closed)
	}
}

func TestHandoverRefusedAndRevoke(t *testing.T) {
	e := newHandoverEnv(t)
	ps, _ := call[rpc.PairingState](t, e.hub.handoverStart, HandoverStartParams{MaintenanceDays: 7, Installer: "X"})
	st, _, err := pairVia(t, e.hub, e.customer, ps.Link, false)
	if err != nil || st.Remote.Handover == nil || !st.Remote.Handover.MaintenanceUntil.IsZero() {
		t.Fatalf("pair: %+v %v", st, err)
	}
	cs := e.clients(t)
	if _, ok := cs["Installer laptop"]; ok || len(cs) != 2 {
		t.Fatalf("installer kept although refused: %+v", cs)
	}
	cust, fam := cs["Customer PC"], cs["Family tablet"]
	owner := rpc.Actor{Kind: rpc.ActorRemote, ID: cust.ID, Name: cust.Name}
	if err := e.hub.AccessRevoke(context.Background(), owner, cust.ID); code(err) != rpc.CodeInvalid {
		t.Fatalf("self revoke: %v", err)
	}
	if err := e.hub.AccessRevoke(context.Background(), owner, fam.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.clients(t)["Family tablet"]; ok {
		t.Fatal("not revoked")
	}
	if !e.audit.has("hub.clientRevoke|remote|Family tablet") {
		t.Fatalf("audit %v", e.audit.entries)
	}
}

func TestHandoverOldClientRefusesMaintenance(t *testing.T) {
	// An older client sends no answer: the Hub treats it as "no".
	e := newHandoverEnv(t)
	ps, _ := call[rpc.PairingState](t, e.hub.handoverStart, HandoverStartParams{MaintenanceDays: 30})
	l, err := proto.ParseLink(ps.Link)
	if err != nil || !l.Handover || l.MaintenanceDays != 30 {
		t.Fatalf("link %+v %v", l, err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 600; i++ {
			if st := e.hub.status(); st.Pairing != nil && st.Pairing.Request != nil {
				_, _ = e.hub.pairConfirm(context.Background(), nil, json.RawMessage(`{"accept":true}`))
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	g, err := pairWithNoAnswer(e.customer, l)
	<-done
	if err != nil || g.Handover == nil || g.Handover.MaintenanceUntil != 0 || g.Handover.Removed != 1 {
		t.Fatalf("grant %+v %v", g, err)
	}
}

func pairWithNoAnswer(cl *Service, l proto.PairLink) (proto.PairGrant, error) {
	k, err := identity.Load(cl.o.Vault, identity.ClientKey)
	if err != nil {
		return proto.PairGrant{}, err
	}
	return pairing.Pair(context.Background(), l, k, "Old VNVR", proto.PlatformDesktop)
}
