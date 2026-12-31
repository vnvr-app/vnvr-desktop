// Package notify sends alerts outside VNVR when events happen, through the
// notification providers the user sets up: Telegram (a bot made with
// BotFather), Zalo (a bot made on the Zalo Bot Platform) and a webhook.
// Which events alert is not decided here but by the alert rules of each
// camera (package alerts).
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultBotAPI is the Telegram Bot API base URL.
const DefaultBotAPI = "https://api.telegram.org"

var (
	// ErrBadToken: Telegram does not know this bot token.
	ErrBadToken = errors.New("notify: bot token not accepted")
	// ErrChatNotFound: the chat does not exist, or the bot may not post there
	// (the user never started the bot, or it is not a member of the group).
	ErrChatNotFound = errors.New("notify: chat not found or the bot cannot post there")
	// ErrWebhookSet: the bot sends its messages to a webhook, so VNVR
	// cannot read them (getUpdates) until it is removed.
	ErrWebhookSet = errors.New("notify: the bot is attached to a webhook")
	// ErrNetwork: the provider could not be reached.
	ErrNetwork = errors.New("notify: cannot reach the provider")
)

// RateLimitError is a provider's 429: wait RetryAfter before the next call.
type RateLimitError struct{ RetryAfter time.Duration }

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("notify: too many requests, retry after %s", e.RetryAfter)
}

// APIError is any other refusal from a provider.
type APIError struct {
	Status      int
	Description string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("notify: %d %s", e.Status, e.Description)
}

// retryable reports whether sending again later may succeed.
func retryable(err error) bool {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Status >= 500
	}
	return errors.Is(err, ErrNetwork)
}

// Bot calls a Telegram-style Bot API (Telegram, and Zalo's which copies
// it). The token is part of every URL, so no error this type returns
// quotes a URL.
type Bot struct {
	BaseURL string // DefaultBotAPI when empty
	HTTP    *http.Client
	// JSON sends sendMessage as a JSON body (Zalo) instead of a form.
	JSON bool
}

func (b *Bot) client() *http.Client {
	if b.HTTP != nil {
		return b.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// Button is one inline keyboard button shown below a Telegram message.
type Button struct {
	Text string `json:"text"`
	Data string `json:"callback_data"`
}

// SendMessage posts text to chatID.
func (b *Bot) SendMessage(ctx context.Context, token, chatID, text string) error {
	return b.SendMessageMarkup(ctx, token, chatID, text, nil)
}

// SendMessageMarkup posts text with optional inline keyboard rows to chatID.
func (b *Bot) SendMessageMarkup(ctx context.Context, token, chatID, text string, rows [][]Button) error {
	if b.JSON {
		body, _ := json.Marshal(map[string]string{"chat_id": chatID, "text": text})
		return b.call(ctx, token, "sendMessage", "application/json", bytes.NewReader(body))
	}
	form := url.Values{"chat_id": {chatID}, "text": {text}, "disable_web_page_preview": {"true"}}
	if len(rows) > 0 {
		rm, _ := json.Marshal(map[string]any{"inline_keyboard": rows})
		form.Set("reply_markup", string(rm))
	}
	return b.call(ctx, token, "sendMessage", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
}

// SendPhoto posts a JPEG with a caption to chatID.
func (b *Bot) SendPhoto(ctx context.Context, token, chatID, caption string, jpeg []byte) error {
	return b.SendPhotoMarkup(ctx, token, chatID, caption, jpeg, nil)
}

// SendPhotoMarkup posts a JPEG with caption and optional inline keyboard rows.
func (b *Bot) SendPhotoMarkup(ctx context.Context, token, chatID, caption string, jpeg []byte, rows [][]Button) error {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("chat_id", chatID)
	_ = w.WriteField("caption", caption)
	if len(rows) > 0 {
		rm, _ := json.Marshal(map[string]any{"inline_keyboard": rows})
		_ = w.WriteField("reply_markup", string(rm))
	}
	fw, err := w.CreateFormFile("photo", "event.jpg")
	if err != nil {
		return err
	}
	if _, err := fw.Write(jpeg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return b.call(ctx, token, "sendPhoto", w.FormDataContentType(), &body)
}

// AnswerCallback acknowledges a Telegram inline button press.
func (b *Bot) AnswerCallback(ctx context.Context, token, callbackID, text string) error {
	if callbackID == "" {
		return nil
	}
	payload := map[string]string{"callback_query_id": callbackID}
	if text != "" {
		payload["text"] = text
	}
	body, _ := json.Marshal(payload)
	return b.call(ctx, token, "answerCallbackQuery", "application/json", bytes.NewReader(body))
}

type apiResponse struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	ErrorCode   int             `json:"error_code"`
	Description string          `json:"description"`
	Parameters  struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

func (b *Bot) call(ctx context.Context, token, method, contentType string, body io.Reader) error {
	_, err := b.callResult(ctx, token, method, contentType, body)
	return err
}

// callResult is call that also returns the "result" of a successful answer.
func (b *Bot) callResult(ctx context.Context, token, method, contentType string, body io.Reader) (json.RawMessage, error) {
	base := b.BaseURL
	if base == "" {
		base = DefaultBotAPI
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/bot"+token+"/"+method, body)
	if err != nil {
		return nil, errors.New("notify: cannot build the request") // the URL holds the token
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := b.client().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%w: %v", ErrNetwork, ctx.Err())
		}
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // drop the URL, it holds the token
		}
		return nil, fmt.Errorf("%w: %v", ErrNetwork, err)
	}
	defer resp.Body.Close()
	var r apiResponse
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	_ = json.Unmarshal(raw, &r)
	if resp.StatusCode == http.StatusOK && r.OK {
		return r.Result, nil
	}
	// Zalo may answer 200 with ok false and the real code in error_code.
	status := resp.StatusCode
	if status == http.StatusOK && r.ErrorCode >= 400 {
		status = r.ErrorCode
	}
	desc := r.Description
	if desc == "" {
		desc = http.StatusText(status)
	}
	desc = strings.ReplaceAll(desc, token, "***")
	switch {
	case status == http.StatusTooManyRequests:
		after := time.Duration(r.Parameters.RetryAfter) * time.Second
		if after <= 0 {
			if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
				after = time.Duration(s) * time.Second
			} else {
				after = 5 * time.Second
			}
		}
		return nil, &RateLimitError{RetryAfter: after}
	case status == http.StatusUnauthorized, status == http.StatusNotFound:
		// 404 is what Telegram answers for a token of the wrong shape.
		return nil, ErrBadToken
	case status == http.StatusForbidden,
		status == http.StatusBadRequest && strings.Contains(strings.ToLower(desc), "chat not found"):
		return nil, fmt.Errorf("%w (%s)", ErrChatNotFound, desc)
	case status == http.StatusConflict || strings.Contains(strings.ToLower(desc), "webhook"):
		// getUpdates while a webhook is set (Telegram: 409).
		return nil, fmt.Errorf("%w (%s)", ErrWebhookSet, desc)
	}
	return nil, &APIError{Status: status, Description: desc}
}

// flexID reads an id that is a JSON number (Telegram) or string (Zalo).
type flexID string

func (f *flexID) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*f = flexID(s)
		return nil
	}
	var n json.Number
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(&n); err != nil {
		return err
	}
	*f = flexID(n.String())
	return nil
}

// BotInfo is who a token belongs to (getMe).
type BotInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// GetMe checks token and returns the bot's id and name.
func (b *Bot) GetMe(ctx context.Context, token string) (BotInfo, error) {
	raw, err := b.callResult(ctx, token, "getMe", "application/json", strings.NewReader("{}"))
	if err != nil {
		return BotInfo{}, err
	}
	var r struct {
		ID          flexID `json:"id"`
		Username    string `json:"username"`     // Telegram
		FirstName   string `json:"first_name"`   // Telegram
		AccountName string `json:"account_name"` // Zalo
		DisplayName string `json:"display_name"` // Zalo (when given)
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return BotInfo{}, &APIError{Status: http.StatusOK, Description: "unreadable getMe answer"}
	}
	info := BotInfo{ID: string(r.ID)}
	for _, n := range []string{r.DisplayName, r.FirstName, r.AccountName, r.Username} {
		if n != "" {
			info.Name = n
			break
		}
	}
	if r.Username != "" && r.FirstName != "" {
		info.Name = r.FirstName + " (@" + r.Username + ")"
	}
	return info, nil
}

// Update is one incoming message or inline button callback.
type Update struct {
	ID         int64 // Telegram update_id; 0 for Zalo
	ChatID     string
	ChatName   string
	ChatType   string // "private", "group", "supergroup", "channel", or ""
	Text       string
	SentUnix   int64  // Unix seconds when sent (0 if unknown)
	CallbackID string // non-empty for callback_query button presses
	Data       string // callback_query.data
}

// GetUpdates waits up to timeout for new messages to the bot (long polling).
// Telegram needs offset (the last update id + 1) to move on; Zalo hands
// each message out once.
func (b *Bot) GetUpdates(ctx context.Context, token string, offset int64, timeout time.Duration) ([]Update, error) {
	secs := int(timeout / time.Second)
	var body []byte
	if b.JSON {
		body, _ = json.Marshal(map[string]string{"timeout": strconv.Itoa(secs)})
	} else {
		body, _ = json.Marshal(map[string]any{"timeout": secs, "offset": offset, "allowed_updates": []string{"message", "channel_post", "callback_query"}})
	}
	raw, err := b.callResult(ctx, token, "getUpdates", "application/json", bytes.NewReader(body))
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == http.StatusRequestTimeout {
		return nil, nil // Zalo: nothing arrived while waiting
	}
	if err != nil {
		return nil, err
	}
	return parseUpdates(raw), nil
}

type rawChat struct {
	ID        flexID `json:"id"`
	Type      string `json:"type"`
	Title     string `json:"title"`
	FirstName string `json:"first_name"`
	Username  string `json:"username"`
}

type rawMessage struct {
	Chat rawChat `json:"chat"`
	From struct {
		DisplayName string `json:"display_name"`
		FirstName   string `json:"first_name"`
		Username    string `json:"username"`
	} `json:"from"`
	Date int64  `json:"date"`
	Text string `json:"text"`
}

type rawCallback struct {
	ID   string `json:"id"`
	From struct {
		FirstName string `json:"first_name"`
		Username  string `json:"username"`
	} `json:"from"`
	Message *rawMessage `json:"message"`
	Data    string      `json:"data"`
}

type rawUpdate struct {
	UpdateID      int64        `json:"update_id"`
	Message       *rawMessage  `json:"message"`
	ChannelPost   *rawMessage  `json:"channel_post"`
	CallbackQuery *rawCallback `json:"callback_query"`
}

// parseUpdates reads Telegram's array of updates or Zalo's single update.
func parseUpdates(raw json.RawMessage) []Update {
	var list []rawUpdate
	t := bytes.TrimSpace(raw)
	if len(t) > 0 && t[0] == '[' {
		_ = json.Unmarshal(t, &list)
	} else {
		var one rawUpdate
		if json.Unmarshal(t, &one) == nil {
			list = []rawUpdate{one}
		}
	}
	out := []Update{}
	for _, u := range list {
		if cb := u.CallbackQuery; cb != nil && cb.Message != nil && cb.Message.Chat.ID != "" {
			name := cb.From.FirstName
			for _, n := range []string{cb.From.Username, cb.Message.Chat.FirstName, cb.Message.Chat.Username} {
				if name == "" {
					name = n
				}
			}
			out = append(out, Update{
				ID:         u.UpdateID,
				ChatID:     string(cb.Message.Chat.ID),
				ChatName:   name,
				ChatType:   cb.Message.Chat.Type,
				CallbackID: cb.ID,
				Data:       cb.Data,
			})
			continue
		}
		m := u.Message
		if m == nil {
			m = u.ChannelPost
		}
		if m == nil || m.Chat.ID == "" {
			continue
		}
		name := m.Chat.Title
		for _, n := range []string{m.Chat.FirstName, m.From.DisplayName, m.From.FirstName, m.Chat.Username} {
			if name == "" {
				name = n
			}
		}
		out = append(out, Update{ID: u.UpdateID, ChatID: string(m.Chat.ID), ChatName: name, ChatType: m.Chat.Type, Text: m.Text, SentUnix: m.Date})
	}
	return out
}

// DeleteWebhook detaches the bot from its webhook so getUpdates works.
func (b *Bot) DeleteWebhook(ctx context.Context, token string) error {
	return b.call(ctx, token, "deleteWebhook", "application/json", strings.NewReader("{}"))
}
