package notify

import (
	"context"
	"errors"
	"slices"
	"sync"
)

// ErrNobody: none of the accounts asked for is on and set up.
var ErrNobody = errors.New("no account to send to")

// Broadcast sends one text now to every chat of the accounts to (none: all
// that are on) and to the webhook, which gets p. It reports an error when
// nobody got it, so the caller can try again later. Alert rules and the
// accounts' quiet hours do not apply: the caller decides when.
func (n *Notifier) Broadcast(ctx context.Context, to []string, text string, p WebhookPayload) error {
	n.load(ctx)
	n.mu.Lock()
	ready := n.readyLocked()
	if len(to) > 0 {
		ready = slices.DeleteFunc(ready, func(id string) bool { return !slices.Contains(to, id) })
	}
	var ids []*identity
	for _, id := range ready {
		if i := n.find(id); i != nil {
			ids = append(ids, i)
		}
	}
	whURL, whSecret := n.whURL, n.whSecret
	n.mu.Unlock()
	if len(ready) == 0 {
		return ErrNobody
	}
	var mu sync.Mutex
	var errs []error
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
		wg.Go(func() {
			for _, c := range i.Chats {
				last := ctx.Err()
				n.deliver(ctx, providerNames[i.Provider], func() error { last = n.sendAs(ctx, i, c.ID, text, nil); return last })
				result(last)
				if ctx.Err() != nil || errors.Is(last, ErrSignedOut) {
					return
				}
			}
		})
	}
	if slices.Contains(ready, WebhookID) {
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
