package notify_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
)

func TestPersonMessage(t *testing.T) {
	h := newHook(t)
	e := newEnv(t, nil)
	ctx := context.Background()
	p := notify.PersonSeen{PersonID: "p1", Name: "Con gái", DeviceID: "nowhere", Channel: 2, At: time.Now(), Picture: []byte("jpeg")}
	if to := e.n.Person(ctx, p); len(to) != 0 {
		t.Errorf("nothing set up, sent to %v", to)
	}
	addr := h.srv.URL + "/hook"
	// Quiet all day but one minute an hour ago: only a test gets through.
	from, to := time.Now().Add(-59*time.Minute).Format("15:04"), time.Now().Add(-time.Hour).Format("15:04")
	if err := e.n.SetWebhookConfig(ctx, notify.WebhookConfig{Enabled: true, QuietStart: from, QuietEnd: to}, &addr, nil); err != nil {
		t.Fatal(err)
	}
	if got := e.n.Person(ctx, p); len(got) != 0 {
		t.Errorf("in quiet hours, sent to %v", got)
	}
	p.Test = true
	if got := e.n.Person(ctx, p); len(got) != 1 {
		t.Fatalf("test sent to %v", got)
	}
	for i := 0; len(h.list()) == 0 && i < 100; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	calls := h.list()
	if len(calls) != 1 {
		t.Fatalf("%d calls", len(calls))
	}
	b := calls[0].body
	if b.Type != "vnvr.person" || b.Person == nil || b.Person.Name != "Con gái" || !b.Person.Test || b.Picture == "" || !strings.Contains(b.Text, "Con gái") {
		t.Errorf("body = %+v", b)
	}
}
