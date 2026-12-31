package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notices"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// publishEvent sends a stored event (or a later state of it) to every client
// and to the alert rules. It never blocks on the network.
func (a *App) publishEvent(e model.Event) {
	e = a.withPeople(e)
	a.notify(rpc.NotifyEventsNew, rpc.EventNotice{Event: e})
	a.alerts.Observe(e)
	a.flowEvent(e)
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
	s.Handle(rpc.MethodNotifyIdentitySet, a.notifyIdentitySet)
	s.Handle(rpc.MethodNotifyIdentityRemove, a.notifyIdentityRemove)
	s.Handle(rpc.MethodNotifySignInStart, a.notifySignInStart)
	s.Handle(rpc.MethodNotifySignInStatus, a.notifySignInStatus)
	s.Handle(rpc.MethodNotifySignInCancel, a.notifySignInCancel)
	s.Handle(rpc.MethodNotifyThreads, a.notifyThreads)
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
	wh, whMasked, hasSecret := a.alerts.WebhookConfig(ctx)
	out := rpc.NotifyConfig{
		Identities: []rpc.NotifyIdentity{},
		Webhook: rpc.WebhookConfig{
			Enabled:    wh.Enabled,
			HasURL:     whMasked != "",
			URLMasked:  whMasked,
			HasSecret:  hasSecret,
			QuietStart: wh.QuietStart,
			QuietEnd:   wh.QuietEnd,
		},
		Ready: a.alerts.Ready(ctx),
	}
	for _, i := range a.alerts.Identities(ctx) {
		out.Identities = append(out.Identities, a.identityView(i))
	}
	return out, nil
}

func (a *App) identityView(i notify.IdentityView) rpc.NotifyIdentity {
	state := "ok"
	switch {
	case i.Lost:
		state = "lost"
	case i.Provider != notify.ZaloChat && i.Masked == "":
		state = "token"
	case len(i.Chats) == 0:
		state = "chats"
	}
	chats := make([]rpc.NotifyChat, len(i.Chats))
	for k, c := range i.Chats {
		chats[k] = rpc.NotifyChat(c)
	}
	var mutedUntil string
	if i.MutedUntil > time.Now().Unix() {
		mutedUntil = time.Unix(i.MutedUntil, 0).UTC().Format(time.RFC3339)
	}
	return rpc.NotifyIdentity{ID: i.ID, Provider: i.Provider, Name: i.Name, Enabled: i.Enabled, Chats: chats, QuietStart: i.QuietStart, QuietEnd: i.QuietEnd,
		Control: i.Control, MutedUntil: mutedUntil, Account: i.Account, TokenMasked: i.Masked, State: state, UsedBy: a.flowsSendingAs(i.ID)}
}

func (a *App) identityResult(ctx context.Context, id string) (any, error) {
	for _, i := range a.alerts.Identities(ctx) {
		if i.ID == id {
			return a.identityView(i), nil
		}
	}
	return nil, notifyErr("", notify.ErrNoIdentity)
}

// notifyIdentitySet: a browser types the password before pictures can go
// somewhere new, through another bot or to another chat.
func (a *App) notifyIdentitySet(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.NotifyIdentitySetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	i := notify.Identity{ID: p.ID, Provider: p.Provider, Name: p.Name, Enabled: p.Enabled, QuietStart: p.QuietStart, QuietEnd: p.QuietEnd, Control: p.Control}
	for _, c := range p.Chats {
		i.Chats = append(i.Chats, notify.Chat(c))
	}
	now, _ := a.alerts.Identity(ctx, p.ID)
	if p.ID != "" {
		i.MutedUntil = now.MutedUntil
	}
	if p.ID == "" || (p.Control && !now.Control) || p.Token != nil && strings.TrimSpace(*p.Token) != "" ||
		slices.ContainsFunc(i.Chats, func(c notify.Chat) bool {
			return !slices.ContainsFunc(now.Chats, func(x notify.Chat) bool { return x.ID == strings.TrimSpace(c.ID) })
		}) {
		if err := x.Confirm(rpc.MethodNotifyIdentitySet); err != nil {
			return nil, err
		}
	}
	tctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	got, err := a.alerts.SetIdentity(tctx, i, p.Token)
	if err != nil {
		return nil, notifyErr(cmp.Or(now.Provider, p.Provider), err)
	}
	return a.identityResult(ctx, got.ID)
}

func (a *App) notifyIdentityRemove(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.NotifyIdentityRemoveParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if used := a.flowsSendingAs(p.ID); len(used) > 0 && !p.Accept {
		return nil, invalid("Scenarios use this account")
	}
	if err := a.alerts.RemoveIdentity(ctx, p.ID); err != nil {
		return nil, notifyErr("", err)
	}
	return struct{}{}, nil
}

func (a *App) notifySignInStart(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.NotifySignInStartParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if !p.Accept {
		return nil, invalid("Confirm the risk to the Zalo account first")
	}
	st, err := a.alerts.StartSignIn(ctx, p.ID, p.Enabled)
	if err != nil {
		return nil, notifyErr(notify.ZaloChat, err)
	}
	return signInState(st), nil
}

func signInState(st notify.SignInState) rpc.NotifySignInState {
	out := rpc.NotifySignInState{State: st.State, QR: st.QR, Name: st.Name, ID: st.Identity}
	if st.Err != nil {
		var re *rpc.Error
		if !errors.As(notifyErr(notify.ZaloChat, st.Err), &re) {
			re = rpc.NewError(rpc.CodeInternal, "Signing in to Zalo failed")
		}
		out.Error = re
	}
	return out
}

func (a *App) notifySignInStatus(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if err := rpc.DecodeParams(raw, &struct{}{}); err != nil {
		return nil, err
	}
	return signInState(a.alerts.SignIn()), nil
}

func (a *App) notifySignInCancel(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if err := rpc.DecodeParams(raw, &struct{}{}); err != nil {
		return nil, err
	}
	a.alerts.CancelSignIn()
	return struct{}{}, nil
}

func (a *App) notifyThreads(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.NotifyIDParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	tctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	l, err := a.alerts.Threads(tctx, p.ID)
	if err != nil {
		return nil, notifyErr(notify.ZaloChat, err)
	}
	out := rpc.NotifyThreadsResult{Items: make([]rpc.NotifyChat, len(l))}
	for k, c := range l {
		out.Items[k] = rpc.NotifyChat(c)
	}
	return out, nil
}

// identityChanged tells the user that a provider no longer takes an account.
func (a *App) identityChanged(i notify.Identity) {
	raise := a.raise.Load()
	if !i.Lost || raise == nil {
		return
	}
	(*raise)(store.Notice{Kind: notices.KindIdentityLost, Level: rpc.LevelError, Link: "settings/notifications", Params: map[string]string{"name": i.Name, "provider": i.Provider}})
}

func (a *App) notifyConfigSet(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.NotifyConfigSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	w := p.Webhook
	if w == nil {
		return a.notifyConfigGet(ctx, nil, nil)
	}
	if w.URL != nil && strings.TrimSpace(*w.URL) != "" {
		if err := x.Confirm(rpc.MethodNotifyConfigSet); err != nil {
			return nil, err
		}
	}
	err := a.alerts.SetWebhookConfig(ctx, notify.WebhookConfig{Enabled: w.Enabled, QuietStart: w.QuietStart, QuietEnd: w.QuietEnd}, w.URL, w.Secret)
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
	tctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	n, err := a.alerts.Test(tctx, p.ID)
	if err != nil {
		i, _ := a.alerts.Identity(ctx, p.ID)
		return nil, notifyErr(cmp.Or(i.Provider, notify.WebhookID), err)
	}
	return rpc.NotifyTestResult{Sent: n}, nil
}

var providerNames = map[string]string{notify.Telegram: "Telegram", notify.Zalo: "Zalo", notify.ZaloChat: "Zalo", notify.WebhookID: "Webhook"}

// notifyErr maps provider errors onto the existing error codes.
func notifyErr(id string, err error) error {
	name := providerNames[id]
	var rl *notify.RateLimitError
	var ae *notify.APIError
	switch {
	case errors.Is(err, notify.ErrNoIdentity):
		return rpc.NewError(rpc.CodeNotFound, "No account chosen, or it was removed")
	case errors.Is(err, notify.ErrSignedOut):
		return rpc.NewError(rpc.CodeDeviceAuth, "Signed out of Zalo: sign in again")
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

func (a *App) notifyVerify(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.NotifyVerifyParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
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

func (a *App) linkState(ctx context.Context, st notify.LinkState) rpc.NotifyLinkState {
	i, _ := a.alerts.Identity(ctx, st.Identity)
	provider := i.Provider
	out := rpc.NotifyLinkState{ID: st.Identity, State: st.State, Code: st.Code, BotName: st.BotName, ChatID: st.ChatID, ChatName: st.ChatName}
	if !st.ExpiresAt.IsZero() {
		out.ExpiresAt = st.ExpiresAt.UTC().Format(time.RFC3339)
	}
	if st.Err != nil {
		var re *rpc.Error
		if errors.As(notifyErr(provider, st.Err), &re) {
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
	tctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	st, err := a.alerts.StartLink(tctx, p.ID, p.RemoveWebhook)
	if err != nil {
		i, _ := a.alerts.Identity(ctx, p.ID)
		return nil, notifyErr(i.Provider, err)
	}
	a.log.Info("notify: waiting for a link code", "id", p.ID, "removeWebhook", p.RemoveWebhook)
	return a.linkState(ctx, st), nil
}

func (a *App) notifyLinkStatus(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.NotifyIDParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	return a.linkState(ctx, a.alerts.LinkStatus(p.ID)), nil
}

func (a *App) notifyLinkCancel(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.NotifyIDParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	a.alerts.CancelLink(p.ID)
	return struct{}{}, nil
}
