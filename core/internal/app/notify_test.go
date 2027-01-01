package app_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/alerts"
	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/flows"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notices"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/speech"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// Made-up token of the right shape; never a real bot.
const botToken = "987654321:AAFakeBotTokenForAppTests_0123456789"

// addBot saves a bot the way the settings page does and returns its id.
func addBot(t *testing.T, c *rpc.Client, provider, token string, alerts bool, chats ...string) string {
	t.Helper()
	p := rpc.NotifyIdentitySetParams{Provider: provider, Enabled: alerts, Token: &token}
	for _, id := range chats {
		p.Chats = append(p.Chats, rpc.NotifyChat{ID: id})
	}
	var i rpc.NotifyIdentity
	if err := call(c, rpc.MethodNotifyIdentitySet, p, &i); err != nil {
		t.Fatal(err)
	}
	return i.ID
}

func TestNotifyTelegram(t *testing.T) {
	api := fakes.NewTelegramAPI(botToken, "1001")
	defer api.Close()
	e := newEnv(t, func(d *app.Deps) {
		d.TelegramAPI = api.URL()
		d.AlertPictureWait = 2 * time.Second
	})
	if err := e.app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	c := e.connect()

	var cfg rpc.NotifyConfig
	if err := call(c, rpc.MethodNotifyConfigGet, nil, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Identities == nil || len(cfg.Identities) != 0 || cfg.Webhook.HasURL || cfg.Ready == nil || len(cfg.Ready) != 0 {
		t.Fatalf("defaults %+v", cfg)
	}
	// Test before anything is saved.
	wantCode(t, call(c, rpc.MethodNotifyTest, rpc.NotifyTestParams{ID: "telegram"}, nil), rpc.CodeNotFound)

	tok := botToken
	set := rpc.NotifyIdentitySetParams{Provider: "telegram", Name: "Family", Enabled: true, Token: &tok, Chats: []rpc.NotifyChat{{ID: "1001", Name: "Me"}}}
	var bot rpc.NotifyIdentity
	if err := call(c, rpc.MethodNotifyIdentitySet, set, &bot); err != nil {
		t.Fatal(err)
	}
	if err := call(c, rpc.MethodNotifyConfigGet, nil, &cfg); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(bot.TokenMasked, "6789") || bot.State != "ok" || bot.Name != "Family" || len(cfg.Ready) != 1 || cfg.Ready[0] != bot.ID {
		t.Fatalf("after set %+v %v", bot, cfg.Ready)
	}
	set.ID, set.Token = bot.ID, nil
	test := rpc.NotifyTestParams{ID: bot.ID}
	// Bad values are refused and the settings key cannot be written around the checks.
	bad := set
	bad.Chats = []rpc.NotifyChat{{ID: "not a chat"}}
	wantCode(t, call(c, rpc.MethodNotifyIdentitySet, bad, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodSettingsSet, rpc.SettingsSetParams{Key: "notify.identities", Value: "{}"}, nil), rpc.CodeInvalid)

	var res rpc.NotifyTestResult
	if err := call(c, rpc.MethodNotifyTest, test, &res); err != nil || res.Sent != 1 {
		t.Fatalf("notify.test: %v %+v", err, res)
	}
	api.Fail(fakes.TelegramFailure{Status: 401, Description: "Unauthorized"})
	wantCode(t, call(c, rpc.MethodNotifyTest, test, nil), rpc.CodeDeviceAuth)
	api.Fail(fakes.TelegramFailure{Status: 400, Description: "Bad Request: chat not found"})
	wantCode(t, call(c, rpc.MethodNotifyTest, test, nil), rpc.CodeNotFound)
	api.Fail(fakes.TelegramFailure{Drop: true})
	wantCode(t, call(c, rpc.MethodNotifyTest, test, nil), rpc.CodeUnreachable)

	// Linked and on, but no camera has a rule: nothing is sent.
	d := e.addHik(c)
	waitFor(t, "subscription", func() bool { return e.hik.EventSubscribers() == 1 })
	before := len(api.Messages())
	e.hik.Emit(model.Event{Channel: 1, Kind: model.EventTamper, Raw: "tamper", Start: time.Now().Add(-time.Second)})
	var recent rpc.AlertsRecentResult
	waitFor(t, "check", func() bool {
		_ = call(c, rpc.MethodAlertsRecent, rpc.AlertsRecentParams{}, &recent)
		return len(recent.Items) > 0
	})
	if recent.Items[0].Result != alerts.NoRule || len(api.Messages()) != before {
		t.Fatalf("without a rule: %+v", recent.Items)
	}

	// A device rule for line crossings: an event of a chosen kind arrives
	// as a photo with the event picture.
	rule := alerts.Part{Enabled: true, Kinds: []model.EventKind{model.EventLine}}
	if err := call(c, rpc.MethodAlertsRulesSet, rpc.AlertRuleSetParams{DeviceID: d.ID, Channel: 0, Scope: alerts.ScopeCamera, Part: &rule}, nil); err != nil {
		t.Fatal(err)
	}
	e.hik.Emit(model.Event{Channel: 1, Kind: model.EventMotion, Raw: "VMD", Start: time.Now()})
	e.hik.Emit(model.Event{Channel: 2, Kind: model.EventLine, Raw: "linedetection", Start: time.Now()})
	waitFor(t, "alert", func() bool { return len(api.Messages()) > before })
	time.Sleep(100 * time.Millisecond)
	msgs := api.Messages()[before:]
	if len(msgs) != 1 || msgs[0].Method != "sendPhoto" || len(msgs[0].Photo) == 0 ||
		!strings.Contains(msgs[0].Text, "Line crossing") || !strings.Contains(msgs[0].Text, d.Name) {
		t.Fatalf("alerts %+v", msgs)
	}

	// Webhook through RPC: the address never comes back; testing an
	// unknown provider is refused.
	addr, secret := "https://hooks.example.com/services/very-secret-path", "webhook-secret-1"
	if err := call(c, rpc.MethodNotifyConfigSet, rpc.NotifyConfigSetParams{Webhook: &rpc.WebhookConfigSet{Enabled: false, URL: &addr, Secret: &secret}}, &cfg); err != nil {
		t.Fatal(err)
	}
	if !cfg.Webhook.HasURL || !cfg.Webhook.HasSecret || cfg.Webhook.URLMasked != "https://hooks.example.com/…" || len(cfg.Identities) != 1 || !cfg.Identities[0].Enabled {
		t.Fatalf("webhook %+v (the bot must stay as it was)", cfg)
	}
	wantCode(t, call(c, rpc.MethodNotifyTest, rpc.NotifyTestParams{ID: "pager"}, nil), rpc.CodeNotFound)

	if err := call(c, rpc.MethodNotifyIdentityRemove, rpc.NotifyIdentityRemoveParams{ID: bot.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if err := call(c, rpc.MethodNotifyConfigGet, nil, &cfg); err != nil || len(cfg.Identities) != 0 || len(cfg.Ready) != 0 {
		t.Fatalf("after removing: %v %+v", err, cfg)
	}
	if strings.Contains(e.logs.String(), "AAFakeBot") {
		t.Fatal("bot token in logs")
	}
	if n := strings.Count(e.wire.String(), "AAFakeBot"); n != 0 {
		t.Fatalf("bot token sent to a client %d times", n)
	}
}

func TestNotifyLinkRPC(t *testing.T) {
	api := fakes.NewTelegramAPI(botToken, "1001")
	defer api.Close()
	e := newEnv(t, func(d *app.Deps) { d.TelegramAPI = api.URL() })
	if err := e.app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	c := e.connect()
	tok := botToken
	var info rpc.NotifyVerifyResult
	if err := call(c, rpc.MethodNotifyVerify, rpc.NotifyVerifyParams{Provider: "telegram", Token: tok}, &info); err != nil || info.BotName == "" {
		t.Fatalf("verify %+v %v", info, err)
	}
	wrong := "123:wrongwrongwrongwrongwrong"
	wantCode(t, call(c, rpc.MethodNotifyVerify, rpc.NotifyVerifyParams{Provider: "telegram", Token: wrong}, nil), rpc.CodeDeviceAuth)
	wantCode(t, call(c, rpc.MethodNotifyVerify, rpc.NotifyVerifyParams{Provider: "webhook"}, nil), rpc.CodeInvalid)

	id := addBot(t, c, "telegram", tok, true)
	api.SetWebhook(true)
	wantCode(t, call(c, rpc.MethodNotifyLinkStart, rpc.NotifyLinkStartParams{ID: id}, nil), rpc.CodeUnsupported)
	var st rpc.NotifyLinkState
	if err := call(c, rpc.MethodNotifyLinkStart, rpc.NotifyLinkStartParams{ID: id, RemoveWebhook: true}, &st); err != nil || len(st.Code) != 6 || st.State != "waiting" {
		t.Fatalf("start %+v %v", st, err)
	}
	api.Push("1001", "Me", st.Code)
	waitFor(t, "linked", func() bool {
		_ = call(c, rpc.MethodNotifyLinkStatus, rpc.NotifyIDParams{ID: id}, &st)
		return st.State == "linked"
	})
	var cfg rpc.NotifyConfig
	if err := call(c, rpc.MethodNotifyConfigGet, nil, &cfg); err != nil || !cfg.Identities[0].Enabled || len(cfg.Identities[0].Chats) != 1 || cfg.Identities[0].Chats[0].Name != "Me" || len(cfg.Ready) != 1 {
		t.Fatalf("after link %+v %v", cfg, err)
	}
}

// Signing in to Zalo Chat: refused without the user's word on the risk, and
// what signs in reaches neither the logs nor a client.
func TestNotifyZaloChatRPC(t *testing.T) {
	z := &fakes.Zalo{UID: "77", Name: "Shop", Scan: make(chan struct{})}
	e := newEnv(t, func(d *app.Deps) { d.ZaloChat = z })
	var mu sync.Mutex
	var told []store.Notice
	e.app.SetNotices(func(n store.Notice) { mu.Lock(); defer mu.Unlock(); told = append(told, n) })
	defer e.app.StartFlows(context.Background(), &speech.Speaker{OS: "none"})()
	c := e.connect()
	wantCode(t, call(c, rpc.MethodNotifySignInStart, rpc.NotifySignInStartParams{}, nil), rpc.CodeInvalid)
	if err := call(c, rpc.MethodNotifySignInStart, rpc.NotifySignInStartParams{Accept: true}, nil); err != nil {
		t.Fatal(err)
	}
	var st rpc.NotifySignInState
	is := func(want string) func() bool {
		return func() bool { return call(c, rpc.MethodNotifySignInStatus, nil, &st) == nil && st.State == want }
	}
	waitFor(t, "the QR code", is("qr"))
	if len(st.QR) == 0 {
		t.Fatal("no picture of the QR code")
	}
	close(z.Scan)
	waitFor(t, "signed in", is("done"))
	id := st.ID
	var l rpc.NotifyThreadsResult
	if err := call(c, rpc.MethodNotifyThreads, rpc.NotifyIDParams{ID: id}, &l); err != nil || len(l.Items) == 0 {
		t.Fatalf("chats %+v %v", l, err)
	}
	var i rpc.NotifyIdentity
	if err := call(c, rpc.MethodNotifyIdentitySet, rpc.NotifyIdentitySetParams{ID: id, Name: "Shop phone", Chats: l.Items[:1]}, &i); err != nil || i.State != "ok" || i.Enabled || i.TokenMasked != "" {
		t.Fatalf("chat chosen %+v %v", i, err)
	}

	// A scenario sends as it, so removing it needs the user's word.
	f := flows.Flow{Name: "Gate", Nodes: []flows.Node{
		{ID: "s", Type: flows.Start, Cfg: flows.Cfg{Cams: []flows.Cam{{Device: e.addHik(c).ID, Channel: 1}}}},
		{ID: "c", Type: flows.Clock, Cfg: flows.Cfg{Every: 60}},
		{ID: "z", Type: flows.ZaloChat, Cfg: flows.Cfg{Identity: id, Chats: []string{l.Items[0].ID}, Text: "Someone at the gate"}},
	}, Edges: []flows.Edge{{ID: "1", From: "s", Port: "out", To: "c"}, {ID: "2", From: "c", Port: "yes", To: "z"}}}
	var saved rpc.FlowState
	if err := call(c, rpc.MethodFlowsSave, rpc.FlowsSaveParams{Flow: f, Accept: true}, &saved); err != nil {
		t.Fatal(err)
	}
	run := func(n int) {
		t.Helper()
		if err := call(c, rpc.MethodFlowsRun, rpc.FlowsRunParams{Flow: saved.Flow, Accept: true}, nil); err != nil {
			t.Fatal(err)
		}
		var runs rpc.FlowsRunsResult
		eventually(t, "run", func() bool {
			return call(c, rpc.MethodFlowsRuns, rpc.FlowID{ID: saved.ID}, &runs) == nil && len(runs.Runs) == n
		})
	}
	run(1)
	if s := z.Sent(); len(s) != 1 || s[0].Text != "Someone at the gate" || "user:"+s[0].To != l.Items[0].ID && "group:"+s[0].To != l.Items[0].ID {
		t.Fatalf("sent %+v", s)
	}
	var cfg rpc.NotifyConfig
	if err := call(c, rpc.MethodNotifyConfigGet, nil, &cfg); err != nil || !slices.Equal(cfg.Identities[0].UsedBy, []string{"Gate"}) {
		t.Fatalf("used by %+v %v", cfg.Identities, err)
	}
	wantCode(t, call(c, rpc.MethodNotifyIdentityRemove, rpc.NotifyIdentityRemoveParams{ID: id}, nil), rpc.CodeInvalid)

	// Signed out at Zalo: the page says so and the user hears of it once.
	z.Set(func(z *fakes.Zalo) { z.SignedOut = true })
	e.app.CheckAccounts(context.Background())
	e.app.CheckAccounts(context.Background())
	if err := call(c, rpc.MethodNotifyConfigGet, nil, &cfg); err != nil || cfg.Identities[0].State != "lost" {
		t.Fatalf("signed out %+v %v", cfg.Identities, err)
	}
	mu.Lock()
	lost := 0
	for _, n := range told {
		if n.Kind == notices.KindIdentityLost && n.Params["name"] == "Shop phone" {
			lost++
		}
	}
	mu.Unlock()
	if lost != 1 {
		t.Errorf("%d notices about it", lost)
	}

	if err := call(c, rpc.MethodNotifyIdentityRemove, rpc.NotifyIdentityRemoveParams{ID: id, Accept: true}, nil); err != nil {
		t.Fatal(err)
	}
	run(2)
	if n := len(z.Sent()); n != 1 {
		t.Errorf("sent as a removed account: %d messages", n)
	}
	for _, s := range []string{"zpsid", "zpw_sek"} {
		if strings.Contains(e.logs.String(), s) || strings.Contains(e.wire.String(), s) {
			t.Errorf("%s of the sign-in left the core", s)
		}
	}
}

// After an update, a scenario saved before there were identities still sends to
// the same chats, also once there is another bot.
func TestNotifyOldBotKeepsSending(t *testing.T) {
	api := fakes.NewTelegramAPI(botToken, "1001", "2002")
	defer api.Close()
	ctx := context.Background()
	e := newEnv(t, func(d *app.Deps) {
		d.TelegramAPI = api.URL()
		if err := d.Store.SetSetting(ctx, "notify.telegram", `{"enabled":true,"chatIds":["1001"]}`); err != nil {
			t.Fatal(err)
		}
		if err := d.Vault.Put("notify/telegram/token", []byte(botToken)); err != nil {
			t.Fatal(err)
		}
	})
	c := e.connect()
	addBot(t, c, "telegram", botToken, true, "2002")
	f := flows.Flow{ID: "old", Name: "Old", Nodes: []flows.Node{
		{ID: "s", Type: flows.Start, Cfg: flows.Cfg{Cams: []flows.Cam{{Device: e.addHik(c).ID, Channel: 1}}, Alarm: flows.Tele}},
		{ID: "c", Type: flows.Clock, Cfg: flows.Cfg{Every: 60}},
		{ID: "t", Type: flows.Tele, Cfg: flows.Cfg{Text: "Hello"}},
	}, Edges: []flows.Edge{{ID: "1", From: "s", Port: "out", To: "c"}, {ID: "2", From: "c", Port: "yes", To: "t"}}}
	b, _ := json.Marshal([]flows.Flow{f})
	if err := e.store.SetSetting(ctx, "flows.list", string(b)); err != nil {
		t.Fatal(err)
	}
	stop := e.app.StartFlows(ctx, &speech.Speaker{OS: "none"})
	defer func() { stop() }()
	list := func() flows.Flow {
		t.Helper()
		var l rpc.FlowsListResult
		if err := call(c, rpc.MethodFlowsList, nil, &l); err != nil || len(l.Flows) != 1 {
			t.Fatalf("%+v %v", l, err)
		}
		return l.Flows[0].Flow
	}
	// Who it sent to is now written in it.
	st := struct{ Flow flows.Flow }{list()}
	if g := st.Flow.Nodes; !slices.Equal(g[0].Cfg.Chats, []string{"1001"}) || !slices.Equal(g[2].Cfg.Chats, []string{"1001"}) {
		t.Fatalf("%+v", g)
	}
	if err := call(c, rpc.MethodFlowsRun, rpc.FlowsRunParams{Flow: st.Flow, Accept: true}, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the message", func() bool { return len(api.Messages()) > 0 })
	time.Sleep(100 * time.Millisecond)
	if m := api.Messages(); len(m) != 1 || m[0].ChatID != "1001" || m[0].Text != "Hello" {
		t.Fatalf("sent %+v", m)
	}
	var cfg rpc.NotifyConfig
	if err := call(c, rpc.MethodNotifyConfigGet, nil, &cfg); err != nil || len(cfg.Identities) != 2 || !slices.Equal(cfg.Identities[0].UsedBy, []string{"Old"}) || len(cfg.Identities[1].UsedBy) != 0 {
		t.Fatalf("used by %+v %v", cfg.Identities, err)
	}
	// Once only: one saved later with nobody chosen is not filled in, cannot be
	// turned on and sends nothing.
	f.Nodes[0].Cfg.Alarm = ""
	if err := call(c, rpc.MethodFlowsSave, rpc.FlowsSaveParams{Flow: f, Accept: true}, nil); err != nil {
		t.Fatal(err)
	}
	stop()
	stop = e.app.StartFlows(ctx, &speech.Speaker{OS: "none"})
	if g := list(); len(g.Nodes[2].Cfg.Chats) != 0 {
		t.Fatalf("%+v", g)
	}
	wantCode(t, call(c, rpc.MethodFlowsTurn, rpc.FlowsTurnParams{ID: "old", On: true, Accept: true}, nil), rpc.CodeInvalid)
	if m := api.Messages(); len(m) != 1 {
		t.Fatalf("sent %+v", m)
	}
}
