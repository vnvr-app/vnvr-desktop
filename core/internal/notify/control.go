package notify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"time"
)

// ControlCommand is one authorized incoming command or inline button tap from
// a linked private Telegram chat.
type ControlCommand struct {
	IdentityID string
	ChatID     string
	ChatName   string
	Text       string
	CallbackID string
	Data       string
	Reply      func(ctx context.Context, text string, photo []byte, rows [][]Button) error
	Answer     func(ctx context.Context, toast string) error
}

// ControlHandler handles one authorized Telegram remote-control command.
type ControlHandler func(ctx context.Context, cmd ControlCommand)

type tokenPoller struct {
	token  string
	cancel context.CancelFunc
	done   chan struct{}
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// isPrivateChatID allows only positive numeric private Telegram chat IDs
// (rejects negative group/supergroup IDs and @channel handles).
func isPrivateChatID(id, chatType string) bool {
	if chatType != "" && chatType != "private" {
		return false
	}
	if len(id) == 0 || id[0] < '1' || id[0] > '9' {
		return false
	}
	for i := 1; i < len(id); i++ {
		if id[i] < '0' || id[i] > '9' {
			return false
		}
	}
	return true
}

// MuteIdentity snoozes outgoing alerts on id until until (zero clears mute).
func (n *Notifier) MuteIdentity(ctx context.Context, id string, until time.Time) (Identity, error) {
	cur, ok := n.Identity(ctx, id)
	if !ok {
		return Identity{}, ErrNoIdentity
	}
	if until.IsZero() {
		cur.MutedUntil = 0
	} else {
		cur.MutedUntil = until.Unix()
	}
	return n.put(ctx, cur, nil)
}

func (n *Notifier) stopTokenPoller(token string) {
	key := tokenHash(token)
	n.pollMu.Lock()
	p := n.pollers[key]
	if p != nil {
		delete(n.pollers, key)
	}
	n.pollMu.Unlock()
	if p != nil {
		p.cancel()
		<-p.done
	}
}

func (n *Notifier) stopAllPollers() {
	n.pollMu.Lock()
	ps := make([]*tokenPoller, 0, len(n.pollers))
	for k, p := range n.pollers {
		ps = append(ps, p)
		delete(n.pollers, k)
	}
	n.pollMu.Unlock()
	for _, p := range ps {
		p.cancel()
	}
	for _, p := range ps {
		<-p.done
	}
}

// [VERIFIED-GOLDEN] Token-keyed Telegram control poller with LinkWaiting exclusion
func (n *Notifier) syncControl() {
	if n.o.Control == nil {
		n.stopAllPollers()
		return
	}
	n.mu.Lock()
	closed := n.closed
	linkingTokens := map[string]bool{}
	for _, l := range n.links {
		if l.state.State == LinkWaiting {
			if i := n.find(l.state.Identity); i != nil && i.secret != "" {
				linkingTokens[tokenHash(i.secret)] = true
			}
		}
	}
	want := map[string]string{} // tokenHash -> token
	if !closed {
		for _, i := range n.ids {
			if i.Provider != Telegram || !i.Control || i.Lost || i.secret == "" {
				continue
			}
			hasPriv := slices.ContainsFunc(i.Chats, func(c Chat) bool {
				return isPrivateChatID(c.ID, "")
			})
			if !hasPriv {
				continue
			}
			k := tokenHash(i.secret)
			if !linkingTokens[k] {
				want[k] = i.secret
			}
		}
	}
	n.mu.Unlock()

	var toStop []*tokenPoller
	n.pollMu.Lock()
	if n.pollers == nil {
		n.pollers = map[string]*tokenPoller{}
	}
	for k, p := range n.pollers {
		if _, ok := want[k]; !ok {
			toStop = append(toStop, p)
			delete(n.pollers, k)
		}
	}
	for k, tok := range want {
		if _, ok := n.pollers[k]; ok {
			continue
		}
		pctx, cancel := context.WithCancel(n.ctx)
		done := make(chan struct{})
		n.pollers[k] = &tokenPoller{token: tok, cancel: cancel, done: done}
		go n.runPoller(pctx, tok, done)
	}
	n.pollMu.Unlock()

	for _, p := range toStop {
		p.cancel()
		<-p.done
	}
}

func (n *Notifier) matchControlIdentity(token, chatID string) (string, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, i := range n.ids {
		if i.Provider != Telegram || !i.Control || i.Lost || i.secret != token {
			continue
		}
		if slices.ContainsFunc(i.Chats, func(c Chat) bool { return c.ID == chatID }) {
			return i.ID, true
		}
	}
	return "", false
}

// matchDispatchIdentity locates a linked private Telegram identity for an
// external master gateway (e.g. Hermes) even when i.Control is false so two
// processes never run competing getUpdates pollers on the same bot token.
func (n *Notifier) matchDispatchIdentity(identityID, chatID string) (string, string, bool) {
	if !isPrivateChatID(chatID, "private") {
		return "", "", false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	var fallback *identity
	for _, i := range n.ids {
		if i.Provider != Telegram || i.Lost || i.secret == "" {
			continue
		}
		if identityID != "" && i.ID != identityID {
			continue
		}
		if !slices.ContainsFunc(i.Chats, func(c Chat) bool { return c.ID == chatID }) {
			continue
		}
		if i.Enabled {
			return i.ID, i.secret, true
		}
		if fallback == nil {
			fallback = i
		}
	}
	if fallback != nil {
		return fallback.ID, fallback.secret, true
	}
	return "", "", false
}

// DispatchControl handles one authorized command or inline button callback
// forwarded by an external master Telegram bot gateway without starting a
// competing getUpdates poller.
func (n *Notifier) DispatchControl(ctx context.Context, identityID, chatID, chatName, text, callbackID, data string) error {
	if n.o.Control == nil {
		return ErrNoIdentity
	}
	bot := n.bots[Telegram]
	if bot == nil {
		return ErrNoIdentity
	}
	n.load(ctx)
	id, token, ok := n.matchDispatchIdentity(identityID, chatID)
	if !ok {
		return ErrNoIdentity
	}
	// Per-chat sliding rate limit: max 25 commands per 10 s.
	now := n.o.Now()
	n.dispatchMu.Lock()
	if n.dispatchWin == nil {
		n.dispatchWin = map[string][]time.Time{}
	}
	win := slices.DeleteFunc(n.dispatchWin[chatID], func(ts time.Time) bool { return now.Sub(ts) > 10*time.Second })
	if len(win) >= 25 {
		n.dispatchWin[chatID] = win
		n.dispatchMu.Unlock()
		return &RateLimitError{RetryAfter: 2 * time.Second}
	}
	n.dispatchWin[chatID] = append(win, now)
	n.dispatchMu.Unlock()

	cmd := ControlCommand{
		IdentityID: id,
		ChatID:     chatID,
		ChatName:   chatName,
		Text:       text,
		CallbackID: callbackID,
		Data:       data,
		Reply: func(rctx context.Context, replyText string, photo []byte, rows [][]Button) error {
			if len(photo) > 0 {
				if err := bot.SendPhotoMarkup(rctx, token, chatID, replyText, photo, rows); err == nil {
					return nil
				}
			}
			return bot.SendMessageMarkup(rctx, token, chatID, replyText, rows)
		},
		Answer: func(rctx context.Context, toast string) error {
			if callbackID == "" {
				return nil
			}
			return bot.AnswerCallback(rctx, token, callbackID, toast)
		},
	}
	n.o.Control(ctx, cmd)
	return nil
}

func (n *Notifier) runPoller(ctx context.Context, token string, done chan struct{}) {
	defer close(done)
	bot := n.bots[Telegram]
	if bot == nil {
		return
	}
	var offset int64
	// Drain queued backlog on startup so offline commands never replay.
	for range 20 {
		ups, err := bot.GetUpdates(ctx, token, offset, 0)
		if err != nil || len(ups) == 0 {
			break
		}
		for _, u := range ups {
			offset = max(offset, u.ID+1)
		}
	}
	fails := 0
	var win []time.Time
	for ctx.Err() == nil {
		ups, err := bot.GetUpdates(ctx, token, offset, n.o.CommandPoll)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if errors.Is(err, ErrBadToken) {
				n.mu.Lock()
				var ids []string
				for _, i := range n.ids {
					if i.Provider == Telegram && i.secret == token {
						ids = append(ids, i.ID)
					}
				}
				n.mu.Unlock()
				for _, id := range ids {
					n.lost(context.WithoutCancel(ctx), id, true)
				}
				return
			}
			fails++
			wait := min(n.o.RetryBase<<min(fails, 4), 30*time.Second)
			var rl *RateLimitError
			if errors.As(err, &rl) {
				wait = min(rl.RetryAfter, n.o.MaxRetryAfter)
			}
			t := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
			}
			continue
		}
		fails = 0
		now := n.o.Now()
		for _, u := range ups {
			offset = max(offset, u.ID+1)
			if !isPrivateChatID(u.ChatID, u.ChatType) {
				continue
			}
			// Drop stale text commands older than 2 minutes.
			if u.CallbackID == "" && u.SentUnix > 0 && now.Unix()-u.SentUnix > 120 {
				continue
			}
			id, ok := n.matchControlIdentity(token, u.ChatID)
			if !ok {
				continue
			}
			// Sliding rate limit: max 15 commands per 10 s per bot token.
			win = slices.DeleteFunc(win, func(ts time.Time) bool { return now.Sub(ts) > 10*time.Second })
			if len(win) >= 15 {
				continue
			}
			win = append(win, now)
			uCopy := u
			cmd := ControlCommand{
				IdentityID: id,
				ChatID:     uCopy.ChatID,
				ChatName:   uCopy.ChatName,
				Text:       uCopy.Text,
				CallbackID: uCopy.CallbackID,
				Data:       uCopy.Data,
				Reply: func(rctx context.Context, text string, photo []byte, rows [][]Button) error {
					if len(photo) > 0 {
						err := bot.SendPhotoMarkup(rctx, token, uCopy.ChatID, text, photo, rows)
						if err == nil {
							return nil
						}
					}
					return bot.SendMessageMarkup(rctx, token, uCopy.ChatID, text, rows)
				},
				Answer: func(rctx context.Context, toast string) error {
					return bot.AnswerCallback(rctx, token, uCopy.CallbackID, toast)
				},
			}
			n.o.Control(ctx, cmd)
		}
	}
}
