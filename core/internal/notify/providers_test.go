package notify_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
)

// Made-up Zalo token of the right shape.
const zaloToken = "987654321:ZaloFakeTokenForTests"

type hookCall struct {
	sig  string
	body notify.WebhookPayload
}

// hookServer records webhook calls; status answers them (200 when 0).
type hookServer struct {
	srv    *httptest.Server
	mu     sync.Mutex
	calls  []hookCall
	status []int
}

func newHook(t *testing.T) *hookServer {
	h := &hookServer{}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var p notify.WebhookPayload
		_ = json.Unmarshal(raw, &p)
		h.mu.Lock()
		h.calls = append(h.calls, hookCall{sig: r.Header.Get(notify.SignatureHeader), body: p})
		st := 200
		if len(h.status) > 0 {
			st, h.status = h.status[0], h.status[1:]
		}
		h.mu.Unlock()
		if r.Header.Get(notify.SignatureHeader) != "" && r.Header.Get(notify.SignatureHeader) != notify.Sign("s3cret-key", raw) {
			st = 401
		}
		w.WriteHeader(st)
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *hookServer) list() []hookCall {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.calls)
}

func waitHook(t *testing.T, h *hookServer, n int) []hookCall {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if c := h.list(); len(c) >= n {
			return c
		}
		if time.Now().After(deadline) {
			t.Fatalf("got %d webhook calls, want %d", len(h.list()), n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestWebhookURL(t *testing.T) {
	for _, ok := range []string{"https://hooks.example.com/x/y?k=1", "http://192.168.1.5:8123/api/webhook/vnvr"} {
		if !notify.ValidWebhookURL(ok) {
			t.Errorf("%s refused", ok)
		}
	}
	for _, bad := range []string{"", "ftp://x", "https://", "hooks.example.com", "https://user:pw@host/x", "https://h/" + strings.Repeat("a", 2100)} {
		if notify.ValidWebhookURL(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
	if m := notify.MaskURL("https://hooks.example.com/services/T0/B0/secret"); m != "https://hooks.example.com/…" {
		t.Fatalf("masked %q", m)
	}
	if m := notify.MaskURL("http://10.0.0.2:8080"); m != "http://10.0.0.2:8080" {
		t.Fatalf("masked %q", m)
	}
}

func TestWebhookConfigAndTest(t *testing.T) {
	h := newHook(t)
	e := newEnv(t, nil)
	ctx := context.Background()
	if _, err := e.n.TestProvider(ctx, notify.WebhookID); !errors.Is(err, notify.ErrNoURL) {
		t.Fatalf("no url: %v", err)
	}
	bad, short := "ftp://x", "short"
	if err := e.n.SetWebhookConfig(ctx, notify.WebhookConfig{Enabled: true}, &bad, nil); !errors.Is(err, notify.ErrInvalid) {
		t.Fatalf("bad url: %v", err)
	}
	addr := h.srv.URL + "/hook/secret-path"
	if err := e.n.SetWebhookConfig(ctx, notify.WebhookConfig{Enabled: true}, &addr, &short); !errors.Is(err, notify.ErrInvalid) {
		t.Fatalf("short secret: %v", err)
	}
	secret := "s3cret-key"
	if err := e.n.SetWebhookConfig(ctx, notify.WebhookConfig{Enabled: true}, &addr, &secret); err != nil {
		t.Fatal(err)
	}
	c, masked, hasSecret := e.n.WebhookConfig(ctx)
	if !c.Enabled || !hasSecret || strings.Contains(masked, "secret-path") {
		t.Fatalf("config %+v %q %v", c, masked, hasSecret)
	}
	if s := e.settings.m[notify.WebhookSettingKey]; strings.Contains(s, "secret") || strings.Contains(s, "hook") {
		t.Fatalf("settings hold %q", s)
	}
	if n, err := e.n.TestProvider(ctx, notify.WebhookID); err != nil || n != 1 {
		t.Fatalf("test: %d %v", n, err)
	}
	if calls := h.list(); len(calls) != 1 || calls[0].body.Type != "vnvr.test" || !strings.HasPrefix(calls[0].sig, "sha256=") {
		t.Fatalf("calls %+v", calls)
	}
	h.status = []int{404}
	var ae *notify.APIError
	if _, err := e.n.TestProvider(ctx, notify.WebhookID); !errors.As(err, &ae) || ae.Status != 404 {
		t.Fatalf("404: %v", err)
	}
	if !slices.Equal(e.n.Ready(ctx), []string{notify.WebhookID}) {
		t.Fatalf("ready %v", e.n.Ready(ctx))
	}
	// Reloaded from the vault by a new notifier.
	n2 := notify.New(notify.Options{Settings: e.settings, Vault: e.vault})
	defer n2.Close()
	if _, m, s := n2.WebhookConfig(ctx); m != masked || !s {
		t.Fatalf("reloaded %q %v", m, s)
	}
	// Network errors do not quote the address.
	down := notify.Webhook{}
	err := down.Post(ctx, "http://127.0.0.1:1/very-secret", "", notify.WebhookPayload{})
	if !errors.Is(err, notify.ErrNetwork) || strings.Contains(err.Error(), "very-secret") {
		t.Fatalf("down: %v", err)
	}
}

func TestZaloConfigAndTest(t *testing.T) {
	zapi := fakes.NewTelegramAPI(zaloToken, "abc123")
	t.Cleanup(zapi.Close)
	e := newEnv(t, func(o *notify.Options) { o.ZaloURL = zapi.URL() })
	ctx := context.Background()
	c := notify.DefaultConfig()
	c.Enabled, c.ChatIDs = true, []string{"abc123"}
	bad := "nope"
	if err := e.n.SetZaloConfig(ctx, c, &bad); !errors.Is(err, notify.ErrInvalid) {
		t.Fatalf("bad token: %v", err)
	}
	c.ChatIDs = []string{"has space"}
	z := zaloToken
	if err := e.n.SetZaloConfig(ctx, c, &z); !errors.Is(err, notify.ErrInvalid) {
		t.Fatalf("bad chat: %v", err)
	}
	c.ChatIDs = []string{"abc123"}
	if err := e.n.SetZaloConfig(ctx, c, &z); err != nil {
		t.Fatal(err)
	}
	if _, m := e.n.ZaloConfig(ctx); m != notify.Mask(zaloToken) {
		t.Fatalf("masked %q", m)
	}
	if n, err := e.n.TestProvider(ctx, notify.Zalo); err != nil || n != 1 {
		t.Fatalf("test %d %v", n, err)
	}
	if m := zapi.Messages(); len(m) != 1 || m[0].ChatID != "abc123" || m[0].Method != "sendMessage" {
		t.Fatalf("zalo messages %+v", m)
	}
	// A token the Zalo API does not know is a bad token.
	b := notify.Bot{BaseURL: zapi.URL(), JSON: true}
	if err := b.SendMessage(ctx, token, "abc123", "hi"); !errors.Is(err, notify.ErrBadToken) {
		t.Fatalf("wrong token: %v", err)
	}
	if _, err := e.n.TestProvider(ctx, "pager"); !errors.Is(err, notify.ErrUnknownProvider) {
		t.Fatalf("unknown: %v", err)
	}
}

// An alert goes to every provider that is on, each with its own quiet hours.
func TestAlertGoesToEveryProvider(t *testing.T) {
	now := time.Date(2026, 12, 18, 23, 0, 0, 0, time.Local)
	zapi := fakes.NewTelegramAPI(zaloToken, "abc123")
	t.Cleanup(zapi.Close)
	h := newHook(t)
	e := newEnv(t, func(o *notify.Options) {
		o.ZaloURL = zapi.URL()
		o.Now = func() time.Time { return now }
	})
	ctx := context.Background()
	e.rules(t)
	// No provider yet: the rule matches but nothing can be sent.
	e.rules(t, ruleFor("d1", 0, both(model.EventPerson, model.EventTamper)))
	x := ev(model.EventPerson, 1, true)
	x.Start = now
	e.n.Observe(x)
	if r := e.n.Recent(1); r[0].Result != "no-provider" {
		t.Fatalf("recent %+v", r)
	}

	e.enable(t, func(c *notify.Config) { c.QuietStart, c.QuietEnd = "22:00", "06:00" }) // Telegram quiet now
	zc := notify.DefaultConfig()
	zc.Enabled, zc.ChatIDs = true, []string{"abc123"}
	z := zaloToken
	if err := e.n.SetZaloConfig(ctx, zc, &z); err != nil {
		t.Fatal(err)
	}
	addr := h.srv.URL + "/in"
	if err := e.n.SetWebhookConfig(ctx, notify.WebhookConfig{Enabled: true}, &addr, nil); err != nil {
		t.Fatal(err)
	}
	ai := ev(model.EventPerson, 2, true)
	ai.Source, ai.Start = model.SourceAI, now
	e.n.Observe(ai)
	calls := waitHook(t, h, 1)
	zm := waitMsgs(t, zapi, 1)
	quiet(t, e.api, 0) // Telegram is in its quiet hours
	ev0 := calls[0].body.Event
	if calls[0].body.Type != "vnvr.alert" || ev0 == nil || ev0.Source != "ai" || ev0.Camera != "Channel 2" || ev0.DeviceName != "Test recorder" {
		t.Fatalf("webhook %+v", calls[0].body)
	}
	if pic, err := base64.StdEncoding.DecodeString(calls[0].body.Picture); err != nil || len(pic) != len(jpeg) {
		t.Fatalf("picture %v", err)
	}
	if !strings.Contains(zm[0].Text, "Person") {
		t.Fatalf("zalo text %q", zm[0].Text)
	}
	if r := e.n.Recent(1); r[0].Result != "sent" || r[0].Source != "ai" {
		t.Fatalf("recent %+v", r)
	}
	// Everything quiet: reported as quiet.
	_ = e.n.SetZaloConfig(ctx, notify.Config{Enabled: true, ChatIDs: []string{"abc123"}, QuietStart: "20:00", QuietEnd: "23:30"}, nil)
	_ = e.n.SetWebhookConfig(ctx, notify.WebhookConfig{Enabled: true, QuietStart: "21:00", QuietEnd: "07:00"}, nil, nil)
	y := ev(model.EventTamper, 3, true)
	y.Start = now
	e.n.Observe(y)
	if r := e.n.Recent(1); r[0].Result != "quiet" {
		t.Fatalf("recent %+v", r)
	}
}

// The camera part and the AI part of a channel are checked and cooled down
// apart: a covered camera still alerts right after a person did.
func TestScopesHaveTheirOwnCooldown(t *testing.T) {
	e := newEnv(t, nil)
	e.enable(t, nil)
	e.rules(t, ruleFor("d1", 1, both(model.EventPerson, model.EventTamper)))
	p := ev(model.EventPerson, 1, true)
	p.Source = model.SourceAI
	e.n.Observe(p)
	e.n.Observe(ev(model.EventTamper, 1, true))
	waitMsgs(t, e.api, 2)
	p2 := ev(model.EventPerson, 1, true)
	p2.Source = model.SourceAI
	e.n.Observe(p2)
	if r := e.n.Recent(1); r[0].Result != "cooldown" {
		t.Fatalf("recent %+v", r)
	}
}

// Zalo may answer 200 with ok false and the real code in error_code.
func TestZaloErrorInBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ok":false,"error_code":401,"description":"Unauthorized"}`)
	}))
	defer srv.Close()
	b := notify.Bot{BaseURL: srv.URL, JSON: true}
	if err := b.SendMessage(context.Background(), zaloToken, "abc", "hi"); !errors.Is(err, notify.ErrBadToken) {
		t.Fatalf("got %v", err)
	}
}
