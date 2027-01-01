package notify

import (
	"context"
	"errors"
	"slices"
	"sync"
)

// ErrNobody: no account or webhook can send.
var ErrNobody = errors.New("notify: no account can send")

// Target is one linked chat of an identity. The account WebhookID has no chat.
type Target struct{ Account, Chat string }

// Broadcast sends text to the chats in to, and p to the webhook when it is
// among them, and nobody else. As with Direct, the identity need not carry
// alerts, and a chat that is no longer linked gets nothing. It reports an
// error when nobody got it, so the caller can try again later. Alert rules and
// the accounts' quiet hours do not apply: the caller decides when.
func (n *Notifier) Broadcast(ctx context.Context, to []Target, text string, p WebhookPayload) error {
	n.load(ctx)
	n.mu.Lock()
	hook := n.wh.Enabled && n.whURL != ""
	whURL, whSecret := n.whURL, n.whSecret
	chats := map[string][]string{}
	for _, x := range to {
		if x.Account != WebhookID {
			chats[x.Account] = append(chats[x.Account], x.Chat)
		}
	}
	var ids []*identity
	for id := range chats {
		if i := n.find(id); i != nil {
			ids = append(ids, i)
		}
	}
	n.mu.Unlock()
	hook = hook && slices.Contains(to, Target{Account: WebhookID})

	var mu sync.Mutex
	errs := []error{ErrNobody}
	sent := 0
	result := func(err error) {
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			errs = append(errs, err)
		} else {
			sent++
		}
	}
	var wg sync.WaitGroup
	for _, i := range ids {
		if i.secret == "" || i.Provider == ZaloChat && i.Lost {
			continue
		}
		wg.Go(func() {
			for _, c := range i.Chats {
				if !slices.Contains(chats[i.ID], c.ID) {
					continue
				}
				last := ctx.Err()
				n.deliver(ctx, providerNames[i.Provider], func() error { last = n.sendAs(ctx, i, c.ID, text, nil); return last })
				result(last)
				if ctx.Err() != nil || errors.Is(last, ErrSignedOut) {
					return
				}
			}
		})
	}
	if hook {
		wg.Go(func() {
			p.Version, p.Text = 1, text
			last := ctx.Err()
			n.deliver(ctx, "Webhook", func() error { last = n.hook.Post(ctx, whURL, whSecret, p); return last })
			result(last)
		})
	}
	wg.Wait()
	if sent > 0 {
		return nil
	}
	return errors.Join(errs...)
}

// Language is the language messages are written in: "vi" or "en".
func (n *Notifier) Language(ctx context.Context) string { return n.language(ctx) }
