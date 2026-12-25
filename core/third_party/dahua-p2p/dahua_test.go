package dahua

import (
	"errors"
	"testing"
	"time"

	"github.com/blackjid/dahua-p2p/tunnel"
)

func TestFindAvailableSessionUsesReservations(t *testing.T) {
	key := sessionKeyFor(Config{Serial: "device", MaxRealms: 2})
	client := &Client{tunnel: &tunnel.Tunnel{}}
	session := &managedSession{client: client, refCount: 2, maxRealms: 2}
	manager := NewSessionManager()
	manager.sessions[key] = []*managedSession{session}

	if got := manager.findAvailableSession(key); got != nil {
		t.Fatal("full session was returned before its reserved realms were dialed")
	}

	session.refCount--
	if got := manager.findAvailableSession(key); got != session {
		t.Fatal("session with a free reservation was not returned")
	}
}

func TestClosedSessionManagerRejectsAcquire(t *testing.T) {
	manager := NewSessionManager()
	manager.CloseAll()

	if _, err := manager.Acquire(Config{}); !errors.Is(err, ErrSessionManagerClosed) {
		t.Fatalf("Acquire after CloseAll = %v, want ErrSessionManagerClosed", err)
	}
}

func TestFixedPortAtCapacityDoesNotOpenSecondTunnel(t *testing.T) {
	cfg := Config{Serial: "device", P2PPort: 5000, MaxRealms: 1}
	key := sessionKeyFor(cfg)
	manager := NewSessionManager()
	manager.sessions[key] = []*managedSession{{
		client:    &Client{tunnel: &tunnel.Tunnel{}},
		refCount:  1,
		maxRealms: 1,
	}}

	if _, err := manager.Acquire(cfg); !errors.Is(err, ErrFixedPortCapacity) {
		t.Fatalf("Acquire at fixed-port capacity = %v, want ErrFixedPortCapacity", err)
	}
}

func TestSessionKeyIncludesTunnelConfiguration(t *testing.T) {
	base := Config{Serial: "device", Username: "user", Password: "pass", P2PPort: 5000, MaxRealms: 4}
	want := sessionKeyFor(base)

	tests := []Config{
		{Serial: "other", Username: "user", Password: "pass", P2PPort: 5000, MaxRealms: 4},
		{Serial: "device", Username: "other", Password: "pass", P2PPort: 5000, MaxRealms: 4},
		{Serial: "device", Username: "user", Password: "other", P2PPort: 5000, MaxRealms: 4},
		{Serial: "device", Username: "user", Password: "pass", P2PPort: 5001, MaxRealms: 4},
		{Serial: "device", Username: "user", Password: "pass", P2PPort: 5000, MaxRealms: 5},
	}
	for _, cfg := range tests {
		if got := sessionKeyFor(cfg); got == want {
			t.Fatalf("configuration did not change session key: %+v", cfg)
		}
	}
}

func TestStaleSessionIsNotHandedOut(t *testing.T) {
	key := sessionKeyFor(Config{Serial: "device", MaxRealms: 2})
	// Created long ago and never heard from: the device went silent.
	client := &Client{tunnel: &tunnel.Tunnel{}, created: time.Now().Add(-time.Minute)}
	session := &managedSession{client: client, refCount: 1, maxRealms: 2}
	manager := NewSessionManager()
	manager.sessions[key] = []*managedSession{session}

	if got := manager.findAvailableSession(key); got != nil {
		t.Fatal("a silent tunnel was handed out")
	}
	if !client.IsRetired() {
		t.Fatal("a silent tunnel was not retired")
	}
}

func TestNewSessionIsNotStale(t *testing.T) {
	client := &Client{tunnel: &tunnel.Tunnel{}, created: time.Now()}
	if client.IsStale() {
		t.Fatal("a tunnel just made counts as stale before its first heartbeat")
	}
}

func TestResetKeepsManagerOpen(t *testing.T) {
	manager := NewSessionManager()
	manager.Reset()
	if _, err := manager.Acquire(Config{}); errors.Is(err, ErrSessionManagerClosed) {
		t.Fatal("Reset closed the manager")
	}
}
