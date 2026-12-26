package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// publishEvent sends a stored event (or a later state of it) to every client
// and to the alert rules. It never blocks on the network.
func (a *App) publishEvent(e model.Event) {
	e = a.withPeople(e)
	a.notify(rpc.NotifyEventsNew, rpc.EventNotice{Event: e})
	a.alerts.Observe(e)
	if a.rec != nil {
		a.rec.Observe(e)
	}
}

// eventPicture reads the stored picture of event id.
func (a *App) eventPicture(id int64) ([]byte, error) {
	if a.d.EventDir == "" {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(a.eventSnapshotPath(id))
}

func (a *App) registerNotify(s *rpc.Server) {
	s.Handle(rpc.MethodNotifyConfigGet, a.notifyConfigGet)
	s.Handle(rpc.MethodNotifyConfigSet, a.notifyConfigSet)
	s.Handle(rpc.MethodNotifyTest, a.notifyTest)
	s.Handle(rpc.MethodNotifyVerify, a.notifyVerify)
	s.Handle(rpc.MethodNotifyLinkStart, a.notifyLinkStart)
	s.Handle(rpc.MethodNotifyLinkStatus, a.notifyLinkStatus)
	s.Handle(rpc.MethodNotifyLinkCancel, a.notifyLinkCancel)
	s.Handle(rpc.MethodAlertsRulesList, a.alertRulesList)
	s.Handle(rpc.MethodAlertsRulesSet, a.alertRulesSet)
	s.Handle(rpc.MethodAlertsRecent, a.alertsRecent)
}

func (a *App) notifyConfigGet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p struct{}
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	bot := func(c notify.Config, masked string) rpc.TelegramConfig {
		return rpc.TelegramConfig{
			Enabled:     c.Enabled,
			HasToken:    masked != "",
			TokenMasked: masked,
			ChatIDs:     c.ChatIDs,
			QuietStart:  c.QuietStart,
			QuietEnd:    c.QuietEnd,
		}
	}
	tg, tgMasked := a.alerts.Config(ctx)
	zl, zlMasked := a.alerts.ZaloConfig(ctx)
	wh, whMasked, hasSecret := a.alerts.WebhookConfig(ctx)
	return rpc.NotifyConfig{
		Telegram: bot(tg, tgMasked),
		Zalo:     bot(zl, zlMasked),
		Webhook: rpc.WebhookConfig{
			Enabled:    wh.Enabled,
			HasURL:     whMasked != "",
			URLMasked:  whMasked,
			HasSecret:  hasSecret,
			QuietStart: wh.QuietStart,
			QuietEnd:   wh.QuietEnd,
		},
		Ready: a.alerts.Ready(ctx),
	}, nil
}

// newDestination reports whether p sends alerts somewhere they do not go now:
// another bot, another chat or another webhook address.
func (a *App) newDestination(ctx context.Context, p rpc.NotifyConfigSetParams) bool {
	bot := func(t *rpc.TelegramConfigSet, now notify.Config) bool {
		if t == nil {
			return false
		}
		return t.Token != nil && strings.TrimSpace(*t.Token) != "" ||
			slices.ContainsFunc(t.ChatIDs, func(id string) bool { return !slices.Contains(now.ChatIDs, strings.TrimSpace(id)) })
	}
	tg, _ := a.alerts.Config(ctx)
	zl, _ := a.alerts.ZaloConfig(ctx)
	w := p.Webhook
	return bot(p.Telegram, tg) || bot(p.Zalo, zl) || w != nil && w.URL != nil && strings.TrimSpace(*w.URL) != ""
}

func (a *App) notifyConfigSet(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.NotifyConfigSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if a.newDestination(ctx, p) {
		if err := x.Confirm(rpc.MethodNotifyConfigSet); err != nil {
			return nil, err
		}
	}
	botConfig := func(t *rpc.TelegramConfigSet) notify.Config {
		return notify.Config{Enabled: t.Enabled, ChatIDs: t.ChatIDs, QuietStart: t.QuietStart, QuietEnd: t.QuietEnd}
	}
	var err error
	if t := p.Telegram; t != nil {
		err = a.alerts.SetConfig(ctx, botConfig(t), t.Token)
	}
	if z := p.Zalo; z != nil && err == nil {
		err = a.alerts.SetZaloConfig(ctx, botConfig(z), z.Token)
	}
	if w := p.Webhook; w != nil && err == nil {
		err = a.alerts.SetWebhookConfig(ctx, notify.WebhookConfig{Enabled: w.Enabled, QuietStart: w.QuietStart, QuietEnd: w.QuietEnd}, w.URL, w.Secret)
	}
	if err != nil {
		if errors.Is(err, notify.ErrInvalid) {
			return nil, invalid("Invalid notification settings")
		}
		return nil, err
	}
	return a.notifyConfigGet(ctx, nil, nil)
}

func (a *App) notifyTest(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.NotifyTestParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	id := p.Provider
	if id == "" {
		id = notify.Telegram
	}
	if !slices.Contains(notify.Providers, id) {
		return nil, invalid("Unknown notification provider")
	}
	tctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	n, err := a.alerts.TestProvider(tctx, id)
	if err != nil {
		return nil, notifyErr(id, err)
	}
	return rpc.NotifyTestResult{Sent: n}, nil
}

var providerNames = map[string]string{notify.Telegram: "Telegram", notify.Zalo: "Zalo", notify.WebhookID: "Webhook"}

// notifyErr maps provider errors onto the existing error codes.
func notifyErr(id string, err error) error {
	name := providerNames[id]
	var rl *notify.RateLimitError
	var ae *notify.APIError
	switch {
	case errors.Is(err, notify.ErrNoToken):
		return invalid("No bot token saved")
	case errors.Is(err, notify.ErrNoChats):
		return invalid("No chat id saved")
	case errors.Is(err, notify.ErrWebhookSet):
		return rpc.NewError(rpc.CodeUnsupported, "The bot is attached to a webhook")
	case errors.Is(err, notify.ErrUnknownProvider):
		return invalid("Unknown notification provider")
	case errors.Is(err, notify.ErrInvalid):
		return invalid("Invalid notification settings")
	case errors.Is(err, notify.ErrNoURL):
		return invalid("No webhook address saved")
	case errors.Is(err, notify.ErrBadToken):
		return rpc.NewError(rpc.CodeDeviceAuth, name+" did not accept the bot token")
	case errors.Is(err, notify.ErrChatNotFound):
		return rpc.NewError(rpc.CodeNotFound, name+" chat not found, or the bot cannot post there")
	case errors.Is(err, notify.ErrNetwork):
		return rpc.NewError(rpc.CodeUnreachable, "Cannot reach "+name)
	case errors.As(err, &rl):
		return rpc.NewError(rpc.CodeUnreachable, fmt.Sprintf("%s asks to wait %d s", name, int(rl.RetryAfter.Seconds())))
	case errors.As(err, &ae):
		return invalid(name + " refused the message: " + ae.Description)
	}
	return err
}

// botProvider reads a provider that is a chat bot (Telegram or Zalo).
func botProvider(id string) error {
	if id != notify.Telegram && id != notify.Zalo {
		return invalid("Unknown notification provider")
	}
	return nil
}

func (a *App) notifyVerify(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.NotifyVerifyParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if err := botProvider(p.Provider); err != nil {
		return nil, err
	}
	tctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	info, err := a.alerts.Verify(tctx, p.Provider, p.Token)
	if err != nil {
		return nil, notifyErr(p.Provider, err)
	}
	return rpc.NotifyVerifyResult{BotID: info.ID, BotName: info.Name}, nil
}

func linkState(st notify.LinkState) rpc.NotifyLinkState {
	out := rpc.NotifyLinkState{Provider: st.Provider, State: st.State, Code: st.Code, BotName: st.BotName, ChatID: st.ChatID, ChatName: st.ChatName}
	if !st.ExpiresAt.IsZero() {
		out.ExpiresAt = st.ExpiresAt.UTC().Format(time.RFC3339)
	}
	if st.Err != nil {
		var re *rpc.Error
		if errors.As(notifyErr(st.Provider, st.Err), &re) {
			out.Error = re
		} else {
			out.Error = rpc.NewError(rpc.CodeUnreachable, "Cannot read the bot's messages")
		}
	}
	return out
}

func (a *App) notifyLinkStart(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.NotifyLinkStartParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if err := botProvider(p.Provider); err != nil {
		return nil, err
	}
	tctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	st, err := a.alerts.StartLink(tctx, p.Provider, p.Token, p.RemoveWebhook)
	if err != nil {
		return nil, notifyErr(p.Provider, err)
	}
	a.log.Info("notify: waiting for a link code", "provider", p.Provider, "removeWebhook", p.RemoveWebhook)
	return linkState(st), nil
}

func (a *App) notifyLinkStatus(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.NotifyProviderParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if err := botProvider(p.Provider); err != nil {
		return nil, err
	}
	return linkState(a.alerts.LinkStatus(p.Provider)), nil
}

func (a *App) notifyLinkCancel(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.NotifyProviderParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if err := botProvider(p.Provider); err != nil {
		return nil, err
	}
	a.alerts.CancelLink(p.Provider)
	return struct{}{}, nil
}
