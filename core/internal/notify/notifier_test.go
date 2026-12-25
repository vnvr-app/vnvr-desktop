package notify_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/alerts"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// Made-up token of the right shape; never a real bot.
const token = "123456789:AAFakeTokenForTestsOnly_abcdefghijklm"

var jpeg = []byte{0xFF, 0xD8, 0xFF, 0xE0, 1, 2, 3, 0xFF, 0xD9}

type memSettings struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *memSettings) GetSetting(_ context.Context, k string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[k]
	if !ok {
		return "", store.ErrNotFound
	}
	return v, nil
}

func (s *memSettings) SetSetting(_ context.Context, k, v string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[k] = v
	return nil
}

type devices struct{}

func (devices) GetDevice(_ context.Context, id string) (*model.Device, error) {
	if id != "d1" {
		return nil, store.ErrNotFound
	}
	return &model.Device{ID: "d1", Name: "Test recorder", Channels: []model.Channel{{Index: 1, Name: "Gate"}, {Index: 2, Name: ""}}}, nil
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type env struct {
	api      *fakes.TelegramAPI
	n        *notify.Notifier
	settings *memSettings
	vault    *fakes.MemVault
	logs     *syncBuf
	ruled    bool // rules were set; enable leaves them alone
}

func newEnv(t *testing.T, mod func(*notify.Options)) *env {
	t.Helper()
	e := &env{
		api:      fakes.NewTelegramAPI(token, "1001", "-100200"),
		settings: &memSettings{m: map[string]string{}},
		vault:    fakes.NewMemVault(),
		logs:     &syncBuf{},
	}
	t.Cleanup(e.api.Close)
	o := notify.Options{
		Settings: e.settings, Vault: e.vault, Devices: devices{},
		Picture:       func(int64) ([]byte, error) { return jpeg, nil },
		BaseURL:       e.api.URL(),
		Logger:        slog.New(slog.NewTextHandler(e.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		PictureWait:   100 * time.Millisecond,
		RetryBase:     10 * time.Millisecond,
		MaxRetryAfter: 50 * time.Millisecond,
	}
	if mod != nil {
		mod(&o)
	}
	e.n = notify.New(o)
	t.Cleanup(e.n.Close)
	e.n.Start(context.Background())
	return e
}

func (e *env) enable(t *testing.T, mod func(*notify.Config)) {
	t.Helper()
	c := notify.DefaultConfig()
	c.Enabled = true
	c.ChatIDs = []string{"1001"}
	if mod != nil {
		mod(&c)
	}
	tok := token
	if err := e.n.SetConfig(context.Background(), c, &tok); err != nil {
		t.Fatal(err)
	}
	if !e.ruled {
		e.rules(t, alerts.Stored{DeviceID: "d1", Rule: both(model.EventKinds...)})
	}
}

// both is a rule with the same part for the camera's events and the AI's.
func both(kinds ...model.EventKind) alerts.Rule {
	ai := []model.EventKind{}
	for _, k := range kinds {
		if k == model.EventPerson || k == model.EventVehicle || k == model.EventOther {
			ai = append(ai, k)
		}
	}
	return alerts.Rule{
		Camera: &alerts.Part{Enabled: true, Kinds: kinds},
		AI:     &alerts.Part{Enabled: true, Kinds: ai},
	}
}

// rules replaces the alert rules (normalised like the app does).
func (e *env) rules(t *testing.T, list ...alerts.Stored) {
	t.Helper()
	for i := range list {
		if err := list[i].Rule.Normalize(list[i].Channel); err != nil {
			t.Fatal(err)
		}
	}
	e.ruled = true
	e.n.SetRules(list)
}

func waitMsgs(t *testing.T, api *fakes.TelegramAPI, n int) []fakes.TelegramMessage {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		m := api.Messages()
		if len(m) >= n {
			return m
		}
		if time.Now().After(deadline) {
			t.Fatalf("got %d messages, want %d", len(m), n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// quiet checks nothing more arrives for a short while.
func quiet(t *testing.T, api *fakes.TelegramAPI, n int) {
	t.Helper()
	time.Sleep(200 * time.Millisecond)
	if m := api.Messages(); len(m) != n {
		t.Fatalf("got %d messages, want %d: %+v", len(m), n, m)
	}
}

var nextID int64

func ev(kind model.EventKind, ch int, snap bool) model.Event {
	nextID++
	return model.Event{ID: nextID, DeviceID: "d1", Channel: ch, Kind: kind, Start: time.Now(), Snapshot: snap}
}

func TestBotErrors(t *testing.T) {
	api := fakes.NewTelegramAPI(token, "1001")
	defer api.Close()
	b := notify.Bot{BaseURL: api.URL()}
	ctx := context.Background()

	if err := b.SendMessage(ctx, token, "1001", "hi"); err != nil {
		t.Fatal(err)
	}
	if err := b.SendPhoto(ctx, token, "1001", "cap", jpeg); err != nil {
		t.Fatal(err)
	}
	if m := api.Messages(); len(m) != 2 || m[1].Method != "sendPhoto" || !bytes.Equal(m[1].Photo, jpeg) || m[1].Text != "cap" {
		t.Fatalf("messages %+v", m)
	}
	if err := b.SendMessage(ctx, "123:wrongwrongwrongwrongwrong", "1001", "hi"); !errors.Is(err, notify.ErrBadToken) {
		t.Fatalf("wrong token: %v", err)
	}
	if err := b.SendMessage(ctx, "nocolon", "1001", "hi"); !errors.Is(err, notify.ErrBadToken) {
		t.Fatalf("malformed token: %v", err)
	}
	if err := b.SendMessage(ctx, token, "42", "hi"); !errors.Is(err, notify.ErrChatNotFound) {
		t.Fatalf("unknown chat: %v", err)
	}
	api.Fail(fakes.TelegramFailure{Status: 403, Description: "Forbidden: bot was blocked by the user"})
	if err := b.SendMessage(ctx, token, "1001", "hi"); !errors.Is(err, notify.ErrChatNotFound) {
		t.Fatalf("blocked: %v", err)
	}
	api.Fail(fakes.TelegramFailure{Status: 429, Description: "Too Many Requests: retry after 7", RetryAfter: 7})
	var rl *notify.RateLimitError
	if err := b.SendMessage(ctx, token, "1001", "hi"); !errors.As(err, &rl) || rl.RetryAfter != 7*time.Second {
		t.Fatalf("429: %v", err)
	}
	api.Fail(fakes.TelegramFailure{Status: 502, Description: "Bad Gateway"})
	var ae *notify.APIError
	if err := b.SendMessage(ctx, token, "1001", "hi"); !errors.As(err, &ae) || ae.Status != 502 {
		t.Fatalf("502: %v", err)
	}

	// No network: the error must not quote the URL, which holds the token.
	down := notify.Bot{BaseURL: "http://127.0.0.1:1"}
	err := down.SendMessage(ctx, token, "1001", "hi")
	if !errors.Is(err, notify.ErrNetwork) {
		t.Fatalf("down: %v", err)
	}
	if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "AAFake") {
		t.Fatalf("token leaked in error: %v", err)
	}
}

func TestNormalize(t *testing.T) {
	ok := notify.DefaultConfig()
	ok.ChatIDs = []string{" 1001 ", "@my_channel", "-1001234567890", "1001"}
	if err := ok.Normalize(); err != nil {
		t.Fatal(err)
	}
	if len(ok.ChatIDs) != 3 || ok.ChatIDs[0] != "1001" {
		t.Fatalf("chats %v", ok.ChatIDs)
	}
	bad := []func(*notify.Config){
		func(c *notify.Config) { c.ChatIDs = []string{"abc"} },
		func(c *notify.Config) { c.ChatIDs = []string{"@ab"} },
		func(c *notify.Config) { c.QuietStart = "22:00" },
		func(c *notify.Config) { c.QuietStart, c.QuietEnd = "25:00", "06:00" },
	}
	for i, mod := range bad {
		c := notify.DefaultConfig()
		mod(&c)
		if err := c.Normalize(); !errors.Is(err, notify.ErrInvalid) {
			t.Errorf("case %d: %v", i, err)
		}
	}
	// The old global filter's fields are ignored when read back.
	var old notify.Config
	if err := json.Unmarshal([]byte(`{"enabled":true,"chatIds":["1"],"kinds":["person"],"allChannels":true}`), &old); err != nil || !old.Enabled {
		t.Fatalf("old config %+v %v", old, err)
	}
}

func TestConfigTokenInVault(t *testing.T) {
	e := newEnv(t, nil)
	ctx := context.Background()
	c, masked := e.n.Config(ctx)
	if c.Enabled || masked != "" || len(c.ChatIDs) != 0 {
		t.Fatalf("defaults %+v %q", c, masked)
	}
	bad := "not a token"
	if err := e.n.SetConfig(ctx, c, &bad); !errors.Is(err, notify.ErrInvalid) {
		t.Fatalf("bad token: %v", err)
	}
	e.enable(t, nil)
	c, masked = e.n.Config(ctx)
	if !c.Enabled || masked != "123456789:••••jklm" {
		t.Fatalf("after set %+v %q", c, masked)
	}
	if s := e.settings.m[notify.SettingKey]; strings.Contains(s, "AAFake") || !strings.Contains(s, "1001") {
		t.Fatalf("settings hold %q", s)
	}
	if b, err := e.vault.Get(notify.VaultKey); err != nil || string(b) != token {
		t.Fatalf("vault: %q %v", b, err)
	}
	// Omitted token keeps it; a new Notifier reads both back.
	c.QuietStart, c.QuietEnd = "22:00", "06:00"
	if err := e.n.SetConfig(ctx, c, nil); err != nil {
		t.Fatal(err)
	}
	n2 := notify.New(notify.Options{Settings: e.settings, Vault: e.vault})
	defer n2.Close()
	c2, m2 := n2.Config(ctx)
	if c2.QuietStart != "22:00" || m2 != masked || len(c2.ChatIDs) != 1 {
		t.Fatalf("reloaded %+v %q", c2, m2)
	}
	// "" deletes it.
	empty := ""
	if err := e.n.SetConfig(ctx, c, &empty); err != nil {
		t.Fatal(err)
	}
	if _, m := e.n.Config(ctx); m != "" {
		t.Fatalf("masked after delete %q", m)
	}
	if _, err := e.vault.Get(notify.VaultKey); err == nil {
		t.Fatal("token still in the vault")
	}
	if strings.Contains(e.logs.String(), "AAFake") {
		t.Fatal("token in logs")
	}
}

func TestTest(t *testing.T) {
	e := newEnv(t, nil)
	ctx := context.Background()
	if _, err := e.n.Test(ctx); !errors.Is(err, notify.ErrNoToken) {
		t.Fatalf("no token: %v", err)
	}
	e.enable(t, func(c *notify.Config) { c.Enabled = false; c.ChatIDs = []string{"1001", "-100200"} })
	n, err := e.n.Test(ctx)
	if err != nil || n != 2 {
		t.Fatalf("test: %d %v", n, err)
	}
	if m := e.api.Messages(); len(m) != 2 || !strings.Contains(m[0].Text, "VNVR") || m[1].ChatID != "-100200" {
		t.Fatalf("messages %+v", m)
	}
	e.enable(t, func(c *notify.Config) { c.ChatIDs = []string{"777"} })
	if _, err := e.n.Test(ctx); !errors.Is(err, notify.ErrChatNotFound) {
		t.Fatalf("chat: %v", err)
	}
	_ = e.settings.SetSetting(ctx, "ui.language", "vi")
	e.enable(t, nil)
	if _, err := e.n.Test(ctx); err != nil {
		t.Fatal(err)
	}
	if m := e.api.Messages(); !strings.Contains(m[len(m)-1].Text, "Tin nhắn thử") {
		t.Fatalf("vi text %q", m[len(m)-1].Text)
	}
}

func TestTelegramFollowsRules(t *testing.T) {
	e := newEnv(t, nil)
	// Telegram linked and on, but no camera has a rule: nothing is sent.
	e.rules(t)
	e.enable(t, nil)
	e.n.Observe(ev(model.EventPerson, 1, true))
	quiet(t, e.api, 0)
	if r := e.n.Recent(1); len(r) != 1 || r[0].Result != alerts.NoRule {
		t.Fatalf("recent %+v", r)
	}

	// Device default: person and vehicle; channel 2 overrides it off.
	e.rules(t,
		alerts.Stored{DeviceID: "d1", Channel: 0, Rule: alerts.Rule{Camera: &alerts.Part{Enabled: true, Kinds: []model.EventKind{model.EventPerson, model.EventVehicle}}}},
		alerts.Stored{DeviceID: "d1", Channel: 2, Rule: alerts.Rule{Camera: &alerts.Part{Enabled: false, Kinds: []model.EventKind{model.EventPerson}}}},
	)
	e.n.Observe(ev(model.EventPerson, 1, true))
	m := waitMsgs(t, e.api, 1)
	if m[0].Method != "sendPhoto" || !bytes.Equal(m[0].Photo, jpeg) || m[0].ChatID != "1001" {
		t.Fatalf("alert %+v", m[0])
	}
	for _, want := range []string{"Person", "Camera: Gate", "Device: Test recorder", "Time: "} {
		if !strings.Contains(m[0].Text, want) {
			t.Fatalf("caption %q lacks %q", m[0].Text, want)
		}
	}
	// Same channel within the cooldown; channel 2 is off; motion not chosen.
	e.n.Observe(ev(model.EventVehicle, 1, true))
	e.n.Observe(ev(model.EventPerson, 2, true))
	e.n.Observe(ev(model.EventMotion, 3, true))
	quiet(t, e.api, 1)
	got := []string{}
	for _, c := range e.n.Recent(3) {
		got = append(got, c.Result)
	}
	if strings.Join(got, ",") != "kind,rule-off,cooldown" {
		t.Fatalf("recent %v", got)
	}
	// Another channel is not held back; unnamed channel falls back to its number.
	e.n.Observe(ev(model.EventVehicle, 4, true))
	m = waitMsgs(t, e.api, 2)
	if !strings.Contains(m[1].Text, "Vehicle") || !strings.Contains(m[1].Text, "Camera: Channel 4") {
		t.Fatalf("second %q", m[1].Text)
	}
	// Later states of an alerted event are not checked again.
	n := len(e.n.Recent(0))
	e.n.Observe(model.Event{ID: nextID, DeviceID: "d1", Channel: 4, Kind: model.EventVehicle, Start: time.Now(), End: time.Now(), Snapshot: true})
	if len(e.n.Recent(0)) != n {
		t.Fatal("later state checked again")
	}
	// Stale events (a backlog after reconnecting) are skipped.
	old := ev(model.EventPerson, 5, true)
	old.Start = time.Now().Add(-time.Hour)
	e.n.Observe(old)
	quiet(t, e.api, 2)
	if r := e.n.Recent(1); r[0].Result != alerts.Stale {
		t.Fatalf("stale %+v", r)
	}

	// Gate camera: AI people inside zone z1 only; no camera part.
	e.rules(t, alerts.Stored{DeviceID: "d1", Channel: 7, Rule: alerts.Rule{AI: &alerts.Part{Enabled: true, Kinds: []model.EventKind{model.EventPerson}, Zones: []string{"z1"}}}})
	dev := ev(model.EventPerson, 7, true)
	e.n.Observe(dev)
	out := ev(model.EventPerson, 7, true)
	out.Source, out.Zones = model.SourceAI, []string{"z2"}
	e.n.Observe(out)
	quiet(t, e.api, 2)
	in := ev(model.EventPerson, 7, true)
	in.Source, in.Zones = model.SourceAI, []string{"z2", "z1"}
	e.n.Observe(in)
	waitMsgs(t, e.api, 3)
	got = got[:0]
	for _, c := range e.n.Recent(3) {
		got = append(got, c.Result)
	}
	if strings.Join(got, ",") != "sent,zone,no-rule" {
		t.Fatalf("recent %v", got)
	}

	// The rule matches but no provider is on: reported, cooldown not used.
	e.rules(t, alerts.Stored{DeviceID: "d1", Rule: both(model.EventKinds...)})
	e.enable(t, func(c *notify.Config) { c.Enabled = false })
	e.n.Observe(ev(model.EventTamper, 6, true))
	if r := e.n.Recent(1); r[0].Result != alerts.NoProvider {
		t.Fatalf("off %+v", r)
	}
	e.enable(t, nil)
	e.n.Observe(ev(model.EventTamper, 6, true))
	waitMsgs(t, e.api, 4)
}

func TestRecentIsBounded(t *testing.T) {
	e := newEnv(t, nil)
	for ch := 1; ch <= 70; ch++ {
		e.n.Observe(ev(model.EventPerson, ch, true))
	}
	r := e.n.Recent(0)
	if len(r) != 50 || r[0].Channel != 70 || r[49].Channel != 21 {
		t.Fatalf("recent %d, first %d", len(r), r[0].Channel)
	}
	if len(e.n.Recent(5)) != 5 {
		t.Fatal("limit")
	}
}

func TestQuietHours(t *testing.T) {
	now := time.Date(2026, 12, 17, 23, 30, 0, 0, time.Local)
	e := newEnv(t, func(o *notify.Options) { o.Now = func() time.Time { return now } })
	e.enable(t, func(c *notify.Config) { c.QuietStart, c.QuietEnd = "22:00", "06:00" })
	x := ev(model.EventPerson, 1, true)
	x.Start = now
	e.n.Observe(x)
	quiet(t, e.api, 0)
	now = time.Date(2026, 12, 18, 6, 0, 0, 0, time.Local)
	y := ev(model.EventPerson, 1, true)
	y.Start = now
	e.n.Observe(y)
	waitMsgs(t, e.api, 1)
}

func TestWaitsForPicture(t *testing.T) {
	e := newEnv(t, func(o *notify.Options) { o.PictureWait = 2 * time.Second })
	e.enable(t, nil)
	x := ev(model.EventPerson, 1, false)
	e.n.Observe(x)
	time.Sleep(50 * time.Millisecond)
	if len(e.api.Messages()) != 0 {
		t.Fatal("sent before the picture")
	}
	x.Snapshot = true
	e.n.Observe(x)
	if m := waitMsgs(t, e.api, 1); m[0].Method != "sendPhoto" {
		t.Fatalf("method %s", m[0].Method)
	}

	// No picture in time: text alone.
	e2 := newEnv(t, func(o *notify.Options) { o.PictureWait = 50 * time.Millisecond })
	e2.enable(t, nil)
	e2.n.Observe(ev(model.EventTamper, 1, false))
	if m := waitMsgs(t, e2.api, 1); m[0].Method != "sendMessage" || !strings.Contains(m[0].Text, "Tampering") {
		t.Fatalf("text alert %+v", m[0])
	}
}

func TestRetries(t *testing.T) {
	e := newEnv(t, nil)
	e.enable(t, nil)
	// A dropped connection and a 5xx are retried; a 429 is waited out.
	e.api.Fail(
		fakes.TelegramFailure{Drop: true},
		fakes.TelegramFailure{Status: 502, Description: "Bad Gateway"},
		fakes.TelegramFailure{Status: 429, Description: "Too Many Requests: retry after 1", RetryAfter: 1},
	)
	e.n.Observe(ev(model.EventPerson, 1, true))
	waitMsgs(t, e.api, 1)
	if c := e.api.Calls(); c != 4 {
		t.Fatalf("calls %d, want 4", c)
	}

	// A refusal that will not change is not retried.
	e.api.Fail(fakes.TelegramFailure{Status: 401, Description: "Unauthorized"})
	before := e.api.Calls()
	e.n.Observe(ev(model.EventPerson, 2, true))
	quiet(t, e.api, 1)
	if c := e.api.Calls() - before; c != 1 {
		t.Fatalf("401 tried %d times", c)
	}
	// Too many network failures: given up after MaxAttempts.
	e.api.Fail(fakes.TelegramFailure{Status: 500}, fakes.TelegramFailure{Status: 500}, fakes.TelegramFailure{Status: 500}, fakes.TelegramFailure{Status: 500}, fakes.TelegramFailure{Status: 500})
	before = e.api.Calls()
	e.n.Observe(ev(model.EventPerson, 3, true))
	quiet(t, e.api, 1)
	if c := e.api.Calls() - before; c != 4 {
		t.Fatalf("5xx tried %d times, want 4", c)
	}
	if strings.Contains(e.logs.String(), "AAFake") {
		t.Fatal("token in logs")
	}
}

func TestObserveNeverBlocks(t *testing.T) {
	e := newEnv(t, nil)
	e.api.Delay = 200 * time.Millisecond
	e.enable(t, nil)
	start := time.Now()
	for ch := 1; ch <= 200; ch++ {
		e.n.Observe(ev(model.EventPerson, ch, true))
	}
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Fatalf("Observe took %s for 200 events", d)
	}
	if !strings.Contains(e.logs.String(), "queue full") {
		t.Fatal("overflow not logged")
	}
}

func ruleFor(device string, ch int, r alerts.Rule) alerts.Stored {
	return alerts.Stored{DeviceID: device, Channel: ch, Rule: r}
}

// A live search that asked for notifications sends its matches even where no
// alert rule does, once per camera and kind within LiveCooldown.
func TestLiveSearchNotifies(t *testing.T) {
	wants := func(e model.Event) bool {
		return e.Source == model.SourceAI && e.Channel == 1 && e.Kind == model.EventPerson
	}
	e := newEnv(t, func(o *notify.Options) { o.Live = wants })
	e.rules(t)
	e.enable(t, nil)
	ai := func(k model.EventKind, ch int) model.Event {
		x := ev(k, ch, true)
		x.Source = model.SourceAI
		return x
	}
	e.n.Observe(ai(model.EventPerson, 1))
	m := waitMsgs(t, e.api, 1)
	if m[0].Method != "sendPhoto" || !strings.Contains(m[0].Text, "Person") {
		t.Fatalf("alert %+v", m[0])
	}
	// Within the cooldown; not a kind or camera the search watches; not AI.
	e.n.Observe(ai(model.EventPerson, 1))
	e.n.Observe(ai(model.EventVehicle, 1))
	e.n.Observe(ai(model.EventPerson, 2))
	e.n.Observe(ev(model.EventPerson, 1, true))
	quiet(t, e.api, 1)
	got := []string{}
	for _, c := range e.n.Recent(4) {
		got = append(got, c.Result)
	}
	if want := []string{alerts.NoRule, alerts.NoRule, alerts.NoRule, alerts.Cooldown}; !slices.Equal(got, want) {
		t.Fatalf("recent %v, want %v", got, want)
	}
}
