package vnvrmobile

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
)

// Close stops a Connect that is under way, at once, without a session left
// behind or an "offline" state that belongs to no current connection.
func TestCloseCancelsConnect(t *testing.T) {
	reached := make(chan struct{}, 1)
	hold := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		reached <- struct{}{}
		<-hold
	}))
	defer srv.Close()
	defer close(hold)
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	grant, _ := json.Marshal(proto.PairGrant{V: 1, HubID: proto.ID(pub), HubPub: proto.B64(pub),
		Relay: strings.Replace(srv.URL, "http", "ws", 1)})
	id, _ := GenerateIdentity()
	c, err := NewClient(id, "")
	if err != nil {
		t.Fatal(err)
	}
	ls := &listener{closed: make(chan string, 1)}
	c.SetListener(ls)
	res := make(chan error, 1)
	go func() { res <- c.Connect(string(grant)) }()
	<-reached
	c.Close()
	select {
	case err := <-res:
		if !errors.Is(err, ErrCanceled) || ErrorCode(err.Error()) != "canceled" {
			t.Fatalf("got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Close did not stop the Connect under way")
	}
	ls.mu.Lock()
	defer ls.mu.Unlock()
	if len(ls.states) != 1 || ls.states[0] != "connecting" {
		t.Fatalf("states %v", ls.states)
	}
}
