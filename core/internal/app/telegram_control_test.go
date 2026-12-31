package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/people"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func TestTelegramRemoteControlAndSecurity(t *testing.T) {
	api := fakes.NewTelegramAPI(botToken, "1001", "-100123", "9999")
	defer api.Close()

	var auditMu sync.Mutex
	var audits []string
	e := newEnv(t, func(d *app.Deps) {
		d.TelegramAPI = api.URL()
		d.TelegramPoll = 40 * time.Millisecond
		d.Audit = func(_ context.Context, a rpc.Actor, kind, target string, _ map[string]any) {
			if a.Kind == "telegram" {
				auditMu.Lock()
				audits = append(audits, kind+":"+target)
				auditMu.Unlock()
			}
		}
	})
	if err := e.app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	c := e.connect()
	d := e.addHik(c)
	fe := &fakeEmbedder{e: good(1, 0)}
	e.app.SetPeople(&people.Store{DB: e.store.DB(), Vault: e.vault}, fe)

	var fam people.Person
	if err := call(c, rpc.MethodAIPeopleAdd, rpc.AIPeopleAddParams{Name: "Mẹ", Agreed: true}, &fam); err != nil {
		t.Fatal(err)
	}
	// Seed one pending review sighting.
	e.app.RecordPerson(d.ID, 1, proto.Message{
		Type: proto.TypePerson, Person: fam.ID, Confidence: "maybe", Score: 0.45, At: time.Now(), JPEG: []byte("review-jpg"),
	})

	// Add Telegram bot with Control=true linked to private chat "1001" AND a group "-100123".
	tok := botToken
	var bot rpc.NotifyIdentity
	if err := call(c, rpc.MethodNotifyIdentitySet, rpc.NotifyIdentitySetParams{
		Provider: "telegram",
		Name:     "VNVR Control",
		Enabled:  true,
		Control:  true,
		Token:    &tok,
		Chats:    []rpc.NotifyChat{{ID: "1001", Name: "Owner"}, {ID: "-100123", Name: "Group"}},
	}, &bot); err != nil {
		t.Fatal(err)
	}
	if !bot.Control {
		t.Fatalf("expected bot.Control=true: %+v", bot)
	}
	// Give the poller a moment to finish initial backlog drain.
	time.Sleep(150 * time.Millisecond)

	// 1. Unauthorized private chat & negative group chat MUST be silently ignored.
	api.Push("9999", "Stranger", "/ai off")
	api.Push("-100123", "Group", "/ai off")
	time.Sleep(200 * time.Millisecond)
	if len(api.Messages()) != 0 || ai.Paused(context.Background(), e.store) {
		t.Fatalf("unauthorized or group command must be ignored: msgs=%+v paused=%v", api.Messages(), ai.Paused(context.Background(), e.store))
	}

	// 2. Authorized /menu@vnvr_test_bot returns inline keyboard panel with vnvr:* callback_data <= 64 bytes.
	api.Push("1001", "Owner", "/menu@vnvr_test_bot")
	waitFor(t, "menu reply", func() bool { return len(api.Messages()) >= 1 })
	if m := api.Messages()[0]; m.Method != "sendMessage" || !strings.Contains(m.Markup, "inline_keyboard") || !strings.Contains(m.Text, "VNVR") {
		t.Fatalf("unexpected menu reply: %+v", m)
	}
	assertAllCallbacksPrefixed(t, api.Messages()[0].Markup)

	// 2b. /vnvr and /vnvr status also route cleanly.
	before := len(api.Messages())
	api.Push("1001", "Owner", "/vnvr status")
	waitFor(t, "vnvr status reply", func() bool { return len(api.Messages()) > before })
	if m := api.Messages()[before]; !strings.Contains(m.Text, "Trạng thái VNVR") {
		t.Fatalf("unexpected /vnvr status reply: %+v", m)
	}
	assertAllCallbacksPrefixed(t, api.Messages()[before].Markup)

	// 3. /snap 1 captures live JPEG and sends via sendPhoto.
	before = len(api.Messages())
	api.Push("1001", "Owner", "/snap 1")
	waitFor(t, "snap photo", func() bool {
		for _, m := range api.Messages()[before:] {
			if m.Method == "sendPhoto" && len(m.Photo) > 0 {
				return true
			}
		}
		return false
	})

	// 4. Inline callback vnvr:ai:off & vnvr:ai:on toggle AI paused setting + answerCallbackQuery.
	before = len(api.Messages())
	api.PushCallback("1001", "Owner", "cb1", "vnvr:ai:off")
	waitFor(t, "ai off", func() bool { return ai.Paused(context.Background(), e.store) })
	api.PushCallback("1001", "Owner", "cb2", "vnvr:ai:on")
	waitFor(t, "ai on", func() bool { return !ai.Paused(context.Background(), e.store) })

	// 5. Inline callback vnvr:al:24 & legacy al:0 toggle Home Auto-Learn.
	api.PushCallback("1001", "Owner", "cb3", "vnvr:al:24")
	waitFor(t, "autolearn on", func() bool { return e.app.DiscoverPeople(context.Background()) })
	api.PushCallback("1001", "Owner", "cb4", "al:0")
	waitFor(t, "autolearn off", func() bool { return !e.app.DiscoverPeople(context.Background()) })

	// 6. Face review callback vnvr:rvl:<id> confirms & learns face.
	var pending rpc.AIPeopleSeen
	if err := call(c, rpc.MethodAIPeopleSeen, rpc.AIPeopleSeenParams{Review: true}, &pending); err != nil || len(pending.Seen) != 1 {
		t.Fatalf("expected 1 review sighting: %+v %v", pending, err)
	}
	api.PushCallback("1001", "Owner", "cb5", "vnvr:rvl:"+string(rune(0))) // invalid id safely ignored
	api.PushCallback("1001", "Owner", "cb6", "vnvr:rvl:"+int64Str(pending.Seen[0].ID))
	waitFor(t, "review cleared", func() bool {
		var r rpc.AIPeopleSeen
		_ = call(c, rpc.MethodAIPeopleSeen, rpc.AIPeopleSeenParams{Review: true}, &r)
		return r.Review == 0
	})

	// 7. /mute 60 persists MutedUntil and /mute off clears it.
	api.Push("1001", "Owner", "/mute 60")
	waitFor(t, "muted", func() bool {
		var cfg rpc.NotifyConfig
		_ = call(c, rpc.MethodNotifyConfigGet, nil, &cfg)
		return len(cfg.Identities) == 1 && cfg.Identities[0].MutedUntil != ""
	})
	api.Push("1001", "Owner", "/mute off")
	waitFor(t, "unmuted", func() bool {
		var cfg rpc.NotifyConfig
		_ = call(c, rpc.MethodNotifyConfigGet, nil, &cfg)
		return len(cfg.Identities) == 1 && cfg.Identities[0].MutedUntil == ""
	})

	auditMu.Lock()
	joined := strings.Join(audits, ",")
	auditMu.Unlock()
	for _, want := range []string{"telegram.ai", "telegram.autolearn", "telegram.review", "telegram.mute"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing audit %s in %s", want, joined)
		}
	}
}

func assertAllCallbacksPrefixed(t *testing.T, markupJSON string) {
	t.Helper()
	var m struct {
		InlineKeyboard [][]struct {
			CallbackData string `json:"callback_data"`
		} `json:"inline_keyboard"`
	}
	if err := json.Unmarshal([]byte(markupJSON), &m); err != nil {
		t.Fatalf("bad inline_keyboard json: %v (%s)", err, markupJSON)
	}
	for _, row := range m.InlineKeyboard {
		for _, btn := range row {
			if !strings.HasPrefix(btn.CallbackData, "vnvr:") {
				t.Fatalf("callback_data %q missing vnvr: prefix", btn.CallbackData)
			}
			if len(btn.CallbackData) > 64 {
				t.Fatalf("callback_data %q exceeds 64 bytes (%d)", btn.CallbackData, len(btn.CallbackData))
			}
		}
	}
}

func TestTelegramMCPBridgeWithoutPoller(t *testing.T) {
	api := fakes.NewTelegramAPI(botToken, "1001", "-100123", "9999")
	defer api.Close()

	e := newEnv(t, func(d *app.Deps) {
		d.TelegramAPI = api.URL()
		d.TelegramPoll = 40 * time.Millisecond
	})
	if err := e.app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer e.app.StartMCP(context.Background())()

	c := e.connect()
	e.addHik(c)
	fe := &fakeEmbedder{e: good(1, 0)}
	e.app.SetPeople(&people.Store{DB: e.store.DB(), Vault: e.vault}, fe)

	// Control=false simulates @HETHONGTONG_BOT owned by Hermes gateway (no getUpdates conflict).
	tok := botToken
	var bot rpc.NotifyIdentity
	if err := call(c, rpc.MethodNotifyIdentitySet, rpc.NotifyIdentitySetParams{
		Provider: "telegram",
		Name:     "Master Bot",
		Enabled:  true,
		Control:  false,
		Token:    &tok,
		Chats:    []rpc.NotifyChat{{ID: "1001", Name: "Owner"}, {ID: "-100123", Name: "Group"}},
	}, &bot); err != nil {
		t.Fatal(err)
	}
	if bot.Control {
		t.Fatal("expected bot.Control=false")
	}

	port := freePort(t)
	var mst rpc.MCPState
	if err := call(c, rpc.MethodMCPSet, rpc.MCPSetParams{On: true, Port: port, Lan: false, Accept: true}, &mst); err != nil {
		t.Fatal(err)
	}
	var ctrlKey, viewKey rpc.MCPKeyAddResult
	if err := call(c, rpc.MethodMCPKeyAdd, rpc.MCPKeyAddParams{Name: "gw", Pictures: true, Plates: true, Control: true, Accept: true}, &ctrlKey); err != nil {
		t.Fatal(err)
	}
	if err := call(c, rpc.MethodMCPKeyAdd, rpc.MCPKeyAddParams{Name: "ro", Pictures: false, Control: false, Accept: true}, &viewKey); err != nil {
		t.Fatal(err)
	}

	post := func(key, tool string, body any) (int, string) {
		t.Helper()
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/v1/%s", port, tool), bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(out)
	}

	// Read-only key cannot call telegram_control or set_ai_paused.
	if st, _ := post(viewKey.Key, "telegram_control", map[string]any{"chat_id": "1001", "text": "/vnvr"}); st != http.StatusNotFound {
		t.Fatalf("expected 404 for ro key on telegram_control, got %d", st)
	}
	if st, _ := post(viewKey.Key, "set_ai_paused", map[string]any{"paused": true}); st != http.StatusNotFound {
		t.Fatalf("expected 404 for ro key on set_ai_paused, got %d", st)
	}

	// Unlinked chat & group chat rejected even with Control key.
	if st, _ := post(ctrlKey.Key, "telegram_control", map[string]any{"chat_id": "9999", "text": "/vnvr"}); st != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for unlinked chat, got %d", st)
	}
	if st, _ := post(ctrlKey.Key, "telegram_control", map[string]any{"chat_id": "-100123", "text": "/vnvr"}); st != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for group chat, got %d", st)
	}

	// Linked private chat works with Control=false and emits vnvr:* inline keyboard.
	if st, body := post(ctrlKey.Key, "telegram_control", map[string]any{"chat_id": "1001", "chat_name": "Owner", "text": "/vnvr"}); st != 200 {
		t.Fatalf("telegram_control /vnvr failed: %d %s", st, body)
	}
	if len(api.Messages()) == 0 || !strings.Contains(api.Messages()[0].Markup, "vnvr:") {
		t.Fatalf("expected menu with vnvr: prefix, got %+v", api.Messages())
	}
	assertAllCallbacksPrefixed(t, api.Messages()[0].Markup)

	// Callback vnvr:ai:off & vnvr:ai:on via bridge.
	if st, body := post(ctrlKey.Key, "telegram_control", map[string]any{"chat_id": "1001", "callback_id": "cbx1", "data": "vnvr:ai:off"}); st != 200 {
		t.Fatalf("callback failed: %d %s", st, body)
	}
	if !ai.Paused(context.Background(), e.store) {
		t.Fatal("expected AI paused after vnvr:ai:off")
	}

	// Direct MCP tools: set_ai_paused, set_autolearn, mute_alerts, ai_status.
	if st, body := post(ctrlKey.Key, "set_ai_paused", map[string]any{"paused": false}); st != 200 {
		t.Fatalf("set_ai_paused failed: %d %s", st, body)
	}
	if st, body := post(ctrlKey.Key, "set_autolearn", map[string]any{"hours": 24}); st != 200 || !strings.Contains(body, "autolearn_until") {
		t.Fatalf("set_autolearn failed: %d %s", st, body)
	}
	if st, body := post(ctrlKey.Key, "mute_alerts", map[string]any{"minutes": 30}); st != 200 {
		t.Fatalf("mute_alerts failed: %d %s", st, body)
	}
	req, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/api/v1/ai_status", port), nil)
	req.Header.Set("Authorization", "Bearer "+viewKey.Key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"muted":true`) || !strings.Contains(string(raw), `"paused":false`) {
		t.Fatalf("unexpected ai_status: %d %s", resp.StatusCode, string(raw))
	}
}

func int64Str(v int64) string {
	const digits = "0123456789"
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = digits[v%10]
		v /= 10
	}
	return string(buf[i:])
}
