package notify

import (
	"context"
	"errors"
	"slices"
)

// Loaded reports whether the saved accounts could be read.
func (n *Notifier) Loaded(ctx context.Context) bool {
	n.load(ctx)
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.unread == nil
}

// Direct sends one message now to the given chats of an identity and says
// how it went. provider guards against an id of another kind. A chat that
// is no longer linked gets nothing. The caller decides when to send: alert
// rules and quiet hours do not apply, and the identity need not carry alerts.
func (n *Notifier) Direct(ctx context.Context, provider, id string, chats []string, text string, img []byte) error {
	n.load(ctx)
	n.mu.Lock()
	i := n.find(id)
	n.mu.Unlock()
	switch {
	case i == nil || i.Provider != provider:
		return ErrNoIdentity
	case i.secret == "":
		return ErrNoToken
	case i.Provider == ZaloChat && i.Lost:
		return ErrSignedOut
	}
	linked := slices.DeleteFunc(i.chatIDs(), func(c string) bool { return !slices.Contains(chats, c) })
	if len(linked) == 0 {
		return ErrNoChats
	}
	if len(img) == 0 {
		img = nil
	}
	var errs []error
	for _, c := range linked {
		var last error
		n.deliver(ctx, providerNames[i.Provider], func() error { last = n.sendAs(ctx, i, c, text, img); return last })
		errs = append(errs, last)
	}
	return errors.Join(errs...)
}

// Call posts p to an address of the user's, unsigned.
func (n *Notifier) Call(ctx context.Context, address string, p WebhookPayload) error {
	if !ValidWebhookURL(address) {
		return ErrNoURL
	}
	var last error
	n.deliver(ctx, "Webhook", func() error { last = n.hook.Post(ctx, address, "", p); return last })
	return last
}
