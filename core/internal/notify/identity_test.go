package notify_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
)

// The only bot of each provider becomes an identity with the same chats, and
// its token stays where it is.
func TestOldBotsBecomeIdentities(t *testing.T) {
	ctx := context.Background()
	api := fakes.NewTelegramAPI(token, "1001", "-100200")
	t.Cleanup(api.Close)
	set := &memSettings{m: map[string]string{
		"notify.telegram": `{"enabled":true,"chatIds":["1001","-100200"],"quietStart":"22:00","quietEnd":"06:00","kinds":["person"]}`,
		"notify.zalo":     `{"enabled":false,"chatIds":[]}`,
		"ui.chatNames":    `{"-100200":"Gia đình"}`,
	}}
	v := fakes.NewMemVault()
	_ = v.Put("notify/telegram/token", []byte(token))
	open := func() *notify.Notifier {
		n := notify.New(notify.Options{Settings: set, Vault: v, BaseURL: api.URL()})
		t.Cleanup(n.Close)
		return n
	}
	n := open()
	l := n.Identities(ctx)
	if len(l) != 1 {
		t.Fatalf("a bot never set up came along: %+v", l)
	}
	i := l[0]
	if i.ID != "telegram" || i.Name != "Telegram" || !i.Enabled || !i.Ready || i.QuietStart != "22:00" || i.Masked == "" ||
		!slices.Equal(i.Chats, []notify.Chat{{ID: "1001"}, {ID: "-100200", Name: "Gia đình"}}) {
		t.Fatalf("%+v", i)
	}
	if err := n.Direct(ctx, notify.Telegram, "telegram", []string{"1001", "-100200"}, "hi", nil); err != nil || len(api.Messages()) != 2 {
		t.Fatal(err, api.Messages())
	}
	// Once only: a bot removed stays removed.
	if err := n.RemoveIdentity(ctx, "telegram"); err != nil {
		t.Fatal(err)
	}
	if l := open().Identities(ctx); len(l) != 0 {
		t.Fatalf("came back: %+v", l)
	}
	if _, err := v.Get("notify/telegram/token"); err == nil {
		t.Fatal("token kept")
	}
	if err := n.Direct(ctx, notify.Telegram, "telegram", []string{"1001", "-100200"}, "hi", nil); !errors.Is(err, notify.ErrNoIdentity) {
		t.Fatal(err)
	}
}

type brokenSettings struct{ memSettings }

func (s *brokenSettings) GetSetting(context.Context, string) (string, error) {
	return "", errors.New("disk error")
}

// Accounts that could not be read are not replaced by an empty list.
func TestUnreadIdentitiesAreKept(t *testing.T) {
	api := fakes.NewTelegramAPI(token, "1001")
	t.Cleanup(api.Close)
	set := &brokenSettings{memSettings{m: map[string]string{notify.IdentitiesKey: "x"}}}
	n := notify.New(notify.Options{Settings: set, Vault: fakes.NewMemVault(), BaseURL: api.URL()})
	t.Cleanup(n.Close)
	tok := token
	if _, err := n.SetIdentity(context.Background(), notify.Identity{Provider: notify.Telegram}, &tok); err == nil || set.m[notify.IdentitiesKey] != "x" {
		t.Fatal("overwritten", err)
	}
}

// Two bots of one provider: alerts go to both, each to its own chats, and a
// scenario reaches only the one it names.
func TestSeveralIdentitiesOfOneProvider(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, nil)
	e.rules(t, ruleFor("d1", 0, both(model.EventPerson)))
	a, b := addBot(t, e.n, notify.Telegram, "Nhà", token), addBot(t, e.n, notify.Telegram, "", token)
	if a.ID == b.ID || a.Name != "Nhà" || !strings.HasPrefix(b.Name, "VNVR Test") {
		t.Fatalf("%+v %+v", a, b)
	}
	a.Chats, b.Chats = []notify.Chat{{ID: "1001", Name: "Me"}}, []notify.Chat{{ID: "-100200"}}
	for _, i := range []notify.Identity{a, b} {
		if _, err := e.n.SetIdentity(ctx, i, nil); err != nil {
			t.Fatal(err)
		}
	}
	e.n.Observe(ev(model.EventPerson, 1, true))
	m := waitMsgs(t, e.api, 2)
	if got := []string{m[0].ChatID, m[1].ChatID}; !slices.Contains(got, "1001") || !slices.Contains(got, "-100200") {
		t.Fatal(got)
	}
	if err := e.n.Direct(ctx, notify.Telegram, b.ID, []string{"-100200"}, "only b", nil); err != nil {
		t.Fatal(err)
	}
	if err := e.n.Direct(ctx, notify.Telegram, b.ID, nil, "nobody chosen", nil); !errors.Is(err, notify.ErrNoChats) {
		t.Fatal(err)
	}
	if err := e.n.Direct(ctx, notify.Telegram, b.ID, []string{"1001"}, "a chat of a", nil); !errors.Is(err, notify.ErrNoChats) {
		t.Fatal(err)
	}
	if err := e.n.Direct(ctx, notify.Zalo, b.ID, nil, "wrong kind", nil); !errors.Is(err, notify.ErrNoIdentity) {
		t.Fatal(err)
	}
	if m := e.api.Messages(); len(m) != 3 || m[2].ChatID != "-100200" {
		t.Fatalf("%+v", m)
	}
	// Switched off for alerts, it still works for scenarios.
	b.Enabled = false
	if _, err := e.n.SetIdentity(ctx, b, nil); err != nil || !slices.Equal(e.n.Ready(ctx), []string{a.ID}) {
		t.Fatal(err, e.n.Ready(ctx))
	}
	if err := e.n.Direct(ctx, notify.Telegram, b.ID, []string{"-100200"}, "still", nil); err != nil {
		t.Fatal(err)
	}
	// What the caller says about the account itself does not count.
	b.Provider, b.Account, b.Lost = notify.Zalo, "somebody", true
	if got, err := e.n.SetIdentity(ctx, b, nil); err != nil || got.Provider != notify.Telegram || got.Account == "somebody" || got.Lost {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := e.n.SetIdentity(ctx, notify.Identity{Provider: notify.Telegram}, nil); !errors.Is(err, notify.ErrNoToken) {
		t.Fatal(err)
	}
	if k := notify.SecretKeys(ctx, e.settings); !slices.Contains(k, "notify/"+a.ID+"/token") || !slices.Contains(k, "notify/"+b.ID+"/token") {
		t.Fatal("not in a backup", k)
	}
	if strings.Contains(e.settings.m[notify.IdentitiesKey]+e.logs.String(), "AAFake") {
		t.Fatal("token outside the vault")
	}
}

// A token taken back is noticed once, and again once it works.
func TestLostToken(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	var told []bool
	e := newEnv(t, func(o *notify.Options) {
		o.Changed = func(i notify.Identity) { mu.Lock(); told = append(told, i.Lost); mu.Unlock() }
	})
	i := addBot(t, e.n, notify.Telegram, "", token)
	i.Chats = []notify.Chat{{ID: "1001"}}
	_, _ = e.n.SetIdentity(ctx, i, nil)
	for range 2 {
		e.api.Fail(fakes.TelegramFailure{Status: 401, Description: "Unauthorized"})
		if err := e.n.Direct(ctx, notify.Telegram, i.ID, []string{"1001"}, "x", nil); !errors.Is(err, notify.ErrBadToken) {
			t.Fatal(err)
		}
	}
	if err := e.n.Direct(ctx, notify.Telegram, i.ID, []string{"1001"}, "x", nil); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(told, []bool{true, false}) {
		t.Fatal(told)
	}
}

// ---- Zalo Chat ----

type zenv struct {
	*env
	z    *fakes.Zalo
	mu   sync.Mutex
	now  time.Time
	told []notify.Identity
}

func newZalo(t *testing.T) *zenv {
	x := &zenv{z: &fakes.Zalo{UID: "555", Name: "Cửa hàng"}, now: time.Now()}
	x.env = newEnv(t, func(o *notify.Options) {
		o.ZaloChat, o.ZaloGap = x.z, time.Millisecond
		o.Now = func() time.Time { x.mu.Lock(); defer x.mu.Unlock(); return x.now }
		o.Changed = func(i notify.Identity) { x.mu.Lock(); x.told = append(x.told, i); x.mu.Unlock() }
	})
	return x
}

func (x *zenv) later(d time.Duration) { x.mu.Lock(); x.now = x.now.Add(d); x.mu.Unlock() }

func waitSignIn(t *testing.T, n *notify.Notifier, want string) notify.SignInState {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		st := n.SignIn()
		if st.State == want {
			return st
		}
		if time.Now().After(deadline) || st.State == notify.SignInFailed {
			t.Fatalf("sign-in %+v, want %s", st, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (x *zenv) signIn(t *testing.T, id string) notify.Identity {
	t.Helper()
	if _, err := x.n.StartSignIn(context.Background(), id, true); err != nil {
		t.Fatal(err)
	}
	i, _ := x.n.Identity(context.Background(), waitSignIn(t, x.n, notify.SignInDone).Identity)
	return i
}

func TestZaloChatSignInAndSend(t *testing.T) {
	ctx := context.Background()
	x := newZalo(t)
	x.z.Scan = make(chan struct{})
	if _, err := x.n.StartSignIn(ctx, "", true); err != nil {
		t.Fatal(err)
	}
	if st := waitSignIn(t, x.n, notify.SignInQR); len(st.QR) == 0 {
		t.Fatal("no QR code")
	}
	close(x.z.Scan)
	i, _ := x.n.Identity(ctx, waitSignIn(t, x.n, notify.SignInDone).Identity)
	if i.Provider != notify.ZaloChat || i.Name != "Cửa hàng" || i.AccountID != "555" || !i.Enabled {
		t.Fatalf("%+v", i)
	}
	chats, err := x.n.Threads(ctx, i.ID)
	if err != nil || len(chats) != 3 || chats[2] != (notify.Chat{ID: "group:9001", Name: "Gia đình"}) {
		t.Fatalf("%+v %v", chats, err)
	}
	if _, err := x.n.Test(ctx, i.ID); !errors.Is(err, notify.ErrNoChats) {
		t.Fatal(err)
	}
	i.Chats = []notify.Chat{chats[0], chats[2]}
	if _, err := x.n.SetIdentity(ctx, i, nil); err != nil {
		t.Fatal(err)
	}
	if err := x.n.Direct(ctx, notify.ZaloChat, i.ID, []string{"group:9001"}, "Có khách", nil); err != nil {
		t.Fatal(err)
	}
	if s := x.z.Sent(); len(s) != 1 || s[0].To != "9001" || !s[0].Group || s[0].Text != "Có khách" {
		t.Fatalf("%+v", s)
	}
	// The sign-in is in the vault and nowhere else, and works after a restart.
	raw, _ := json.Marshal(x.n.Identities(ctx))
	if s := string(raw) + x.settings.m[notify.IdentitiesKey] + x.logs.String(); strings.Contains(s, "zpw_sek") || strings.Contains(s, "cookie") {
		t.Fatal("sign-in outside the vault")
	}
	n2 := notify.New(notify.Options{Settings: x.settings, Vault: x.vault, ZaloChat: x.z})
	defer n2.Close()
	if sent, err := n2.Test(ctx, i.ID); err != nil || sent != 2 {
		t.Fatal(sent, err)
	}
	// The same account signed in again is the same identity.
	if again := x.signIn(t, ""); again.ID != i.ID || len(again.Chats) != 2 || len(x.n.Identities(ctx)) != 1 {
		t.Fatalf("%+v", again)
	}
	// Removing it signs out at Zalo.
	if err := x.n.RemoveIdentity(ctx, i.ID); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); !x.z.LoggedOut(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("still signed in at Zalo")
		}
	}
	if _, err := x.vault.Get("notify/" + i.ID + "/token"); err == nil {
		t.Fatal("sign-in kept")
	}
}

func TestZaloChatSignInEnds(t *testing.T) {
	ctx := context.Background()
	x := newZalo(t)
	i := x.signIn(t, "")
	i.Chats = []notify.Chat{{ID: "user:1001"}}
	_, _ = x.n.SetIdentity(ctx, i, nil)
	send := func() error { return x.n.Direct(ctx, notify.ZaloChat, i.ID, []string{"user:1001"}, "x", nil) }

	// Refused once, the sign-in being good: not lost, and not opened again for every refusal.
	x.z.Set(func(z *fakes.Zalo) { z.Refuse = 114 })
	var ae *notify.APIError
	for range 2 {
		if err := send(); !errors.As(err, &ae) {
			t.Fatal(err)
		}
	}
	if n := x.z.Logins(); n != 1 {
		t.Fatal("opened", n)
	}
	x.z.Set(func(z *fakes.Zalo) { z.Refuse = 0 })
	// No network does not end it either.
	x.z.Set(func(z *fakes.Zalo) { z.Down = true })
	if err := send(); !errors.Is(err, notify.ErrNetwork) {
		t.Fatal(err)
	}
	x.z.Set(func(z *fakes.Zalo) { z.Down = false })
	if err := send(); err != nil {
		t.Fatal(err)
	}

	x.z.Set(func(z *fakes.Zalo) { z.SignedOut = true })
	x.later(time.Hour)
	if err := send(); !errors.Is(err, notify.ErrSignedOut) {
		t.Fatal(err)
	}
	if got, _ := x.n.Identity(ctx, i.ID); !got.Lost || len(x.n.Ready(ctx)) != 0 {
		t.Fatalf("%+v", got)
	}
	x.mu.Lock()
	if len(x.told) != 1 || !x.told[0].Lost {
		t.Fatalf("told %+v", x.told)
	}
	x.mu.Unlock()
	if err := send(); !errors.Is(err, notify.ErrSignedOut) {
		t.Fatal(err)
	}

	// Another account does not take its place; the same one does, chats kept.
	x.z.Set(func(z *fakes.Zalo) { z.SignedOut, z.UID = false, "777" })
	if _, err := x.n.StartSignIn(ctx, i.ID, false); err != nil {
		t.Fatal(err)
	}
	waitSignIn(t, x.n, notify.SignInOther)
	x.z.Set(func(z *fakes.Zalo) { z.UID = "555" })
	if got := x.signIn(t, i.ID); got.ID != i.ID || got.Lost || len(got.Chats) != 1 || !got.Enabled {
		t.Fatalf("%+v", got)
	}
	if err := send(); err != nil {
		t.Fatal(err)
	}
	// The daily look notices it before an alert does.
	x.z.Set(func(z *fakes.Zalo) { z.SignedOut = true })
	x.n.CheckAccounts(ctx)
	if got, _ := x.n.Identity(ctx, i.ID); !got.Lost {
		t.Fatal("not noticed")
	}
}

func TestZaloChatSignInStops(t *testing.T) {
	ctx := context.Background()
	x := newZalo(t)
	x.z.Declined = true
	_, _ = x.n.StartSignIn(ctx, "", true)
	waitSignIn(t, x.n, notify.SignInDeclined)
	x.z.Set(func(z *fakes.Zalo) { z.Declined, z.Scan = false, make(chan struct{}) })
	_, _ = x.n.StartSignIn(ctx, "", true)
	waitSignIn(t, x.n, notify.SignInQR)
	x.n.CancelSignIn()
	if st := x.n.SignIn(); st.State != notify.SignInStopped || st.QR != nil {
		t.Fatalf("%+v", st)
	}
	if l := x.n.Identities(ctx); len(l) != 0 {
		t.Fatalf("%+v", l)
	}
	if _, err := x.n.StartSignIn(ctx, "nobody", true); !errors.Is(err, notify.ErrNoIdentity) {
		t.Fatal(err)
	}
}
