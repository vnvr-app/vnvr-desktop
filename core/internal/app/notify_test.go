package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/alerts"
	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// Made-up token of the right shape; never a real bot.
const botToken = "987654321:AAFakeBotTokenForAppTests_0123456789"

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
	tg := cfg.Telegram
	if tg.Enabled || tg.HasToken || tg.ChatIDs == nil || cfg.Zalo.HasToken || cfg.Webhook.HasURL || cfg.Ready == nil || len(cfg.Ready) != 0 {
		t.Fatalf("defaults %+v", cfg)
	}
	// Test before anything is saved.
	wantCode(t, call(c, rpc.MethodNotifyTest, nil, nil), rpc.CodeInvalid)

	tok := botToken
	set := rpc.TelegramConfigSet{
		Enabled: true, Token: &tok, ChatIDs: []string{"1001"},
	}
	if err := call(c, rpc.MethodNotifyConfigSet, rpc.NotifyConfigSetParams{Telegram: &set}, &cfg); err != nil {
		t.Fatal(err)
	}
	if !cfg.Telegram.HasToken || !strings.HasSuffix(cfg.Telegram.TokenMasked, "6789") || len(cfg.Ready) != 1 || cfg.Ready[0] != "telegram" {
		t.Fatalf("after set %+v", cfg.Telegram)
	}
	// Bad values are refused and the settings key cannot be written around the checks.
	bad := set
	bad.ChatIDs = []string{"not a chat"}
	wantCode(t, call(c, rpc.MethodNotifyConfigSet, rpc.NotifyConfigSetParams{Telegram: &bad}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodSettingsSet, rpc.SettingsSetParams{Key: "notify.telegram", Value: "{}"}, nil), rpc.CodeInvalid)

	var res rpc.NotifyTestResult
	if err := call(c, rpc.MethodNotifyTest, nil, &res); err != nil || res.Sent != 1 {
		t.Fatalf("notify.test: %v %+v", err, res)
	}
	api.Fail(fakes.TelegramFailure{Status: 401, Description: "Unauthorized"})
	wantCode(t, call(c, rpc.MethodNotifyTest, nil, nil), rpc.CodeDeviceAuth)
	api.Fail(fakes.TelegramFailure{Status: 400, Description: "Bad Request: chat not found"})
	wantCode(t, call(c, rpc.MethodNotifyTest, nil, nil), rpc.CodeNotFound)
	api.Fail(fakes.TelegramFailure{Drop: true})
	wantCode(t, call(c, rpc.MethodNotifyTest, nil, nil), rpc.CodeUnreachable)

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
	if !cfg.Webhook.HasURL || !cfg.Webhook.HasSecret || cfg.Webhook.URLMasked != "https://hooks.example.com/…" || !cfg.Telegram.Enabled {
		t.Fatalf("webhook %+v (telegram must stay as it was)", cfg)
	}
	wantCode(t, call(c, rpc.MethodNotifyTest, rpc.NotifyTestParams{Provider: "pager"}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodNotifyTest, rpc.NotifyTestParams{Provider: "zalo"}, nil), rpc.CodeInvalid) // no token yet

	// Deleting the token: the UI never sees it, the vault no longer has it.
	empty := ""
	set.Token = &empty
	if err := call(c, rpc.MethodNotifyConfigSet, rpc.NotifyConfigSetParams{Telegram: &set}, &cfg); err != nil || cfg.Telegram.HasToken {
		t.Fatalf("delete token: %v %+v", err, cfg.Telegram)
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
	if err := call(c, rpc.MethodNotifyVerify, rpc.NotifyVerifyParams{Provider: "telegram", Token: &tok}, &info); err != nil || info.BotName == "" {
		t.Fatalf("verify %+v %v", info, err)
	}
	wrong := "123:wrongwrongwrongwrongwrong"
	wantCode(t, call(c, rpc.MethodNotifyVerify, rpc.NotifyVerifyParams{Provider: "telegram", Token: &wrong}, nil), rpc.CodeDeviceAuth)
	wantCode(t, call(c, rpc.MethodNotifyVerify, rpc.NotifyVerifyParams{Provider: "webhook"}, nil), rpc.CodeInvalid)

	api.SetWebhook(true)
	wantCode(t, call(c, rpc.MethodNotifyLinkStart, rpc.NotifyLinkStartParams{Provider: "telegram", Token: &tok}, nil), rpc.CodeUnsupported)
	var st rpc.NotifyLinkState
	if err := call(c, rpc.MethodNotifyLinkStart, rpc.NotifyLinkStartParams{Provider: "telegram", Token: &tok, RemoveWebhook: true}, &st); err != nil || len(st.Code) != 6 || st.State != "waiting" {
		t.Fatalf("start %+v %v", st, err)
	}
	api.Push("1001", "Me", st.Code)
	waitFor(t, "linked", func() bool {
		_ = call(c, rpc.MethodNotifyLinkStatus, rpc.NotifyProviderParams{Provider: "telegram"}, &st)
		return st.State == "linked"
	})
	var cfg rpc.NotifyConfig
	if err := call(c, rpc.MethodNotifyConfigGet, nil, &cfg); err != nil || !cfg.Telegram.Enabled || len(cfg.Telegram.ChatIDs) != 1 || len(cfg.Ready) != 1 {
		t.Fatalf("after link %+v %v", cfg, err)
	}
}
