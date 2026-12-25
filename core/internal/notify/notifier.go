package notify

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/alerts"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

// Provider ids, in the order they are shown and sent to.
const (
	Telegram  = "telegram"
	Zalo      = "zalo"
	WebhookID = "webhook"
)

// Providers lists every provider id.
var Providers = []string{Telegram, Zalo, WebhookID}

const (
	// SettingKey holds the Telegram Config as JSON in the settings table.
	SettingKey = "notify.telegram"
	// VaultKey holds the Telegram bot token.
	VaultKey = "notify/telegram/token"
	// ZaloSettingKey and ZaloVaultKey are the same for the Zalo bot.
	ZaloSettingKey = "notify.zalo"
	ZaloVaultKey   = "notify/zalo/token"
	// WebhookSettingKey holds WebhookConfig; the address and the signing
	// secret live in the vault.
	WebhookSettingKey = "notify.webhook"
	WebhookURLKey     = "notify/webhook/url"
	WebhookSecretKey  = "notify/webhook/secret"
	// DefaultZaloAPI is the Zalo Bot API base URL.
	DefaultZaloAPI = "https://bot-api.zaloplatforms.com"

	maxChats  = 10
	queueSize = 32
	// recentSize is how many checks alerts.recent keeps.
	recentSize = 50
)

var (
	// ErrInvalid wraps every validation error of SetConfig.
	ErrInvalid = errors.New("invalid notification settings")
	// ErrNoToken: Test was called before a bot token was saved.
	ErrNoToken = errors.New("no bot token saved")
	// ErrNoChats: Test was called before a chat id was saved.
	ErrNoChats = errors.New("no chat id saved")
	// ErrNoURL: the webhook was tested before an address was saved.
	ErrNoURL = errors.New("no webhook address saved")
	// ErrUnknownProvider: not one of Providers.
	ErrUnknownProvider = errors.New("unknown notification provider")
)

// Config is the setup of a chat bot provider (Telegram or Zalo), without
// the token (that lives in the vault). Which events alert is not here: the
// per-camera alert rules decide.
type Config struct {
	Enabled    bool     `json:"enabled"`
	ChatIDs    []string `json:"chatIds"`
	QuietStart string   `json:"quietStart,omitempty"`
	QuietEnd   string   `json:"quietEnd,omitempty"`
}

// DefaultConfig is used until the user saves one: off, no chats.
func DefaultConfig() Config {
	return Config{ChatIDs: []string{}}
}

// WebhookConfig is the webhook setup without the address and the secret.
type WebhookConfig struct {
	Enabled    bool   `json:"enabled"`
	QuietStart string `json:"quietStart,omitempty"`
	QuietEnd   string `json:"quietEnd,omitempty"`
}

// Normalize checks the quiet hours.
func (c *WebhookConfig) Normalize() error { return checkQuiet(c.QuietStart, c.QuietEnd) }

// Check is the outcome of one event's first sighting (alerts.recent).
type Check struct {
	EventID  int64           `json:"eventId"`
	At       time.Time       `json:"at"`
	DeviceID string          `json:"deviceId"`
	Channel  int             `json:"channel"`
	Kind     model.EventKind `json:"kind"`
	Source   string          `json:"source,omitempty"`
	// Result is one of the alerts.* results ("sent", "no-rule", "zone"...).
	Result string `json:"result"`
}

var (
	tokenRE     = regexp.MustCompile(`^[0-9]{3,20}:[A-Za-z0-9_-]{20,100}$`)
	chatRE      = regexp.MustCompile(`^(-?[0-9]{1,20}|@[A-Za-z][A-Za-z0-9_]{3,31})$`)
	zaloTokenRE = regexp.MustCompile(`^[0-9]{3,20}:[A-Za-z0-9_-]{10,200}$`)
	zaloChatRE  = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
	clockRE     = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	invalidf    = func(format string, a ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
	}
)

// ValidToken reports whether s looks like a Telegram bot token ("<bot id>:<secret>").
func ValidToken(s string) bool { return tokenRE.MatchString(s) }

// ValidZaloToken reports whether s looks like a Zalo bot token.
func ValidZaloToken(s string) bool { return zaloTokenRE.MatchString(s) }

// Normalize cleans a Telegram config and checks it; the error wraps ErrInvalid.
func (c *Config) Normalize() error { return c.normalize(chatRE) }

// NormalizeZalo is Normalize for the Zalo bot's chat ids.
func (c *Config) NormalizeZalo() error { return c.normalize(zaloChatRE) }

func (c *Config) normalize(re *regexp.Regexp) error {
	chats := []string{}
	for _, id := range c.ChatIDs {
		id = strings.TrimSpace(id)
		if id == "" || slices.Contains(chats, id) {
			continue
		}
		if !re.MatchString(id) {
			return invalidf("chat id %q", id)
		}
		chats = append(chats, id)
	}
	if len(chats) > maxChats {
		return invalidf("at most %d chats", maxChats)
	}
	c.ChatIDs = chats
	return checkQuiet(c.QuietStart, c.QuietEnd)
}

func checkQuiet(start, end string) error {
	if (start == "") != (end == "") ||
		start != "" && (!clockRE.MatchString(start) || !clockRE.MatchString(end)) {
		return invalidf("quiet hours")
	}
	return nil
}

// Settings is the part of the store the notifier uses.
type Settings interface {
	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Devices finds a device for the names in an alert.
type Devices interface {
	GetDevice(ctx context.Context, id string) (*model.Device, error)
}

// Options build a Notifier. Settings and Vault are required.
type Options struct {
	Settings Settings
	Vault    vault.Vault
	Devices  Devices
	// Picture returns the stored picture of an event; nil: never a picture.
	Picture func(id int64) ([]byte, error)
	BaseURL string       // Telegram Bot API; DefaultBotAPI when empty (tests use httptest)
	ZaloURL string       // Zalo Bot API; DefaultZaloAPI when empty
	HTTP    *http.Client // nil: a client with a 30 s timeout
	Logger  *slog.Logger
	// PictureWait is how long a new event waits for its picture before it
	// is sent as text (8 s).
	PictureWait time.Duration
	// RetryBase is the first wait after a network error; it doubles (2 s).
	RetryBase time.Duration
	// MaxAttempts bounds sends of one message on network errors (4).
	MaxAttempts int
	// LinkPoll is the long-polling wait of getUpdates while linking a chat (25 s).
	LinkPoll time.Duration
	// MaxRetryAfter caps a 429 wait (5 min).
	MaxRetryAfter time.Duration
	Now           func() time.Time
	// AfterFunc schedules the violation budget's summaries (tests);
	// nil: time.AfterFunc.
	AfterFunc func(time.Duration, func()) *time.Timer
	// Location is the clock of rule schedules and quiet hours (time.Local).
	Location *time.Location
	// Live reports whether a live search that asked for notifications
	// (ai.live.start notify) wants this event sent. Such an event is sent
	// even without an alert rule, at most once per LiveCooldown per camera
	// and kind; quiet hours still apply. nil: no live searches.
	Live func(e model.Event) bool
}

// LiveCooldown spaces the notifications of a live search on one camera and kind.
const LiveCooldown = 60 * time.Second

type job struct {
	event model.Event
	photo bool
	to    []string // provider ids, decided at the check
	// scan, when set, makes this a "scan finished" message instead of an
	// alert for event.
	scan *ScanSummary
	// held > 0 makes this the summary of that many violation alerts held
	// by the hourly budget; event is the last of them.
	held int
	// person, when set, makes this a "somebody was recognised" message.
	person *PersonSeen
	// vehicle, when set, makes this a message about a gate.
	vehicle *VehiclePass
}

// VehiclePass is a vehicle going in or out of a gate, or staying too long.
type VehiclePass struct {
	Event    string // "in", "out" or "overstay"
	Unknown  bool   // not on the vehicle list
	Gate     string
	Plate    string // empty: unreadable
	Vehicle  string // its name on the list
	DeviceID string
	Channel  int
	At       time.Time
	Picture  []byte // JPEG; nil: none
}

// Vehicle sends one message about a pass to every ready provider outside its
// quiet hours. It returns the providers it goes to.
func (n *Notifier) Vehicle(ctx context.Context, v VehiclePass) []string {
	n.load(ctx)
	n.mu.Lock()
	defer n.mu.Unlock()
	to := []string{}
	for _, id := range n.readyLocked() {
		if !n.quietLocked(id, n.o.Now()) {
			to = append(to, id)
		}
	}
	if len(to) > 0 {
		n.enqueue(job{to: to, vehicle: &v})
	}
	return to
}

func (n *Notifier) sendVehicle(ctx context.Context, j job, lang, tgToken string, tgChats []string, zlToken string, zlChats []string, whURL, whSecret string) {
	v := j.vehicle
	deviceName, camera := n.describe(ctx, model.Event{DeviceID: v.DeviceID, Channel: v.Channel}, lang)
	text := vehicleText(lang, *v, camera)
	for _, id := range j.to {
		switch id {
		case Telegram:
			for _, chat := range tgChats {
				n.deliver(ctx, "Telegram", n.botSend(ctx, &n.bot, tgToken, chat, text, v.Picture))
			}
		case Zalo:
			for _, chat := range zlChats {
				n.deliver(ctx, "Zalo", n.botSend(ctx, &n.zalo, zlToken, chat, text, v.Picture))
			}
		case WebhookID:
			if whURL == "" {
				continue
			}
			w := WebhookPayload{Type: "vnvr.vehicle", Version: 1, Text: text, Vehicle: &WebhookVehicle{Event: v.Event, Unknown: v.Unknown, Gate: v.Gate,
				Plate: v.Plate, Name: v.Vehicle, DeviceID: v.DeviceID, DeviceName: deviceName, Channel: v.Channel, Camera: camera, At: v.At.UTC()}}
			if v.Picture != nil {
				w.Picture = base64.StdEncoding.EncodeToString(v.Picture)
			}
			n.deliver(ctx, "Webhook", func() error { return n.hook.Post(ctx, whURL, whSecret, w) })
		}
		if ctx.Err() != nil {
			return
		}
	}
}

func vehicleText(lang string, v VehiclePass, camera string) string {
	w := words[lang]
	plate := v.Plate
	if plate == "" {
		plate = w["vehicle.unreadable"]
	}
	s := "🚘 " + fmt.Sprintf(w["vehicle."+v.Event], plate) + "\n"
	if v.Vehicle != "" {
		s += w["vehicle.name"] + ": " + v.Vehicle + "\n"
	}
	if v.Unknown {
		s += w["vehicle.unknown"] + "\n"
	}
	s += w["gate"] + ": " + v.Gate + "\n"
	if camera != "" {
		s += w["camera"] + ": " + camera + "\n"
	}
	return s + w["time"] + ": " + v.At.Local().Format(w["timefmt"])
}

// PersonSeen is an enrolled person recognised by a camera.
type PersonSeen struct {
	PersonID string
	Name     string
	DeviceID string
	Channel  int
	At       time.Time
	Picture  []byte // the face, JPEG; nil: none
	Test     bool   // the user tries it out
}

// Person sends one message about somebody recognised to every ready
// provider outside its quiet hours (a test ignores them). It returns the
// providers it goes to.
func (n *Notifier) Person(ctx context.Context, p PersonSeen) []string {
	n.load(ctx)
	n.mu.Lock()
	defer n.mu.Unlock()
	to := []string{}
	for _, id := range n.readyLocked() {
		if p.Test || !n.quietLocked(id, n.o.Now()) {
			to = append(to, id)
		}
	}
	if len(to) > 0 {
		n.enqueue(job{to: to, person: &p})
	}
	return to
}

// ScanSummary is a Playback AI scan that has finished.
type ScanSummary struct {
	JobID   string
	Failed  bool // every part failed
	Found   int
	Cameras int
	From    time.Time
	To      time.Time
}

// ScanDone sends one "scan finished" message to every ready provider. The
// user asked for it on this scan, so no rule, cooldown or quiet hours apply.
// It reports whether any provider was ready.
func (n *Notifier) ScanDone(ctx context.Context, sum ScanSummary) bool {
	n.load(ctx)
	n.mu.Lock()
	defer n.mu.Unlock()
	to := n.readyLocked()
	if len(to) == 0 {
		return false
	}
	n.enqueue(job{to: to, scan: &sum})
	return true
}

type pending struct {
	event model.Event
	to    []string
	timer *time.Timer
}

// Notifier turns events into alerts on every provider that is on. Observe
// never blocks: matching events go to a small queue that one goroutine
// sends, with retries; when the queue is full the alert is dropped.
type Notifier struct {
	o    Options
	bot  Bot
	zalo Bot
	hook Webhook
	log  *slog.Logger

	mu       sync.Mutex
	tg       Config
	tgToken  string
	zl       Config
	zlToken  string
	wh       WebhookConfig
	whURL    string
	whSecret string
	rules    alerts.Set
	recent   []Check // oldest first
	seen     map[int64]time.Time
	last     map[string]time.Time // device:channel:scope -> last alert
	waiting  map[int64]*pending
	closed   bool
	dropped  int
	queue    chan job
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	loadOnce sync.Once
	links    map[string]*link   // provider -> latest chat link
	budgets  map[string]*budget // device:channel:rule type -> this hour's violation alerts
	after    func(time.Duration, func()) *time.Timer
}

// New returns a Notifier; call Start to load the config and begin sending.
func New(o Options) *Notifier {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.PictureWait == 0 {
		o.PictureWait = 8 * time.Second
	}
	if o.RetryBase <= 0 {
		o.RetryBase = 2 * time.Second
	}
	if o.MaxAttempts <= 0 {
		o.MaxAttempts = 4
	}
	if o.MaxRetryAfter <= 0 {
		o.MaxRetryAfter = 5 * time.Minute
	}
	if o.LinkPoll <= 0 {
		o.LinkPoll = 25 * time.Second
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Location == nil {
		o.Location = time.Local
	}
	if o.AfterFunc == nil {
		o.AfterFunc = time.AfterFunc
	}
	zaloURL := o.ZaloURL
	if zaloURL == "" {
		zaloURL = DefaultZaloAPI
	}
	ctx, cancel := context.WithCancel(context.Background())
	n := &Notifier{
		o:       o,
		bot:     Bot{BaseURL: o.BaseURL, HTTP: o.HTTP},
		zalo:    Bot{BaseURL: zaloURL, HTTP: o.HTTP, JSON: true},
		hook:    Webhook{HTTP: o.HTTP},
		log:     o.Logger,
		tg:      DefaultConfig(),
		zl:      DefaultConfig(),
		seen:    map[int64]time.Time{},
		last:    map[string]time.Time{},
		waiting: map[int64]*pending{},
		budgets: map[string]*budget{},
		after:   o.AfterFunc,
		queue:   make(chan job, queueSize),
		ctx:     ctx,
		cancel:  cancel,
		done:    make(chan struct{}),
	}
	go n.run()
	return n
}

// Start loads the saved config and secrets; until then no alert is sent.
func (n *Notifier) Start(ctx context.Context) { n.load(ctx) }

func (n *Notifier) load(ctx context.Context) {
	n.loadOnce.Do(func() {
		if n.o.Settings == nil || n.o.Vault == nil {
			return
		}
		tg := DefaultConfig()
		n.readSetting(ctx, SettingKey, &tg, func() error { return tg.Normalize() })
		zl := DefaultConfig()
		n.readSetting(ctx, ZaloSettingKey, &zl, func() error { return zl.NormalizeZalo() })
		var wh WebhookConfig
		n.readSetting(ctx, WebhookSettingKey, &wh, func() error { return wh.Normalize() })
		tgToken, zlToken := n.secret(VaultKey), n.secret(ZaloVaultKey)
		whURL, whSecret := n.secret(WebhookURLKey), n.secret(WebhookSecretKey)
		n.mu.Lock()
		n.tg, n.tgToken, n.zl, n.zlToken = tg, tgToken, zl, zlToken
		n.wh, n.whURL, n.whSecret = wh, whURL, whSecret
		n.mu.Unlock()
	})
}

// readSetting fills v from key; v is reset when the saved value is unreadable.
func (n *Notifier) readSetting(ctx context.Context, key string, v any, check func() error) {
	s, err := n.o.Settings.GetSetting(ctx, key)
	if err != nil || s == "" {
		return
	}
	if json.Unmarshal([]byte(s), v) != nil || check() != nil {
		n.log.Warn("notify: saved settings unreadable, using defaults", "key", key)
		switch x := v.(type) {
		case *Config:
			*x = DefaultConfig()
		case *WebhookConfig:
			*x = WebhookConfig{}
		}
	}
}

func (n *Notifier) secret(key string) string {
	b, err := n.o.Vault.Get(key)
	if err == nil {
		return string(b)
	}
	if !errors.Is(err, vault.ErrNotFound) {
		n.log.Warn("notify: cannot read a secret from the vault", "key", key, "err", err)
	}
	return ""
}

// putSecret applies a secret update: nil keeps, "" deletes, else replaces.
func (n *Notifier) putSecret(key string, v *string) error {
	if v == nil {
		return nil
	}
	if *v == "" {
		if err := n.o.Vault.Delete(key); err != nil && !errors.Is(err, vault.ErrNotFound) {
			return err
		}
		return nil
	}
	return n.o.Vault.Put(key, []byte(*v))
}

// Close stops the sender; queued alerts are dropped.
func (n *Notifier) Close() {
	n.mu.Lock()
	n.closed = true
	for id, p := range n.waiting {
		p.timer.Stop()
		delete(n.waiting, id)
	}
	n.stopBudgets()
	n.mu.Unlock()
	n.cancel()
	<-n.done
}

// Config returns the Telegram config and its token in masked form ("" when none).
func (n *Notifier) Config(ctx context.Context) (Config, string) {
	n.load(ctx)
	n.mu.Lock()
	defer n.mu.Unlock()
	c := n.tg
	c.ChatIDs = slices.Clone(c.ChatIDs)
	return c, Mask(n.tgToken)
}

// ZaloConfig returns the Zalo config and its token in masked form.
func (n *Notifier) ZaloConfig(ctx context.Context) (Config, string) {
	n.load(ctx)
	n.mu.Lock()
	defer n.mu.Unlock()
	c := n.zl
	c.ChatIDs = slices.Clone(c.ChatIDs)
	return c, Mask(n.zlToken)
}

// WebhookConfig returns the webhook config, its address in masked form and
// whether a signing secret is saved.
func (n *Notifier) WebhookConfig(ctx context.Context) (WebhookConfig, string, bool) {
	n.load(ctx)
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.wh, MaskURL(n.whURL), n.whSecret != ""
}

// Mask shows a token's bot id and last four characters only.
func Mask(token string) string {
	if token == "" {
		return ""
	}
	id, secret, ok := strings.Cut(token, ":")
	if !ok || len(secret) < 8 {
		return "••••"
	}
	return id + ":••••" + secret[len(secret)-4:]
}

// SetConfig validates and saves the Telegram setup. token nil keeps the
// saved token, "" deletes it, anything else replaces it.
func (n *Notifier) SetConfig(ctx context.Context, c Config, token *string) error {
	return n.setBot(ctx, Telegram, c, token)
}

// SetZaloConfig is SetConfig for the Zalo bot.
func (n *Notifier) SetZaloConfig(ctx context.Context, c Config, token *string) error {
	return n.setBot(ctx, Zalo, c, token)
}

func (n *Notifier) setBot(ctx context.Context, id string, c Config, token *string) error {
	n.load(ctx)
	norm, valid, settingKey, vaultKey := c.Normalize, ValidToken, SettingKey, VaultKey
	if id == Zalo {
		norm, valid, settingKey, vaultKey = c.NormalizeZalo, ValidZaloToken, ZaloSettingKey, ZaloVaultKey
	}
	if err := norm(); err != nil {
		return err
	}
	if token != nil {
		*token = strings.TrimSpace(*token)
		if *token != "" && !valid(*token) {
			return invalidf("bot token")
		}
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := n.putSecret(vaultKey, token); err != nil {
		return err
	}
	if err := n.o.Settings.SetSetting(ctx, settingKey, string(raw)); err != nil {
		return err
	}
	n.mu.Lock()
	if id == Zalo {
		n.zl = c
		if token != nil {
			n.zlToken = *token
		}
	} else {
		n.tg = c
		if token != nil {
			n.tgToken = *token
		}
	}
	n.mu.Unlock()
	return nil
}

// SetWebhookConfig validates and saves the webhook setup. address and
// secret follow the token rule of SetConfig.
func (n *Notifier) SetWebhookConfig(ctx context.Context, c WebhookConfig, address, secret *string) error {
	n.load(ctx)
	if err := c.Normalize(); err != nil {
		return err
	}
	if address != nil {
		*address = strings.TrimSpace(*address)
		if *address != "" && !ValidWebhookURL(*address) {
			return invalidf("webhook address")
		}
	}
	if secret != nil && *secret != "" && (len(*secret) < minSecret || len(*secret) > maxSecret) {
		return invalidf("webhook secret")
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := n.putSecret(WebhookURLKey, address); err != nil {
		return err
	}
	if err := n.putSecret(WebhookSecretKey, secret); err != nil {
		return err
	}
	if err := n.o.Settings.SetSetting(ctx, WebhookSettingKey, string(raw)); err != nil {
		return err
	}
	n.mu.Lock()
	n.wh = c
	if address != nil {
		n.whURL = *address
	}
	if secret != nil {
		n.whSecret = *secret
	}
	n.mu.Unlock()
	return nil
}

// Ready lists the providers that are on and set up enough to send.
func (n *Notifier) Ready(ctx context.Context) []string {
	n.load(ctx)
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.readyLocked()
}

func (n *Notifier) readyLocked() []string {
	out := []string{}
	if n.tg.Enabled && n.tgToken != "" && len(n.tg.ChatIDs) > 0 {
		out = append(out, Telegram)
	}
	if n.zl.Enabled && n.zlToken != "" && len(n.zl.ChatIDs) > 0 {
		out = append(out, Zalo)
	}
	if n.wh.Enabled && n.whURL != "" {
		out = append(out, WebhookID)
	}
	return out
}

func (n *Notifier) quietLocked(id string, t time.Time) bool {
	switch id {
	case Telegram:
		return inQuiet(n.tg.QuietStart, n.tg.QuietEnd, t)
	case Zalo:
		return inQuiet(n.zl.QuietStart, n.zl.QuietEnd, t)
	case WebhookID:
		return inQuiet(n.wh.QuietStart, n.wh.QuietEnd, t)
	}
	return false
}

// Test sends a Telegram test message (TestProvider with Telegram).
func (n *Notifier) Test(ctx context.Context) (int, error) { return n.TestProvider(ctx, Telegram) }

// TestProvider sends a test message through provider id now and returns
// how many chats (or webhook calls) got it and the first error
// (ErrBadToken, ErrChatNotFound, ErrNetwork, *RateLimitError, ...). It
// works while the provider is switched off, so the user can check first.
func (n *Notifier) TestProvider(ctx context.Context, id string) (int, error) {
	n.load(ctx)
	text := testText(n.language(ctx))
	n.mu.Lock()
	tgToken, tgChats := n.tgToken, slices.Clone(n.tg.ChatIDs)
	zlToken, zlChats := n.zlToken, slices.Clone(n.zl.ChatIDs)
	whURL, whSecret := n.whURL, n.whSecret
	n.mu.Unlock()
	switch id {
	case Telegram, Zalo:
		bot, token, chats := &n.bot, tgToken, tgChats
		if id == Zalo {
			bot, token, chats = &n.zalo, zlToken, zlChats
		}
		if token == "" {
			return 0, ErrNoToken
		}
		if len(chats) == 0 {
			return 0, ErrNoChats
		}
		sent := 0
		for _, chat := range chats {
			if err := bot.SendMessage(ctx, token, chat, text); err != nil {
				return sent, err
			}
			sent++
		}
		return sent, nil
	case WebhookID:
		if whURL == "" {
			return 0, ErrNoURL
		}
		if err := n.hook.Post(ctx, whURL, whSecret, WebhookPayload{Type: "vnvr.test", Version: 1, Text: text}); err != nil {
			return 0, err
		}
		return 1, nil
	}
	return 0, ErrUnknownProvider
}

// SetRules replaces the alert rules (the app loads them at start and after
// every change).
func (n *Notifier) SetRules(list []alerts.Stored) {
	s := alerts.NewSet(list)
	n.mu.Lock()
	n.rules = s
	n.mu.Unlock()
}

// Recent returns up to limit checks, newest first.
func (n *Notifier) Recent(limit int) []Check {
	n.mu.Lock()
	defer n.mu.Unlock()
	if limit <= 0 || limit > len(n.recent) {
		limit = len(n.recent)
	}
	out := make([]Check, 0, limit)
	for i := len(n.recent) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, n.recent[i])
	}
	return out
}

// Observe is called for every stored event and every later state of it
// (picture added, ended). It decides at the first sighting whether to alert.
func (n *Notifier) Observe(e model.Event) {
	if e.ID <= 0 {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return
	}
	if p, ok := n.waiting[e.ID]; ok {
		if e.Snapshot {
			p.timer.Stop()
			delete(n.waiting, e.ID)
			n.enqueue(job{event: e, photo: true, to: p.to})
		}
		return
	}
	now := n.o.Now()
	if _, ok := n.seen[e.ID]; ok {
		return
	}
	n.seen[e.ID] = now
	if len(n.seen) > 2048 {
		for id, t := range n.seen {
			if now.Sub(t) > 10*time.Minute {
				delete(n.seen, id)
			}
		}
	}
	res, to := n.check(e, now)
	n.record(e, now, res)
	if res != alerts.Sent {
		return
	}
	if e.Snapshot || n.o.Picture == nil || n.o.PictureWait < 0 {
		n.enqueue(job{event: e, photo: e.Snapshot && n.o.Picture != nil, to: to})
		return
	}
	p := &pending{event: e, to: to}
	p.timer = time.AfterFunc(n.o.PictureWait, func() {
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.waiting[e.ID] == p {
			delete(n.waiting, e.ID)
			n.enqueue(job{event: p.event, to: p.to})
		}
	})
	n.waiting[e.ID] = p
}

// check runs the rule checks and returns the result and, on alerts.Sent,
// the providers to send to; the cooldown of the channel's scope starts.
// n.mu is held.
func (n *Notifier) check(e model.Event, now time.Time) (string, []string) {
	res, to := n.checkRule(e, now)
	if res == alerts.Sent || n.o.Live == nil || !n.o.Live(e) {
		return res, to
	}
	key := fmt.Sprintf("live:%s:%d:%s", e.DeviceID, e.Channel, e.Kind)
	if t, ok := n.last[key]; ok && now.Sub(t) < LiveCooldown {
		return alerts.Cooldown, nil
	}
	ready := n.readyLocked()
	if len(ready) == 0 {
		return alerts.NoProvider, nil
	}
	lt := now.In(n.o.Location)
	to = slices.DeleteFunc(ready, func(id string) bool { return n.quietLocked(id, lt) })
	if len(to) == 0 {
		return alerts.Quiet, nil
	}
	n.last[key] = now
	return alerts.Sent, to
}

// checkRule is check for the camera's alert rule alone.
func (n *Notifier) checkRule(e model.Event, now time.Time) (string, []string) {
	scope := alerts.ScopeOf(e)
	p, ok := n.rules.For(e.DeviceID, e.Channel, scope)
	if !ok {
		return alerts.NoRule, nil
	}
	if why := alerts.Match(p, e, now, n.o.Location); why != "" {
		return why, nil
	}
	key := fmt.Sprintf("%s:%d:%s", e.DeviceID, e.Channel, scope)
	viol := e.Kind == model.EventViolation
	if t, ok := n.last[key]; !viol && ok && now.Sub(t) < time.Duration(p.CooldownSec)*time.Second {
		return alerts.Cooldown, nil
	}
	ready := n.readyLocked()
	if len(ready) == 0 {
		return alerts.NoProvider, nil
	}
	lt := now.In(n.o.Location)
	to := slices.DeleteFunc(ready, func(id string) bool { return n.quietLocked(id, lt) })
	if len(to) == 0 {
		return alerts.Quiet, nil
	}
	if viol {
		if !n.spend(e, p.Budget(), now) {
			return alerts.Budget, nil
		}
		return alerts.Sent, to
	}
	n.last[key] = now
	return alerts.Sent, to
}

// record keeps a check for alerts.recent. n.mu is held.
func (n *Notifier) record(e model.Event, now time.Time, res string) {
	src := "device"
	if e.Source == model.SourceAI {
		src = "ai"
	}
	n.recent = append(n.recent, Check{EventID: e.ID, At: now, DeviceID: e.DeviceID, Channel: e.Channel, Kind: e.Kind, Source: src, Result: res})
	if len(n.recent) > recentSize {
		n.recent = slices.Delete(n.recent, 0, len(n.recent)-recentSize)
	}
}

// inQuiet reports whether t's clock time is in [start, end); the range may
// wrap past midnight.
func inQuiet(start, end string, t time.Time) bool {
	if start == "" || end == "" || start == end {
		return false
	}
	cur := t.Format("15:04")
	if start < end {
		return cur >= start && cur < end
	}
	return cur >= start || cur < end
}

// enqueue never blocks. n.mu is held.
func (n *Notifier) enqueue(j job) {
	select {
	case n.queue <- j:
	default:
		n.dropped++
		if n.dropped == 1 || n.dropped%50 == 0 {
			n.log.Warn("notify: queue full, alert dropped", "dropped", n.dropped)
		}
	}
}

func (n *Notifier) run() {
	defer close(n.done)
	for {
		select {
		case <-n.ctx.Done():
			return
		case j := <-n.queue:
			n.send(j)
		}
	}
}

func (n *Notifier) send(j job) {
	ctx := n.ctx
	n.mu.Lock()
	tgToken, tgChats := n.tgToken, slices.Clone(n.tg.ChatIDs)
	zlToken, zlChats := n.zlToken, slices.Clone(n.zl.ChatIDs)
	whURL, whSecret := n.whURL, n.whSecret
	n.mu.Unlock()
	lang := n.language(ctx)
	if j.scan != nil {
		n.sendScan(ctx, j, lang, tgToken, tgChats, zlToken, zlChats, whURL, whSecret)
		return
	}
	if j.vehicle != nil {
		n.sendVehicle(ctx, j, lang, tgToken, tgChats, zlToken, zlChats, whURL, whSecret)
		return
	}
	if j.person != nil {
		n.sendPerson(ctx, j, lang, tgToken, tgChats, zlToken, zlChats, whURL, whSecret)
		return
	}
	deviceName, camera := n.describe(ctx, j.event, lang)
	text := eventText(lang, j.event, camera, deviceName, j.held)
	var img []byte
	if j.photo && j.held == 0 && n.o.Picture != nil {
		if b, err := n.o.Picture(j.event.ID); err == nil && len(b) > 0 {
			img = b
		}
	}
	for _, id := range j.to {
		switch id {
		case Telegram:
			for _, chat := range tgChats {
				n.deliver(ctx, "Telegram", n.botSend(ctx, &n.bot, tgToken, chat, text, img))
			}
		case Zalo:
			for _, chat := range zlChats {
				n.deliver(ctx, "Zalo", n.botSend(ctx, &n.zalo, zlToken, chat, text, img))
			}
		case WebhookID:
			if whURL == "" {
				continue
			}
			src := "device"
			if j.event.Source == model.SourceAI {
				src = "ai"
			}
			p := WebhookPayload{Type: "vnvr.alert", Version: 1, Text: text, Event: &WebhookEvent{
				ID: j.event.ID, Kind: j.event.Kind, Source: src, DeviceID: j.event.DeviceID,
				DeviceName: deviceName, Channel: j.event.Channel, Camera: camera, Start: j.event.Start.UTC(),
				Raw: j.event.Raw, Held: j.held,
			}}
			if img != nil {
				p.Picture = base64.StdEncoding.EncodeToString(img)
			}
			n.deliver(ctx, "Webhook", func() error { return n.hook.Post(ctx, whURL, whSecret, p) })
		}
		if ctx.Err() != nil {
			return
		}
	}
}

func (n *Notifier) sendPerson(ctx context.Context, j job, lang, tgToken string, tgChats []string, zlToken string, zlChats []string, whURL, whSecret string) {
	p := j.person
	deviceName, camera := n.describe(ctx, model.Event{DeviceID: p.DeviceID, Channel: p.Channel}, lang)
	text := personText(lang, *p, camera)
	for _, id := range j.to {
		switch id {
		case Telegram:
			for _, chat := range tgChats {
				n.deliver(ctx, "Telegram", n.botSend(ctx, &n.bot, tgToken, chat, text, p.Picture))
			}
		case Zalo:
			for _, chat := range zlChats {
				n.deliver(ctx, "Zalo", n.botSend(ctx, &n.zalo, zlToken, chat, text, p.Picture))
			}
		case WebhookID:
			if whURL == "" {
				continue
			}
			w := WebhookPayload{Type: "vnvr.person", Version: 1, Text: text, Person: &WebhookPerson{ID: p.PersonID, Name: p.Name,
				DeviceID: p.DeviceID, DeviceName: deviceName, Channel: p.Channel, Camera: camera, At: p.At.UTC(), Test: p.Test}}
			if p.Picture != nil {
				w.Picture = base64.StdEncoding.EncodeToString(p.Picture)
			}
			n.deliver(ctx, "Webhook", func() error { return n.hook.Post(ctx, whURL, whSecret, w) })
		}
		if ctx.Err() != nil {
			return
		}
	}
}

func (n *Notifier) sendScan(ctx context.Context, j job, lang, tgToken string, tgChats []string, zlToken string, zlChats []string, whURL, whSecret string) {
	text := scanText(lang, *j.scan)
	for _, id := range j.to {
		switch id {
		case Telegram:
			for _, chat := range tgChats {
				n.deliver(ctx, "Telegram", n.botSend(ctx, &n.bot, tgToken, chat, text, nil))
			}
		case Zalo:
			for _, chat := range zlChats {
				n.deliver(ctx, "Zalo", n.botSend(ctx, &n.zalo, zlToken, chat, text, nil))
			}
		case WebhookID:
			if whURL == "" {
				continue
			}
			sum := j.scan
			p := WebhookPayload{Type: "vnvr.scan", Version: 1, Text: text, Scan: &WebhookScan{
				JobID: sum.JobID, Failed: sum.Failed, Found: sum.Found, Cameras: sum.Cameras,
				From: sum.From.UTC(), To: sum.To.UTC(),
			}}
			n.deliver(ctx, "Webhook", func() error { return n.hook.Post(ctx, whURL, whSecret, p) })
		}
		if ctx.Err() != nil {
			return
		}
	}
}

// botSend sends a photo with its caption, or the text alone when there is
// no picture or the API refuses it (Telegram 400, Zalo 424).
func (n *Notifier) botSend(ctx context.Context, bot *Bot, token, chat, text string, img []byte) func() error {
	return func() error {
		if img != nil {
			err := bot.SendPhoto(ctx, token, chat, text, img)
			var ae *APIError
			if !errors.As(err, &ae) || (ae.Status != http.StatusBadRequest && ae.Status != http.StatusFailedDependency) {
				return err
			}
			img = nil
		}
		return bot.SendMessage(ctx, token, chat, text)
	}
}

// deliver runs one send, retrying network errors and 5xx with backoff and
// waiting out 429s.
func (n *Notifier) deliver(ctx context.Context, name string, try func() error) {
	attempts, waits := 0, 0
	for {
		err := try()
		if err == nil {
			return
		}
		var rl *RateLimitError
		var wait time.Duration
		switch {
		case errors.As(err, &rl) && waits < 5:
			waits++
			wait = min(rl.RetryAfter, n.o.MaxRetryAfter)
		case retryable(err) && attempts+1 < n.o.MaxAttempts:
			wait = n.o.RetryBase << attempts
			attempts++
		default:
			n.log.Warn("notify: alert not sent", "provider", name, "err", err.Error())
			return
		}
		n.log.Debug("notify: retrying alert", "provider", name, "err", err.Error(), "in", wait)
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

func (n *Notifier) language(ctx context.Context) string {
	if n.o.Settings == nil {
		return "en"
	}
	if s, err := n.o.Settings.GetSetting(ctx, "ui.language"); err == nil && strings.HasPrefix(strings.ToLower(s), "vi") {
		return "vi"
	}
	return "en"
}

// describe returns the device's and the camera's names for an alert.
func (n *Notifier) describe(ctx context.Context, e model.Event, lang string) (deviceName, camera string) {
	deviceName = e.DeviceID
	if n.o.Devices != nil {
		if d, err := n.o.Devices.GetDevice(ctx, e.DeviceID); err == nil && d != nil {
			if d.Name != "" {
				deviceName = d.Name
			}
			for _, ch := range d.Channels {
				if ch.Index == e.Channel {
					camera = ch.Name
				}
			}
		}
	}
	if camera == "" && e.Channel > 0 {
		camera = fmt.Sprintf(words[lang]["channel"], e.Channel)
	}
	return deviceName, camera
}

var words = map[string]map[string]string{
	"en": {
		"channel": "Channel %d", "camera": "Camera", "device": "Device", "time": "Time",
		"timefmt":     "2006-01-02 15:04:05",
		"test":        "✅ VNVR test message: alerts will arrive in this chat.",
		"person.seen": "%s was seen", "person.test": "✅ Test message from VNVR:",
		"vehicle.in": "Vehicle %s came in", "vehicle.out": "Vehicle %s went out", "vehicle.overstay": "Vehicle %s has stayed too long",
		"vehicle.unreadable": "(plate unreadable)", "vehicle.unknown": "Not on the vehicle list", "vehicle.name": "Vehicle name", "gate": "Gate",
		"scan.done": "🔎 AI search finished", "scan.failed": "⚠️ AI search could not analyse the recordings",
		"scan.found": "Found: %d", "scan.cameras": "Cameras: %d", "scan.range": "Recordings: %s – %s",
		string(model.EventMotion): "Motion", string(model.EventLine): "Line crossing",
		string(model.EventIntrusion): "Intrusion", string(model.EventVideoLoss): "Video loss",
		string(model.EventTamper): "Tampering", string(model.EventPerson): "Person",
		string(model.EventVehicle): "Vehicle", string(model.EventOther): "Other",
	},
	"vi": {
		"channel": "Kênh %d", "camera": "Camera", "device": "Thiết bị", "time": "Thời gian",
		"timefmt":     "15:04:05 02/01/2006",
		"test":        "✅ Tin nhắn thử của VNVR: cảnh báo sẽ được gửi tới cuộc trò chuyện này.",
		"person.seen": "Đã thấy %s", "person.test": "✅ Tin nhắn thử của VNVR:",
		"vehicle.in": "Xe %s vào", "vehicle.out": "Xe %s ra", "vehicle.overstay": "Xe %s ở quá lâu",
		"vehicle.unreadable": "(không đọc được biển số)", "vehicle.unknown": "Xe ngoài danh sách", "vehicle.name": "Tên xe", "gate": "Cổng",
		"scan.done": "🔎 Đã tìm bằng AI xong", "scan.failed": "⚠️ Tìm bằng AI không phân tích được bản ghi",
		"scan.found": "Tìm thấy: %d", "scan.cameras": "Camera: %d", "scan.range": "Bản ghi: %s – %s",
		string(model.EventMotion): "Chuyển động", string(model.EventLine): "Vượt hàng rào ảo",
		string(model.EventIntrusion): "Xâm nhập", string(model.EventVideoLoss): "Mất video",
		string(model.EventTamper): "Che/xoay camera", string(model.EventPerson): "Người",
		string(model.EventVehicle): "Xe", string(model.EventOther): "Khác",
	},
}

func testText(lang string) string { return words[lang]["test"] }

func personText(lang string, p PersonSeen, camera string) string {
	w := words[lang]
	s := "👤 " + fmt.Sprintf(w["person.seen"], p.Name) + "\n"
	if camera != "" {
		s += w["camera"] + ": " + camera + "\n"
	}
	s += w["time"] + ": " + p.At.Local().Format(w["timefmt"])
	if p.Test {
		s = w["person.test"] + "\n" + s
	}
	return s
}

func scanText(lang string, s ScanSummary) string {
	w := words[lang]
	head := w["scan.done"]
	if s.Failed {
		head = w["scan.failed"]
	}
	lines := []string{head}
	if !s.Failed {
		lines = append(lines, fmt.Sprintf(w["scan.found"], s.Found))
	}
	lines = append(lines, fmt.Sprintf(w["scan.cameras"], s.Cameras),
		fmt.Sprintf(w["scan.range"], s.From.Local().Format(w["timefmt"]), s.To.Local().Format(w["timefmt"])))
	return strings.Join(lines, "\n")
}

func alertText(lang string, kind model.EventKind, camera, device string, at time.Time) string {
	w := words[lang]
	label := w[string(kind)]
	if label == "" {
		label = w[string(model.EventOther)]
	}
	var b strings.Builder
	b.WriteString("🔔 " + label + "\n")
	if camera != "" {
		b.WriteString(w["camera"] + ": " + camera + "\n")
	}
	b.WriteString(w["device"] + ": " + device + "\n")
	b.WriteString(w["time"] + ": " + at.Format(w["timefmt"]))
	return b.String()
}
