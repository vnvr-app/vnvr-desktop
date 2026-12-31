package notify

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"
)

// Linking a chat of a bot without typing ids: VNVR shows a 6-digit code; the user sends the code
// to the bot, in a private chat or in a group where the bot was added.
// VNVR reads the bot's new messages (getUpdates) until the code arrives,
// adds that chat to the bot's identity and answers in the chat. Only one link
// per identity runs at a time.

// Link states.
const (
	LinkWaiting = "waiting" // code shown, reading the bot's messages
	LinkLinked  = "linked"  // the code arrived; chat saved
	LinkFailed  = "failed"  // the bot cannot be read (Err says why)
	LinkExpired = "expired" // no code within LinkTTL
	LinkStopped = "stopped" // cancelled, or replaced by a new link
)

// LinkTTL is how long a code is waited for.
const LinkTTL = 10 * time.Minute

// LinkState is what the UI shows while linking.
type LinkState struct {
	Identity  string    `json:"id"`
	State     string    `json:"state"`
	Code      string    `json:"code,omitempty"`
	ExpiresAt time.Time `json:"expiresAt"`
	BotName   string    `json:"botName,omitempty"`
	ChatID    string    `json:"chatId,omitempty"`
	ChatName  string    `json:"chatName,omitempty"`
	// Err is set when State is LinkFailed (ErrBadToken, ErrWebhookSet...).
	Err error `json:"-"`
}

type link struct {
	state  LinkState
	cancel context.CancelFunc
}

func checkToken(provider, token string) (string, error) {
	token = strings.TrimSpace(token)
	valid := map[string]func(string) bool{Telegram: ValidToken, Zalo: ValidZaloToken}[provider]
	if valid == nil {
		return "", ErrUnknownProvider
	}
	if !valid(token) {
		return "", invalidf("bot token")
	}
	return token, nil
}

// Verify checks a bot token with its provider and returns the bot it belongs
// to. It saves nothing.
func (n *Notifier) Verify(ctx context.Context, provider, token string) (BotInfo, error) {
	t, err := checkToken(provider, token)
	if err != nil {
		return BotInfo{}, err
	}
	return n.bots[provider].GetMe(ctx, t)
}

func sixDigits() string {
	v, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return fmt.Sprintf("%06d", time.Now().UnixNano()%1_000_000)
	}
	return fmt.Sprintf("%06d", v.Int64())
}

// StartLink checks the bot, optionally detaches it from its webhook, and
// starts waiting for a code; a link already running for the identity is
// stopped. The returned state has the code to show.
func (n *Notifier) StartLink(ctx context.Context, id string, removeWebhook bool) (LinkState, error) {
	n.load(ctx)
	n.mu.Lock()
	i := n.find(id)
	n.mu.Unlock()
	if i == nil {
		return LinkState{}, ErrNoIdentity
	}
	bot, t := n.bots[i.Provider], i.secret
	if bot == nil {
		return LinkState{}, ErrUnknownProvider
	}
	if t == "" {
		return LinkState{}, ErrNoToken
	}
	info, err := bot.GetMe(ctx, t)
	if err != nil {
		return LinkState{}, err
	}
	if removeWebhook {
		if err := bot.DeleteWebhook(ctx, t); err != nil {
			return LinkState{}, err
		}
	}
	// Pause any active Telegram control poller on this token synchronously so
	// waitCode owns getUpdates exclusively (no 409 Conflict).
	if i.Provider == Telegram {
		n.stopTokenPoller(t)
	}
	// A webhook makes getUpdates fail: find out now, not after the code.
	var offset int64
	ups, err := bot.GetUpdates(ctx, t, 0, 0)
	if err != nil {
		n.syncControl()
		return LinkState{}, err
	}
	for _, u := range ups {
		offset = max(offset, u.ID+1) // old Telegram messages are skipped
	}
	st := LinkState{Identity: id, State: LinkWaiting, Code: sixDigits(), ExpiresAt: n.o.Now().Add(LinkTTL), BotName: info.Name}
	lctx, cancel := context.WithDeadline(n.ctx, st.ExpiresAt)
	n.mu.Lock()
	if old := n.links[id]; old != nil && old.state.State == LinkWaiting {
		old.cancel()
		old.state.State, old.state.Code = LinkStopped, ""
	}
	l := &link{state: st, cancel: cancel}
	if n.links == nil {
		n.links = map[string]*link{}
	}
	n.links[id] = l
	n.mu.Unlock()
	go n.waitCode(lctx, l, st, bot, t, offset)
	return st, nil
}

// LinkStatus returns the latest link of an identity (State "" when none).
func (n *Notifier) LinkStatus(id string) LinkState {
	n.mu.Lock()
	defer n.mu.Unlock()
	if l := n.links[id]; l != nil {
		return l.state
	}
	return LinkState{Identity: id}
}

// CancelLink stops waiting for a code.
func (n *Notifier) CancelLink(id string) {
	n.mu.Lock()
	stopped := false
	if l := n.links[id]; l != nil && l.state.State == LinkWaiting {
		l.cancel()
		l.state.State, l.state.Code = LinkStopped, ""
		stopped = true
	}
	n.mu.Unlock()
	if stopped {
		n.syncControl()
	}
}

func (n *Notifier) setLink(l *link, f func(*LinkState)) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if l.state.State == LinkWaiting {
		f(&l.state)
	}
}

// waitCode reads the bot's messages for st.Code; st is a copy of the
// state at the start (l.state changes under n.mu only).
func (n *Notifier) waitCode(ctx context.Context, l *link, st LinkState, bot *Bot, token string, offset int64) {
	defer func() {
		l.cancel()
		n.syncControl()
	}()
	code := st.Code
	fails := 0
	for ctx.Err() == nil {
		poll := min(n.o.LinkPoll, time.Until(st.ExpiresAt))
		ups, err := bot.GetUpdates(ctx, token, offset, poll)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			var rl *RateLimitError
			if errors.Is(err, ErrNetwork) || errors.As(err, &rl) || retryable(err) {
				fails++
				if fails < 20 {
					wait := min(n.o.RetryBase<<min(fails, 4), 30*time.Second)
					if rl != nil {
						wait = min(rl.RetryAfter, n.o.MaxRetryAfter)
					}
					select {
					case <-ctx.Done():
					case <-time.After(wait):
					}
					continue
				}
			}
			n.setLink(l, func(s *LinkState) { s.State, s.Err, s.Code = LinkFailed, err, "" })
			return
		}
		fails = 0
		for _, u := range ups {
			offset = max(offset, u.ID+1)
			if !strings.Contains(u.Text, code) {
				continue
			}
			if err := n.addChat(context.WithoutCancel(ctx), st.Identity, Chat{ID: u.ChatID, Name: u.ChatName}); err != nil {
				n.setLink(l, func(s *LinkState) { s.State, s.Err, s.Code = LinkFailed, err, "" })
				return
			}
			n.setLink(l, func(s *LinkState) {
				s.State, s.ChatID, s.ChatName, s.Code = LinkLinked, u.ChatID, u.ChatName, ""
			})
			text := linkedText(n.language(ctx))
			if err := bot.SendMessage(context.WithoutCancel(ctx), token, u.ChatID, text); err != nil {
				n.log.Warn("notify: linked, but the confirmation was not sent", "id", st.Identity, "err", err.Error())
			}
			return
		}
	}
	n.setLink(l, func(s *LinkState) { s.State, s.Code = LinkExpired, "" })
}

// addChat adds a chat to an identity.
func (n *Notifier) addChat(ctx context.Context, id string, chat Chat) error {
	i, ok := n.Identity(ctx, id)
	if !ok {
		return ErrNoIdentity
	}
	if at := slices.IndexFunc(i.Chats, func(c Chat) bool { return c.ID == chat.ID }); at < 0 {
		i.Chats = append(i.Chats, chat)
	} else if i.Chats[at].Name == "" {
		i.Chats[at].Name = chat.Name
	}
	_, err := n.put(ctx, i, nil)
	return err
}

func linkedText(lang string) string {
	if lang == "vi" {
		return "✅ Đã kết nối với VNVR. Tin nhắn của VNVR sẽ được gửi vào đây."
	}
	return "✅ Connected to VNVR. Messages of VNVR will arrive here."
}
