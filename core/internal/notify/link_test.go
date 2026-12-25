package notify_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
)

func waitLink(t *testing.T, n *notify.Notifier, id, want string) notify.LinkState {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		st := n.LinkStatus(id)
		if st.State == want {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("link state %q, want %q (%v)", st.State, want, st.Err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestVerify(t *testing.T) {
	e := newEnv(t, nil)
	ctx := context.Background()
	if _, err := e.n.Verify(ctx, notify.Telegram, nil); !errors.Is(err, notify.ErrNoToken) {
		t.Fatalf("nothing saved: %v", err)
	}
	tok := token
	info, err := e.n.Verify(ctx, notify.Telegram, &tok)
	if err != nil || info.ID != "4242" || info.Name != "VNVR Test (@vnvr_test_bot)" {
		t.Fatalf("verify %+v %v", info, err)
	}
	wrong := "123:wrongwrongwrongwrongwrong"
	if _, err := e.n.Verify(ctx, notify.Telegram, &wrong); !errors.Is(err, notify.ErrBadToken) {
		t.Fatalf("wrong token: %v", err)
	}
	if _, m := e.n.Config(ctx); m != "" {
		t.Fatal("verify saved the token")
	}
}

func TestLinkTelegramChat(t *testing.T) {
	e := newEnv(t, nil)
	ctx := context.Background()
	e.api.Push("1001", "Old", "a message from before the code") // skipped
	tok := token
	st, err := e.n.StartLink(ctx, notify.Telegram, &tok, false)
	if err != nil || st.State != notify.LinkWaiting || len(st.Code) != 6 || st.BotName == "" {
		t.Fatalf("start %+v %v", st, err)
	}
	e.api.Push("-100200", "Family", "hello")
	e.api.Push("-100200", "Family", "code "+st.Code)
	done := waitLink(t, e.n, notify.Telegram, notify.LinkLinked)
	if done.ChatID != "-100200" || done.ChatName != "Family" || done.Code != "" {
		t.Fatalf("linked %+v", done)
	}
	c, masked := e.n.Config(ctx)
	if !c.Enabled || !slices.Equal(c.ChatIDs, []string{"-100200"}) || masked == "" {
		t.Fatalf("saved %+v %q", c, masked)
	}
	m := waitMsgs(t, e.api, 1)
	if m[0].ChatID != "-100200" || !strings.Contains(m[0].Text, "VNVR") {
		t.Fatalf("confirmation %+v", m)
	}
	if !slices.Equal(e.n.Ready(ctx), []string{notify.Telegram}) {
		t.Fatal("not ready after linking")
	}
}

func TestLinkZaloWebhookAndCancel(t *testing.T) {
	zapi := fakes.NewTelegramAPI(zaloToken, "6ede9afa66b88fe6d6a9")
	zapi.Zalo = true
	zapi.SetWebhook(true)
	t.Cleanup(zapi.Close)
	e := newEnv(t, func(o *notify.Options) { o.ZaloURL = zapi.URL(); o.LinkPoll = 50 * time.Millisecond })
	ctx := context.Background()
	z := zaloToken
	if _, err := e.n.StartLink(ctx, notify.Zalo, &z, false); !errors.Is(err, notify.ErrWebhookSet) {
		t.Fatalf("webhook: %v", err)
	}
	st, err := e.n.StartLink(ctx, notify.Zalo, &z, true)
	if err != nil || st.BotName != "Bot VNVR Test" {
		t.Fatalf("start %+v %v", st, err)
	}
	// Cancel, then start again: the old code no longer links.
	e.n.CancelLink(notify.Zalo)
	if e.n.LinkStatus(notify.Zalo).State != notify.LinkStopped {
		t.Fatal("not stopped")
	}
	st2, err := e.n.StartLink(ctx, notify.Zalo, nil, false)
	if !errors.Is(err, notify.ErrNoToken) {
		t.Fatalf("token was saved before linking: %+v %v", st2, err)
	}
	st2, err = e.n.StartLink(ctx, notify.Zalo, &z, false)
	if err != nil {
		t.Fatal(err)
	}
	zapi.Push("6ede9afa66b88fe6d6a9", "Ted", st.Code+"x")
	time.Sleep(150 * time.Millisecond)
	if e.n.LinkStatus(notify.Zalo).State != notify.LinkWaiting {
		t.Fatal("old code linked")
	}
	zapi.Push("6ede9afa66b88fe6d6a9", "Ted", st2.Code)
	done := waitLink(t, e.n, notify.Zalo, notify.LinkLinked)
	if done.ChatID != "6ede9afa66b88fe6d6a9" || done.ChatName != "Ted" {
		t.Fatalf("linked %+v", done)
	}
	if c, _ := e.n.ZaloConfig(ctx); !c.Enabled || len(c.ChatIDs) != 1 {
		t.Fatalf("saved %+v", c)
	}
}

func TestLinkExpires(t *testing.T) {
	now := time.Now()
	e := newEnv(t, func(o *notify.Options) {
		o.Now = func() time.Time { return now.Add(-notify.LinkTTL + 100*time.Millisecond) }
		o.LinkPoll = 30 * time.Millisecond
	})
	tok := token
	if _, err := e.n.StartLink(context.Background(), notify.Telegram, &tok, false); err != nil {
		t.Fatal(err)
	}
	waitLink(t, e.n, notify.Telegram, notify.LinkExpired)
}
