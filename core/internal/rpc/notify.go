package rpc

// Notification providers: where alerts are
// sent. Which events alert is decided by the alert rules (alerts.*).
const (
	MethodNotifyConfigGet = "notify.config.get"
	MethodNotifyConfigSet = "notify.config.set"
	MethodNotifyTest      = "notify.test"
)

// TelegramConfig is a chat bot provider (Telegram or Zalo) as the UI sees
// it. The bot token never comes back in full: TokenMasked shows its bot id
// and last characters.
type TelegramConfig struct {
	Enabled     bool   `json:"enabled"`
	HasToken    bool   `json:"hasToken"`
	TokenMasked string `json:"tokenMasked,omitempty"`
	// ChatIDs: Telegram takes numeric chat ids ("-1001234567890") or
	// "@channelname"; Zalo its own chat ids.
	ChatIDs []string `json:"chatIds"`
	// QuietStart and QuietEnd ("HH:MM", local time) mute alerts between
	// them; both empty means no quiet hours.
	QuietStart string `json:"quietStart,omitempty"`
	QuietEnd   string `json:"quietEnd,omitempty"`
}

// WebhookConfig is the webhook provider; the address and the secret never
// come back: URLMasked shows the scheme and host only.
type WebhookConfig struct {
	Enabled    bool   `json:"enabled"`
	HasURL     bool   `json:"hasUrl"`
	URLMasked  string `json:"urlMasked,omitempty"`
	HasSecret  bool   `json:"hasSecret"`
	QuietStart string `json:"quietStart,omitempty"`
	QuietEnd   string `json:"quietEnd,omitempty"`
}

type NotifyConfig struct {
	Telegram TelegramConfig `json:"telegram"`
	Zalo     TelegramConfig `json:"zalo"`
	Webhook  WebhookConfig  `json:"webhook"`
	// Ready lists the providers that are on and set up enough to send.
	Ready []string `json:"ready"`
}

// TelegramConfigSet replaces a chat bot provider's setup. Token omitted
// keeps the saved token, "" deletes it, anything else replaces it.
type TelegramConfigSet struct {
	Enabled    bool     `json:"enabled"`
	Token      *string  `json:"token,omitempty"`
	ChatIDs    []string `json:"chatIds"`
	QuietStart string   `json:"quietStart,omitempty"`
	QuietEnd   string   `json:"quietEnd,omitempty"`
}

// WebhookConfigSet replaces the webhook setup; URL and Secret follow the
// token rule of TelegramConfigSet.
type WebhookConfigSet struct {
	Enabled    bool    `json:"enabled"`
	URL        *string `json:"url,omitempty"`
	Secret     *string `json:"secret,omitempty"`
	QuietStart string  `json:"quietStart,omitempty"`
	QuietEnd   string  `json:"quietEnd,omitempty"`
}

// NotifyConfigSetParams changes the providers it names; the others stay.
type NotifyConfigSetParams struct {
	Telegram *TelegramConfigSet `json:"telegram,omitempty"`
	Zalo     *TelegramConfigSet `json:"zalo,omitempty"`
	Webhook  *WebhookConfigSet  `json:"webhook,omitempty"`
}

// NotifyTestParams names the provider to test; empty means Telegram.
type NotifyTestParams struct {
	Provider string `json:"provider,omitempty"`
}

// NotifyTestResult says how many chats (or webhook calls) got the test message.
type NotifyTestResult struct {
	Sent int `json:"sent"`
}

// Checking a bot token and linking a chat with a 6-digit code (Telegram
// and Zalo).
const (
	MethodNotifyVerify     = "notify.verify"
	MethodNotifyLinkStart  = "notify.link.start"
	MethodNotifyLinkStatus = "notify.link.status"
	MethodNotifyLinkCancel = "notify.link.cancel"
)

// NotifyVerifyParams checks Token, or the saved token when it is empty.
type NotifyVerifyParams struct {
	Provider string  `json:"provider"`
	Token    *string `json:"token,omitempty"`
}

// NotifyVerifyResult is the bot the token belongs to.
type NotifyVerifyResult struct {
	BotID   string `json:"botId"`
	BotName string `json:"botName"`
}

// NotifyLinkStartParams starts waiting for a code; RemoveWebhook detaches
// the bot from a webhook first (VNVR cannot read its messages otherwise).
type NotifyLinkStartParams struct {
	Provider      string  `json:"provider"`
	Token         *string `json:"token,omitempty"`
	RemoveWebhook bool    `json:"removeWebhook,omitempty"`
}

type NotifyProviderParams struct {
	Provider string `json:"provider"`
}

// NotifyLinkState: state is "" (never started), waiting, linked, failed,
// expired or stopped. Error is set when failed.
type NotifyLinkState struct {
	Provider  string `json:"provider"`
	State     string `json:"state"`
	Code      string `json:"code,omitempty"`
	ExpiresAt string `json:"expiresAt,omitempty"`
	BotName   string `json:"botName,omitempty"`
	ChatID    string `json:"chatId,omitempty"`
	ChatName  string `json:"chatName,omitempty"`
	Error     *Error `json:"error,omitempty"`
}
