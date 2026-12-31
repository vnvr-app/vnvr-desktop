package notify

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// An identity is one account messages are sent from: a Telegram bot, a Zalo
// bot or a personal Zalo account. There may be any number per provider, each
// with its own chats. What signs it in lives in the vault only.

const (
	// IdentitiesKey holds every Identity as JSON in the settings table.
	IdentitiesKey = "notify.identities"
	// chatNamesKey held the names the user gave chats before identities had them.
	chatNamesKey  = "ui.chatNames"
	maxIdentities = 200
	maxName       = 60
)

var (
	// ErrNoIdentity: the identity was removed, or none was chosen.
	ErrNoIdentity = errors.New("no account chosen, or it was removed")
	// ErrSignedOut: a personal account has to sign in again.
	ErrSignedOut = errors.New("the account is signed out")
)

// Chat is a chat an identity may send to.
type Chat struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// Identity is an account to send from, without its secret.
type Identity struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Name     string `json:"name"`
	// Enabled: alerts go to its chats. Scenarios may use it either way.
	Enabled    bool   `json:"enabled"`
	Chats      []Chat `json:"chats"`
	QuietStart string `json:"quietStart,omitempty"`
	QuietEnd   string `json:"quietEnd,omitempty"`
	// Control enables 2-way Telegram remote control from linked private chats.
	Control bool `json:"control,omitempty"`
	// MutedUntil (Unix seconds) temporarily snoozes outgoing alerts (0: off).
	MutedUntil int64 `json:"mutedUntil,omitempty"`
	// Account and AccountID are the bot, or the Zalo account, it signs in as.
	Account   string `json:"account,omitempty"`
	AccountID string `json:"accountId,omitempty"`
	// Lost: the provider no longer takes the token or the sign-in.
	Lost bool `json:"lost,omitempty"`
}

type identity struct {
	Identity
	secret string
}

// IdentityView is an identity with its token in masked form.
type IdentityView struct {
	Identity
	Masked string
	Ready  bool
}

func secretKey(id string) string { return "notify/" + id + "/token" }

func (i *identity) ready() bool {
	return i.Enabled && i.secret != "" && len(i.Chats) > 0 && !(i.Provider == ZaloChat && i.Lost)
}

func (i Identity) chatIDs() []string {
	out := make([]string, len(i.Chats))
	for k, c := range i.Chats {
		out[k] = c.ID
	}
	return out
}

func (i Identity) clone() Identity {
	i.Chats = append([]Chat{}, i.Chats...)
	return i
}

var chatRules = map[string]*regexp.Regexp{
	Telegram: chatRE,
	Zalo:     zaloChatRE,
	ZaloChat: regexp.MustCompile(`^(user|group):[0-9]{1,30}$`),
}

func cut(s string, n int) string {
	s = strings.TrimSpace(strings.ToValidUTF8(s, ""))
	if utf8.RuneCountInString(s) > n {
		s = string([]rune(s)[:n])
	}
	return s
}

// normalize cleans i and checks it; the error wraps ErrInvalid.
func (i *Identity) normalize() error {
	re := chatRules[i.Provider]
	if re == nil {
		return ErrUnknownProvider
	}
	chats := []Chat{}
	for _, c := range i.Chats {
		c.ID, c.Name = strings.TrimSpace(c.ID), cut(c.Name, maxName)
		if c.ID == "" || slices.ContainsFunc(chats, func(x Chat) bool { return x.ID == c.ID }) {
			continue
		}
		if !re.MatchString(c.ID) {
			return invalidf("chat id %q", c.ID)
		}
		chats = append(chats, c)
	}
	if len(chats) > maxChats {
		return invalidf("at most %d chats", maxChats)
	}
	i.Chats = chats
	if i.Provider != Telegram {
		i.Control = false
	}
	i.Name = cmp.Or(cut(i.Name, maxName), cut(i.Account, maxName), providerNames[i.Provider])
	return checkQuiet(i.QuietStart, i.QuietEnd)
}

var providerNames = map[string]string{Telegram: "Telegram", Zalo: "Zalo Bot", ZaloChat: "Zalo Chat", WebhookID: "Webhook"}

// loadIdentities reads the identities, or makes them of the one Telegram bot
// and the one Zalo bot of older versions. Those keep the provider's name as
// their id: it leads to the token where it already is, and scenarios saved
// without an identity mean them.
func (n *Notifier) loadIdentities(ctx context.Context) []*identity {
	var list []Identity
	raw, err := n.o.Settings.GetSetting(ctx, IdentitiesKey)
	switch {
	case err != nil && !errors.Is(err, store.ErrNotFound):
		// Saving now would replace what could not be read.
		n.unread = err
		n.log.Error("notify: accounts not read", "err", err)
		return nil
	case raw != "":
		if err := json.Unmarshal([]byte(raw), &list); err != nil {
			n.log.Warn("notify: saved accounts unreadable, starting without", "err", err)
		}
	default:
		if list = n.oldBots(ctx); len(list) > 0 {
			if b, err := json.Marshal(list); err == nil {
				if err := n.o.Settings.SetSetting(ctx, IdentitiesKey, string(b)); err != nil {
					n.log.Warn("notify: accounts not migrated yet", "err", err)
				}
			}
			n.log.Info("notify: bots of an older version taken over", "count", len(list))
		}
	}
	out := []*identity{}
	for _, i := range list {
		if i.ID == "" || i.normalize() != nil {
			n.log.Warn("notify: a saved account is unreadable, left out", "id", i.ID, "provider", i.Provider)
			continue
		}
		out = append(out, &identity{Identity: i, secret: n.secret(secretKey(i.ID))})
	}
	return out
}

func (n *Notifier) oldBots(ctx context.Context) []Identity {
	names := map[string]string{}
	if s, err := n.o.Settings.GetSetting(ctx, chatNamesKey); err == nil {
		_ = json.Unmarshal([]byte(s), &names)
	}
	var out []Identity
	for _, b := range []struct{ provider, key string }{{Telegram, SettingKey}, {Zalo, ZaloSettingKey}} {
		s, err := n.o.Settings.GetSetting(ctx, b.key)
		if err != nil || s == "" {
			continue
		}
		var old struct {
			Enabled    bool     `json:"enabled"`
			ChatIDs    []string `json:"chatIds"`
			QuietStart string   `json:"quietStart"`
			QuietEnd   string   `json:"quietEnd"`
		}
		if err := json.Unmarshal([]byte(s), &old); err != nil {
			n.log.Warn("notify: settings of an older version unreadable", "key", b.key)
			continue
		}
		i := Identity{ID: b.provider, Provider: b.provider, Enabled: old.Enabled, QuietStart: old.QuietStart, QuietEnd: old.QuietEnd}
		for _, c := range old.ChatIDs {
			i.Chats = append(i.Chats, Chat{ID: c, Name: names[c]})
		}
		if n.secret(secretKey(i.ID)) == "" && len(i.Chats) == 0 || i.normalize() != nil {
			continue
		}
		out = append(out, i)
	}
	return out
}

// SecretKeys are the vault entries of the saved identities, for a backup.
func SecretKeys(ctx context.Context, s Settings) []string {
	out := []string{secretKey(Telegram), secretKey(Zalo)}
	var list []Identity
	if raw, err := s.GetSetting(ctx, IdentitiesKey); err == nil && json.Unmarshal([]byte(raw), &list) == nil {
		for _, i := range list {
			if k := secretKey(i.ID); !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	return out
}

// find needs n.mu.
func (n *Notifier) find(id string) *identity {
	for _, i := range n.ids {
		if i.ID == id {
			return i
		}
	}
	return nil
}

// saveIdentities writes the list; n.mu is held.
func (n *Notifier) saveIdentities(ctx context.Context, list []*identity) error {
	if n.unread != nil {
		return n.unread
	}
	out := make([]Identity, len(list))
	for k, i := range list {
		out[k] = i.Identity
	}
	b, err := json.Marshal(out)
	if err != nil {
		return err
	}
	if err := n.o.Settings.SetSetting(ctx, IdentitiesKey, string(b)); err != nil {
		return err
	}
	n.ids = list
	return nil
}

// Identities lists every identity, oldest first.
func (n *Notifier) Identities(ctx context.Context) []IdentityView {
	n.load(ctx)
	n.mu.Lock()
	defer n.mu.Unlock()
	out := []IdentityView{}
	for _, i := range n.ids {
		v := IdentityView{Identity: i.clone(), Ready: i.ready()}
		if i.Provider != ZaloChat {
			v.Masked = Mask(i.secret)
		}
		out = append(out, v)
	}
	return out
}

// Identity returns one identity.
func (n *Notifier) Identity(ctx context.Context, id string) (Identity, bool) {
	n.load(ctx)
	n.mu.Lock()
	defer n.mu.Unlock()
	if i := n.find(id); i != nil {
		return i.clone(), true
	}
	return Identity{}, false
}

func newIdentityID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "i" + hex.EncodeToString(b)
}

// put stores i (new when its id is not known) with secret, unless nil.
func (n *Notifier) put(ctx context.Context, i Identity, secret *string) (Identity, error) {
	if err := i.normalize(); err != nil {
		return Identity{}, err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.unread != nil {
		return Identity{}, n.unread
	}
	list := slices.Clone(n.ids)
	next := &identity{Identity: i.clone()}
	at := slices.IndexFunc(list, func(x *identity) bool { return x.ID == i.ID })
	if at < 0 && len(list) >= maxIdentities {
		return Identity{}, invalidf("at most %d accounts", maxIdentities)
	}
	if at >= 0 {
		next.secret = list[at].secret
	}
	if secret != nil {
		if err := n.putSecret(secretKey(i.ID), secret); err != nil {
			return Identity{}, err
		}
		next.secret = *secret
	}
	if at >= 0 {
		list[at] = next
	} else {
		list = append(list, next)
	}
	if err := n.saveIdentities(ctx, list); err != nil {
		if at < 0 && secret != nil {
			_ = n.o.Vault.Delete(secretKey(i.ID))
		}
		return Identity{}, err
	}
	return next.clone(), nil
}

// SetIdentity adds a bot (empty ID; token needed) or changes an identity's
// name, chats, switch and quiet hours. A token given is checked with the
// provider first. A Zalo Chat identity is added by signing in (StartSignIn).
func (n *Notifier) SetIdentity(ctx context.Context, i Identity, token *string) (Identity, error) {
	n.load(ctx)
	if i.ID != "" {
		old, ok := n.Identity(ctx, i.ID)
		if !ok {
			return Identity{}, ErrNoIdentity
		}
		i.Provider, i.Account, i.AccountID, i.Lost = old.Provider, old.Account, old.AccountID, old.Lost
	} else {
		i.Account, i.AccountID, i.Lost = "", "", false
	}
	if token != nil && strings.TrimSpace(*token) == "" {
		token = nil
	}
	if i.ID == "" && token == nil && i.Provider != ZaloChat {
		return Identity{}, ErrNoToken
	}
	if i.Provider == ZaloChat && (i.ID == "" || token != nil) {
		return Identity{}, invalidf("Zalo Chat signs in with a QR code")
	}
	if err := i.normalize(); err != nil {
		return Identity{}, err
	}
	if token != nil {
		t, err := checkToken(i.Provider, *token)
		if err != nil {
			return Identity{}, err
		}
		info, err := n.bots[i.Provider].GetMe(ctx, t)
		if err != nil {
			return Identity{}, err
		}
		token, i.Account, i.AccountID, i.Lost = &t, info.Name, info.ID, false
		if i.ID == "" {
			i.ID = newIdentityID()
			if strings.TrimSpace(i.Name) == "" || i.Name == providerNames[i.Provider] {
				i.Name = info.Name
			}
		}
	}
	got, err := n.put(ctx, i, token)
	if err == nil {
		n.syncControl()
	}
	return got, err
}

// RemoveIdentity forgets an identity and its secret. A Zalo account is signed
// out at Zalo as well, when it can be reached.
func (n *Notifier) RemoveIdentity(ctx context.Context, id string) error {
	n.load(ctx)
	n.CancelLink(id)
	n.mu.Lock()
	i := n.find(id)
	if i == nil {
		n.mu.Unlock()
		return ErrNoIdentity
	}
	if err := n.saveIdentities(ctx, slices.DeleteFunc(slices.Clone(n.ids), func(x *identity) bool { return x.ID == id })); err != nil {
		n.mu.Unlock()
		return err
	}
	// An older version would find its bot here.
	if old := map[string]string{Telegram: SettingKey, Zalo: ZaloSettingKey}[id]; old != "" {
		_ = n.o.Settings.SetSetting(ctx, old, "")
	}
	empty := ""
	err := n.putSecret(secretKey(id), &empty)
	acc := n.accounts[id]
	delete(n.accounts, id)
	n.mu.Unlock()
	if i.Provider == ZaloChat {
		go n.signOut(acc, i.secret, i.Lost)
	}
	n.syncControl()
	return err
}

// lost notes whether the provider takes the identity's token or sign-in, and
// tells the user the moment it no longer does.
func (n *Notifier) lost(ctx context.Context, id string, is bool) {
	n.mu.Lock()
	i := n.find(id)
	if i == nil || i.Lost == is {
		n.mu.Unlock()
		return
	}
	next := *i
	next.Lost = is
	list := slices.Clone(n.ids)
	list[slices.Index(list, i)] = &next
	if err := n.saveIdentities(ctx, list); err != nil {
		n.log.Warn("notify: account state not saved", "err", err)
		n.ids = list
	}
	who := next.clone()
	n.mu.Unlock()
	if is {
		n.log.Warn("notify: the provider no longer takes an account", "provider", who.Provider, "id", who.ID)
	}
	if n.o.Changed != nil {
		n.o.Changed(who)
	}
	n.syncControl()
}

// sendAs sends to one chat of an identity, once.
func (n *Notifier) sendAs(ctx context.Context, i *identity, chat, text string, img []byte) error {
	if i.secret == "" {
		return ErrNoToken
	}
	var err error
	if i.Provider == ZaloChat {
		err = n.zaloSend(ctx, i.ID, chat, text, img)
	} else {
		err = n.botSend(ctx, n.bots[i.Provider], i.secret, chat, text, img)()
	}
	switch {
	case err == nil:
		n.lost(context.WithoutCancel(ctx), i.ID, false)
	case errors.Is(err, ErrBadToken), errors.Is(err, ErrSignedOut):
		n.lost(context.WithoutCancel(ctx), i.ID, true)
	}
	return err
}
