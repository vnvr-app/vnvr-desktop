package rpc

// Notification providers: where alerts are
// sent. Which events alert is decided by the alert rules (alerts.*).
const (
	MethodNotifyConfigGet = "notify.config.get"
	MethodNotifyConfigSet = "notify.config.set"
	MethodNotifyTest      = "notify.test"
)

// NotifyChat is a chat an identity may send to. Telegram takes numeric chat ids
// ("-1001234567890") or "@channelname", a Zalo bot its own chat ids, Zalo Chat
// "user:<id>" or "group:<id>".
type NotifyChat struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// NotifyIdentity is an account messages are sent from: a Telegram bot, a Zalo
// bot or a personal Zalo account ("telegram", "zalo", "zalochat"). There may be
// any number of each. Its token or sign-in never comes back: TokenMasked shows
// the bot id and the last characters.
type NotifyIdentity struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Name     string `json:"name"`
	// Enabled: alerts go to its chats. Scenarios may use it either way.
	Enabled bool         `json:"enabled"`
	Chats   []NotifyChat `json:"chats"`
	// QuietStart and QuietEnd ("HH:MM", local time) mute alerts between
	// them; both empty means no quiet hours.
	QuietStart  string `json:"quietStart,omitempty"`
	QuietEnd    string `json:"quietEnd,omitempty"`
	Control     bool   `json:"control,omitempty"`
	MutedUntil  string `json:"mutedUntil,omitempty"`
	Account     string `json:"account,omitempty"` // the bot's or the Zalo account's name
	TokenMasked string `json:"tokenMasked,omitempty"`
	// State: "ok", "chats" (no chat yet), "token" (none saved) or "lost" (the
	// provider no longer takes the token or the sign-in).
	State string `json:"state"`
	// UsedBy names the scenarios that send through it.
	UsedBy []string `json:"usedBy"`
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
	Identities []NotifyIdentity `json:"identities"`
	Webhook    WebhookConfig    `json:"webhook"`
	// Ready lists the ids of the identities, and "webhook", that are on and set
	// up enough to send.
	Ready []string `json:"ready"`
}

// WebhookConfigSet replaces the webhook setup. URL or Secret omitted keeps the
// saved one, "" deletes it, anything else replaces it.
type WebhookConfigSet struct {
	Enabled    bool    `json:"enabled"`
	URL        *string `json:"url,omitempty"`
	Secret     *string `json:"secret,omitempty"`
	QuietStart string  `json:"quietStart,omitempty"`
	QuietEnd   string  `json:"quietEnd,omitempty"`
}

// NotifyConfigSetParams changes the webhook; identities have their own methods.
type NotifyConfigSetParams struct {
	Webhook *WebhookConfigSet `json:"webhook,omitempty"`
}

// NotifyTestParams names the identity to test, or "webhook".
type NotifyTestParams struct {
	ID string `json:"id"`
}

// NotifyTestResult says how many chats (or webhook calls) got the test message.
type NotifyTestResult struct {
	Sent int `json:"sent"`
}

// Identities, checking a bot token, linking a bot's chat with a 6-digit code,
// and signing in to Zalo Chat with a QR code.
const (
	MethodNotifyIdentitySet    = "notify.identity.set"
	MethodNotifyIdentityRemove = "notify.identity.remove"
	MethodNotifyVerify         = "notify.verify"
	MethodNotifyLinkStart      = "notify.link.start"
	MethodNotifyLinkStatus     = "notify.link.status"
	MethodNotifyLinkCancel     = "notify.link.cancel"
	MethodNotifySignInStart    = "notify.signin.start"
	MethodNotifySignInStatus   = "notify.signin.status"
	MethodNotifySignInCancel   = "notify.signin.cancel"
	MethodNotifyThreads        = "notify.threads"
)

// NotifyIdentitySetParams adds a bot (no ID; Provider and Token needed) or
// replaces the name, chats, switch and quiet hours of an identity. Token
// omitted keeps the saved one; one given is checked with the provider first.
type NotifyIdentitySetParams struct {
	ID         string       `json:"id,omitempty"`
	Provider   string       `json:"provider,omitempty"`
	Name       string       `json:"name"`
	Enabled    bool         `json:"enabled"`
	Chats      []NotifyChat `json:"chats"`
	QuietStart string       `json:"quietStart,omitempty"`
	QuietEnd   string       `json:"quietEnd,omitempty"`
	Control    bool         `json:"control,omitempty"`
	Token      *string      `json:"token,omitempty"`
}

// NotifyIdentityRemoveParams: Accept is needed when scenarios use it, which
// can then no longer send there.
type NotifyIdentityRemoveParams struct {
	ID     string `json:"id"`
	Accept bool   `json:"accept,omitempty"`
}

type NotifyIDParams struct {
	ID string `json:"id"`
}

type NotifyVerifyParams struct {
	Provider string `json:"provider"`
	Token    string `json:"token"`
}

// NotifyVerifyResult is the bot the token belongs to.
type NotifyVerifyResult struct {
	BotID   string `json:"botId"`
	BotName string `json:"botName"`
}

// NotifyLinkStartParams starts waiting for a code; RemoveWebhook detaches
// the bot from a webhook first (VNVR cannot read its messages otherwise).
type NotifyLinkStartParams struct {
	ID            string `json:"id"`
	RemoveWebhook bool   `json:"removeWebhook,omitempty"`
}

// NotifyLinkState: state is "" (never started), waiting, linked, failed,
// expired or stopped. Error is set when failed.
type NotifyLinkState struct {
	ID        string `json:"id"`
	State     string `json:"state"`
	Code      string `json:"code,omitempty"`
	ExpiresAt string `json:"expiresAt,omitempty"`
	BotName   string `json:"botName,omitempty"`
	ChatID    string `json:"chatId,omitempty"`
	ChatName  string `json:"chatName,omitempty"`
	Error     *Error `json:"error,omitempty"`
}

// NotifySignInStartParams signs in to Zalo Chat: the identity ID again, or a
// new one, with alerts going to its chats or not. Accept says that the user was
// told of the risk to the account.
type NotifySignInStartParams struct {
	ID      string `json:"id,omitempty"`
	Enabled bool   `json:"enabled"`
	Accept  bool   `json:"accept"`
}

// NotifySignInState: state is "" (never started), starting, qr, scanned (to be
// confirmed on the phone), done, expired, declined, other (another account than
// the identity's), failed or stopped.
type NotifySignInState struct {
	State string `json:"state"`
	QR    []byte `json:"qr,omitempty"` // PNG
	Name  string `json:"name,omitempty"`
	ID    string `json:"id,omitempty"` // the identity, when done
	Error *Error `json:"error,omitempty"`
}

// NotifyThreadsResult lists the friends and groups of a Zalo Chat identity.
type NotifyThreadsResult struct {
	Items []NotifyChat `json:"items"`
}
