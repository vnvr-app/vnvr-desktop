package fakes

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"
)

// TelegramMessage is one message the fake Bot API accepted.
type TelegramMessage struct {
	Method string // "sendMessage", "sendPhoto", or "answerCallbackQuery"
	ChatID string
	Text   string // text, caption, or callback toast
	Photo  []byte
	Markup string // reply_markup JSON when sent
}

// TelegramFailure is a canned answer for the next call.
type TelegramFailure struct {
	Status      int
	Description string
	RetryAfter  int  // seconds, for 429
	Drop        bool // close the connection instead of answering
}

// TelegramAPI is a fake Telegram Bot API on an httptest server. It accepts
// Token and the chats in Chats, and records every accepted message.
type TelegramAPI struct {
	Token string
	Chats []string
	// Delay is added before every answer (set before the first call).
	Delay time.Duration

	srv *httptest.Server

	// Zalo answers getMe and getUpdates the Zalo way: string ids, one
	// update object at a time instead of an array.
	Zalo bool
	// Webhook makes getUpdates fail until deleteWebhook is called; set it
	// with SetWebhook once the server runs.
	Webhook bool

	mu       sync.Mutex
	msgs     []TelegramMessage
	failures []TelegramFailure
	calls    int
	updates  []fakeUpdate
	nextUpd  int64
}

type fakeUpdate struct {
	id               int64
	chat, name, text string
	callbackID, data string
}

// SetWebhook attaches or detaches a webhook (getUpdates then fails).
func (f *TelegramAPI) SetWebhook(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Webhook = on
}

// Push queues a message a user sent to the bot, for getUpdates.
func (f *TelegramAPI) Push(chatID, chatName, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextUpd++
	f.updates = append(f.updates, fakeUpdate{id: f.nextUpd, chat: chatID, name: chatName, text: text})
}

// PushCallback queues a Telegram inline button callback_query update.
func (f *TelegramAPI) PushCallback(chatID, chatName, callbackID, data string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextUpd++
	f.updates = append(f.updates, fakeUpdate{id: f.nextUpd, chat: chatID, name: chatName, callbackID: callbackID, data: data})
}

func writeResult(w http.ResponseWriter, result any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
}

// botMethod answers getMe, getUpdates and deleteWebhook; false for others.
func (f *TelegramAPI) botMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	switch method {
	case "getMe":
		if f.Zalo {
			writeResult(w, map[string]any{"id": "1459232241454765289", "account_name": "bot.VNVRtest", "display_name": "Bot VNVR Test", "account_type": "BASIC"})
		} else {
			writeResult(w, map[string]any{"id": 4242, "is_bot": true, "first_name": "VNVR Test", "username": "vnvr_test_bot"})
		}
		return true
	case "deleteWebhook":
		f.mu.Lock()
		f.Webhook = false
		f.mu.Unlock()
		writeResult(w, true)
		return true
	case "answerCallbackQuery":
		var cb struct {
			Text string `json:"text"`
		}
		_ = json.NewDecoder(r.Body).Decode(&cb)
		f.mu.Lock()
		f.msgs = append(f.msgs, TelegramMessage{Method: "answerCallbackQuery", Text: cb.Text})
		f.mu.Unlock()
		writeResult(w, true)
		return true
	case "getUpdates":
	default:
		return false
	}
	var p struct {
		Offset  int64 `json:"offset"`
		Timeout any   `json:"timeout"`
	}
	_ = json.NewDecoder(r.Body).Decode(&p)
	secs := 0.0
	switch v := p.Timeout.(type) {
	case float64:
		secs = v
	case string:
		_, _ = fmt.Sscan(v, &secs)
	}
	deadline := time.Now().Add(time.Duration(secs * float64(time.Second)))
	for {
		f.mu.Lock()
		if f.Webhook {
			f.mu.Unlock()
			writeTG(w, http.StatusConflict, "Conflict: can't use getUpdates method while webhook is active", 0)
			return true
		}
		var got []fakeUpdate
		if f.Zalo {
			if len(f.updates) > 0 {
				got, f.updates = f.updates[:1], f.updates[1:] // handed out once
			}
		} else {
			for _, u := range f.updates {
				if u.id >= p.Offset {
					got = append(got, u)
				}
			}
		}
		f.mu.Unlock()
		if len(got) > 0 || time.Now().After(deadline) || r.Context().Err() != nil {
			if f.Zalo {
				if len(got) == 0 {
					writeTG(w, http.StatusRequestTimeout, "Request timeout", 0)
					return true
				}
				u := got[0]
				writeResult(w, map[string]any{"event_name": "message.text.received", "message": map[string]any{
					"from": map[string]any{"id": u.chat, "display_name": u.name}, "chat": map[string]any{"id": u.chat, "chat_type": "PRIVATE"}, "text": u.text}})
				return true
			}
			list := []any{}
			for _, u := range got {
				ctype := "private"
				if strings.HasPrefix(u.chat, "-") || strings.HasPrefix(u.chat, "@") {
					ctype = "supergroup"
				}
				if u.callbackID != "" {
					list = append(list, map[string]any{"update_id": u.id, "callback_query": map[string]any{
						"id": u.callbackID, "from": map[string]any{"first_name": u.name},
						"message": map[string]any{"chat": map[string]any{"id": json.Number(u.chat), "type": ctype, "first_name": u.name}},
						"data":    u.data,
					}})
				} else {
					list = append(list, map[string]any{"update_id": u.id, "message": map[string]any{
						"chat": map[string]any{"id": json.Number(u.chat), "type": ctype, "first_name": u.name}, "text": u.text}})
				}
			}
			writeResult(w, list)
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// NewTelegramAPI starts the fake; Close it when done.
func NewTelegramAPI(token string, chats ...string) *TelegramAPI {
	f := &TelegramAPI{Token: token, Chats: chats}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
}

func (f *TelegramAPI) URL() string { return f.srv.URL }
func (f *TelegramAPI) Close()      { f.srv.Close() }

// Fail queues answers given, in order, before normal service resumes.
func (f *TelegramAPI) Fail(fs ...TelegramFailure) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failures = append(f.failures, fs...)
}

// Messages returns what was accepted so far.
func (f *TelegramAPI) Messages() []TelegramMessage {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]TelegramMessage(nil), f.msgs...)
}

// Calls counts every request, refused ones included.
func (f *TelegramAPI) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func writeTG(w http.ResponseWriter, status int, desc string, retry int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	body := map[string]any{"ok": status == http.StatusOK}
	if status != http.StatusOK {
		body["error_code"] = status
		body["description"] = desc
	} else {
		body["result"] = map[string]any{"message_id": 1}
	}
	if retry > 0 {
		body["parameters"] = map[string]any{"retry_after": retry}
	}
	_ = json.NewEncoder(w).Encode(body)
}

func (f *TelegramAPI) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.calls++
	var fail *TelegramFailure
	if len(f.failures) > 0 {
		fail = &f.failures[0]
		f.failures = f.failures[1:]
	}
	f.mu.Unlock()
	if f.Delay > 0 {
		time.Sleep(f.Delay)
	}
	if fail != nil {
		if fail.Drop {
			if hj, ok := w.(http.Hijacker); ok {
				if c, _, err := hj.Hijack(); err == nil {
					_ = c.Close()
					return
				}
			}
		}
		writeTG(w, fail.Status, fail.Description, fail.RetryAfter)
		return
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/bot")
	token, method, _ := strings.Cut(rest, "/")
	if !ok || token != f.Token {
		if strings.Contains(token, ":") {
			writeTG(w, http.StatusUnauthorized, "Unauthorized", 0)
		} else {
			writeTG(w, http.StatusNotFound, "Not Found", 0)
		}
		return
	}
	if r.Method == http.MethodPost && f.botMethod(w, r, method) {
		return
	}
	if r.Method != http.MethodPost || (method != "sendMessage" && method != "sendPhoto") {
		writeTG(w, http.StatusNotFound, "Not Found", 0)
		return
	}
	m := TelegramMessage{Method: method}
	if method == "sendPhoto" {
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			writeTG(w, http.StatusBadRequest, "Bad Request: no photo", 0)
			return
		}
		m.ChatID, m.Text, m.Markup = r.FormValue("chat_id"), r.FormValue("caption"), r.FormValue("reply_markup")
		file, _, err := r.FormFile("photo")
		if err != nil {
			writeTG(w, http.StatusBadRequest, "Bad Request: there is no photo in the request", 0)
			return
		}
		m.Photo, _ = io.ReadAll(file)
		file.Close()
	} else if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		// The Zalo Bot API takes JSON bodies; the fake serves both.
		var body struct {
			ChatID string `json:"chat_id"`
			Text   string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeTG(w, http.StatusBadRequest, "Bad Request", 0)
			return
		}
		m.ChatID, m.Text = body.ChatID, body.Text
	} else {
		if err := r.ParseForm(); err != nil {
			writeTG(w, http.StatusBadRequest, "Bad Request", 0)
			return
		}
		m.ChatID, m.Text, m.Markup = r.FormValue("chat_id"), r.FormValue("text"), r.FormValue("reply_markup")
	}
	known := false
	for _, c := range f.Chats {
		known = known || c == m.ChatID
	}
	if !known {
		writeTG(w, http.StatusBadRequest, "Bad Request: chat not found", 0)
		return
	}
	f.mu.Lock()
	f.msgs = append(f.msgs, m)
	f.mu.Unlock()
	writeTG(w, http.StatusOK, "", 0)
}
