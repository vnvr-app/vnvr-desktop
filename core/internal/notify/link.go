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

// Linking a chat bot without typing ids: the user pastes the bot token,
// VNVR checks it (getMe) and shows a 6-digit code; the user sends the code
// to the bot, in a private chat or in a group where the bot was added.
// VNVR reads the bot's new messages (getUpdates) until the code arrives,
// adds that chat to the provider, saves the token, switches the provider
// on and answers in the chat. Only one link per provider runs at a time.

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
	Provider  string    `json:"provider"`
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

func (n *Notifier) botFor(id string) (*Bot, error) {
	switch id {
	case Telegram:
		return &n.bot, nil
	case Zalo:
		return &n.zalo, nil
	}
	return nil, ErrUnknownProvider
}

// tokenFor returns token when given, else the saved one of provider id.
func (n *Notifier) tokenFor(id string, token *string) (string, error) {
	if token != nil && strings.TrimSpace(*token) != "" {
		t := strings.TrimSpace(*token)
		valid := ValidToken
		if id == Zalo {
			valid = ValidZaloToken
		}
		if !valid(t) {
			return "", invalidf("bot token")
		}
		return t, nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	t := n.tgToken
	if id == Zalo {
		t = n.zlToken
	}
	if t == "" {
		return "", ErrNoToken
	}
	return t, nil
}

// Verify checks a bot token with the provider (the typed one, or the saved
// one when token is nil or empty) and returns the bot it belongs to. It
// saves nothing.
func (n *Notifier) Verify(ctx context.Context, id string, token *string) (BotInfo, error) {
	n.load(ctx)
	bot, err := n.botFor(id)
	if err != nil {
		return BotInfo{}, err
	}
	t, err := n.tokenFor(id, token)
	if err != nil {
		return BotInfo{}, err
	}
	return bot.GetMe(ctx, t)
}

func sixDigits() string {
	v, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return fmt.Sprintf("%06d", time.Now().UnixNano()%1_000_000)
	}
	return fmt.Sprintf("%06d", v.Int64())
}

// StartLink checks the token, optionally detaches the bot from its webhook,
// and starts waiting for a code; a link already running for the provider
// is stopped. The returned state has the code to show.
func (n *Notifier) StartLink(ctx context.Context, id string, token *string, removeWebhook bool) (LinkState, error) {
	n.load(ctx)
	bot, err := n.botFor(id)
	if err != nil {
		return LinkState{}, err
	}
	t, err := n.tokenFor(id, token)
	if err != nil {
		return LinkState{}, err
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
	// A webhook makes getUpdates fail: find out now, not after the code.
	var offset int64
	ups, err := bot.GetUpdates(ctx, t, 0, 0)
	if err != nil {
		return LinkState{}, err
	}
	for _, u := range ups {
		offset = max(offset, u.ID+1) // old Telegram messages are skipped
	}
	st := LinkState{Provider: id, State: LinkWaiting, Code: sixDigits(), ExpiresAt: n.o.Now().Add(LinkTTL), BotName: info.Name}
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

// LinkStatus returns the latest link of provider id (State "" when none).
func (n *Notifier) LinkStatus(id string) LinkState {
	n.mu.Lock()
	defer n.mu.Unlock()
	if l := n.links[id]; l != nil {
		return l.state
	}
	return LinkState{Provider: id}
}

// CancelLink stops waiting for a code.
func (n *Notifier) CancelLink(id string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if l := n.links[id]; l != nil && l.state.State == LinkWaiting {
		l.cancel()
		l.state.State, l.state.Code = LinkStopped, ""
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
	defer l.cancel()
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
			if err := n.addChat(context.WithoutCancel(ctx), st.Provider, token, u.ChatID); err != nil {
				n.setLink(l, func(s *LinkState) { s.State, s.Err, s.Code = LinkFailed, err, "" })
				return
			}
			n.setLink(l, func(s *LinkState) {
				s.State, s.ChatID, s.ChatName, s.Code = LinkLinked, u.ChatID, u.ChatName, ""
			})
			text := linkedText(n.language(ctx))
			if err := bot.SendMessage(context.WithoutCancel(ctx), token, u.ChatID, text); err != nil {
				n.log.Warn("notify: linked, but the confirmation was not sent", "provider", st.Provider, "err", err.Error())
			}
			return
		}
	}
	n.setLink(l, func(s *LinkState) { s.State, s.Code = LinkExpired, "" })
}

// addChat saves token and chat for provider id and switches it on.
func (n *Notifier) addChat(ctx context.Context, id, token, chat string) error {
	n.mu.Lock()
	c := n.tg
	if id == Zalo {
		c = n.zl
	}
	c.ChatIDs = slices.Clone(c.ChatIDs)
	n.mu.Unlock()
	if !slices.Contains(c.ChatIDs, chat) {
		if len(c.ChatIDs) >= maxChats {
			return invalidf("at most %d chats", maxChats)
		}
		c.ChatIDs = append(c.ChatIDs, chat)
	}
	c.Enabled = true
	if id == Zalo {
		return n.SetZaloConfig(ctx, c, &token)
	}
	return n.SetConfig(ctx, c, &token)
}

func linkedText(lang string) string {
	if lang == "vi" {
		return "✅ Đã kết nối với VNVR. Cảnh báo của các camera bạn chọn sẽ được gửi vào đây."
	}
	return "✅ Connected to VNVR. Alerts of the cameras you choose will arrive here."
}
