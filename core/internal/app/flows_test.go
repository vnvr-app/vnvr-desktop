package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/ask"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/flows"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/speech"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("never: " + what)
}

func TestFlows(t *testing.T) {
	const token = "123456:abcdefghijklmnopqrstuvwxyz"
	tg := fakes.NewTelegramAPI(token, "42", "43")
	defer tg.Close()
	e := newEnv(t, func(d *app.Deps) { d.TelegramAPI = tg.URL() })
	if err := e.store.Seal(context.Background(), e.vault); err != nil {
		t.Fatal(err)
	}
	c := e.connect()
	d := e.addHik(c)
	var pic bytes.Buffer
	jpeg.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 640, 360)), nil)
	e.hik.Picture = pic.Bytes()

	var mu sync.Mutex
	var posts []notify.WebhookPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/speaker" {
			var p notify.WebhookPayload
			json.NewDecoder(q.Body).Decode(&p)
			mu.Lock()
			posts = append(posts, p)
			mu.Unlock()
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"{\"answer\":\"yes\",\"reason\":\"climbing the gate\"}"}}]}`)
	}))
	defer srv.Close()
	defer e.app.StartCloudAI(context.Background(), &ask.Client{Base: map[string]string{ask.KindOpenAI: srv.URL}}, 0)()
	var said []string
	stop := e.app.StartFlows(context.Background(), &speech.Speaker{OS: "darwin", Run: func(_ context.Context, in, _ string, _ ...string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if in != "" {
			said = append(said, in)
		}
		return "Daniel en_GB # Hello\n", nil
	}})
	defer func() { stop() }()

	var cloud rpc.AICloud
	if err := call(c, rpc.MethodAICloudServiceSet, rpc.AICloudServiceSetParams{Kind: "openai", Name: "AI", Model: "m", DailyMax: 9, Key: "k", Accept: true}, &cloud); err != nil {
		t.Fatal(err)
	}
	bot := addBot(t, c, "telegram", token, false, "42", "43")

	cam := flows.Cam{Device: d.ID, Channel: 1}
	f := flows.Flow{Name: "Stranger", On: true, Nodes: []flows.Node{
		{ID: "s", Type: flows.Start, Cfg: flows.Cfg{Cams: []flows.Cam{cam}}},
		{ID: "p", Type: flows.See, Cfg: flows.Cfg{Class: "person"}},
		{ID: "o", Type: flows.Snap, Cfg: flows.Cfg{Object: true}},
		{ID: "a", Type: flows.Ask, Cfg: flows.Cfg{Service: cloud.Services[0].ID, Question: "Climbing?"}},
		{ID: "t", Type: flows.Tele, Cfg: flows.Cfg{Identity: bot, Chats: []string{"43", "99"}, Text: "{answer}", Picture: true}},
		{ID: "k", Type: flows.Speak, Cfg: flows.Cfg{Text: "Go away"}},
		{ID: "r", Type: flows.Speak, Cfg: flows.Cfg{Text: "Siren", Where: flows.OnRemote, URL: srv.URL + "/speaker"}},
		{ID: "m", Type: flows.Mark, Cfg: flows.Cfg{Label: "Look again"}},
	}, Edges: []flows.Edge{{ID: "1", From: "s", Port: "out", To: "p"}, {ID: "2", From: "p", Port: "yes", To: "o"}, {ID: "3", From: "o", Port: "out", To: "a"},
		{ID: "4", From: "a", Port: "yes", To: "t"}, {ID: "5", From: "a", Port: "yes", To: "k"}, {ID: "6", From: "a", Port: "yes", To: "r"}, {ID: "7", From: "a", Port: "yes", To: "m"}}}
	wantCode(t, call(c, rpc.MethodFlowsSave, rpc.FlowsSaveParams{Flow: f}, nil), rpc.CodeInvalid) // not accepted
	var st rpc.FlowState
	if err := call(c, rpc.MethodFlowsSave, rpc.FlowsSaveParams{Flow: f, Accept: true}, &st); err != nil {
		t.Fatal(err)
	}
	if st.ID == "" || len(st.Sends) != 3 || len(st.Needs) == 0 || st.Needs[0].What != "ai" {
		t.Fatalf("%+v", st)
	}
	wantCode(t, call(c, rpc.MethodAICloudServiceRemove, rpc.AICloudServiceID{ID: cloud.Services[0].ID}, nil), rpc.CodeInvalid) // in use
	// People switched off for the whole computer is said once, with no camera.
	for _, on := range []bool{false, true} {
		if err := call(c, rpc.MethodAIModulesSet, map[string]any{"module": ai.ModulePerson, "on": on}, nil); err != nil {
			t.Fatal(err)
		}
		var l rpc.FlowsListResult
		if err := call(c, rpc.MethodFlowsList, nil, &l); err != nil || !l.Sealed {
			t.Fatalf("%+v %v", l, err)
		}
		n := slices.IndexFunc(l.Flows[0].Needs, func(x rpc.FlowNeed) bool { return x.What == "module" && x.Class == ai.ModulePerson })
		if (n >= 0) == on {
			t.Errorf("on %v: %+v", on, l.Flows[0].Needs)
		}
	}
	wantCode(t, call(c, rpc.MethodSettingsGet, rpc.SettingsGetParams{Key: "flows.list"}, nil), rpc.CodeInvalid)

	now := time.Now()
	e.app.FlowAppear(d.ID, 1, proto.Message{Type: proto.TypeStart, Key: 7, Kind: "person", Class: "person", Start: now, JPEG: pic.Bytes(), Box: []float64{.25, .25, .5, .75}})
	var runs rpc.FlowsRunsResult
	eventually(t, "a run", func() bool {
		return call(c, rpc.MethodFlowsRuns, rpc.FlowID{ID: st.ID}, &runs) == nil && len(runs.Runs) == 1
	})
	for _, s := range runs.Runs[0].Steps {
		if s.Error != "" {
			t.Errorf("%+v", s)
		}
	}
	msgs := tg.Messages()
	if len(msgs) != 1 || msgs[0].ChatID != "43" || msgs[0].Text != "climbing the gate" {
		t.Fatalf("%+v", msgs)
	}
	if im, err := jpeg.DecodeConfig(bytes.NewReader(msgs[0].Photo)); err != nil || im.Width > 220 || im.Width < 180 {
		t.Errorf("cut to %+v, %v", im, err)
	}
	mu.Lock()
	if len(said) != 1 || !strings.HasSuffix(said[0], "Go away") || len(posts) != 1 || posts[0].Text != "Siren" || !posts[0].Scenario.Speak {
		t.Errorf("said %q, posts %+v", said, posts)
	}
	mu.Unlock()
	list, err := e.store.ListEvents(context.Background(), store.EventQuery{Kind: model.EventOther, From: now.Add(-time.Minute), To: now.Add(time.Minute), Limit: 10})
	if err != nil || len(list) != 1 || list[0].Raw != "Look again" || !list[0].Snapshot {
		t.Errorf("%+v %v", list, err)
	}

	// A restart keeps scenarios and history; turning off stops it.
	stop()
	stop = e.app.StartFlows(context.Background(), &speech.Speaker{OS: "none"})
	var l rpc.FlowsListResult
	if err := call(c, rpc.MethodFlowsList, nil, &l); err != nil || len(l.Flows) != 1 || !l.Flows[0].On || l.Flows[0].LastRun == nil {
		t.Fatalf("%+v %v", l, err)
	}
	if err := call(c, rpc.MethodFlowsTurn, rpc.FlowsTurnParams{ID: st.ID}, nil); err != nil {
		t.Fatal(err)
	}
	wantCode(t, call(c, rpc.MethodFlowsTurn, rpc.FlowsTurnParams{ID: st.ID, On: true}, nil), rpc.CodeInvalid)
	// Run by hand while off.
	wantCode(t, call(c, rpc.MethodFlowsRun, rpc.FlowsRunParams{Flow: f}, nil), rpc.CodeInvalid) // not accepted
	quiet := flows.Flow{ID: st.ID, Name: "Stranger", Nodes: []flows.Node{f.Nodes[0], f.Nodes[1], {ID: "m", Type: flows.Mark, Cfg: flows.Cfg{Label: "By hand"}}},
		Edges: []flows.Edge{{ID: "1", From: "s", Port: "out", To: "p"}, {ID: "2", From: "p", Port: "yes", To: "m"}}}
	wantCode(t, call(c, rpc.MethodFlowsRun, rpc.FlowsRunParams{Flow: quiet}, nil), rpc.CodeInvalid) // its AI is off
	if err := call(c, rpc.MethodFlowsRun, rpc.FlowsRunParams{Flow: quiet, Assume: true}, nil); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a run by hand", func() bool {
		return call(c, rpc.MethodFlowsRuns, rpc.FlowID{ID: st.ID}, &runs) == nil && len(runs.Runs) == 2 && runs.Runs[0].Test && len(runs.Runs[0].Steps) == 2
	})
	// An API block: its answer goes on, and a redirect does not take the key
	// to another host.
	leaked := make(chan string, 1)
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, q *http.Request) { leaked <- q.Header.Get("X-Key") }))
	defer other.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/away" {
			http.Redirect(w, q, other.URL, http.StatusTemporaryRedirect)
			return
		}
		b, _ := io.ReadAll(q.Body)
		io.WriteString(w, q.Method+" "+q.URL.RawQuery+" "+q.Header.Get("X-Key")+" "+string(b))
	}))
	defer api.Close()
	req := flows.Cfg{Method: "POST", URL: api.URL + "/in", Query: []flows.Pair{{Name: "a", Value: "1 2"}}, Headers: []flows.Pair{{Name: "X-Key", Value: "k"}}, Body: flows.BodyText, Raw: "hi"}
	quiet.Nodes[2] = flows.Node{ID: "m", Type: flows.API, Cfg: req}
	wantCode(t, call(c, rpc.MethodFlowsRun, rpc.FlowsRunParams{Flow: quiet, Assume: true}, nil), rpc.CodeInvalid) // not accepted
	for i, want := range []string{"POST a=1+2 k hi", "307", "The other system could not be reached."} {
		if err := call(c, rpc.MethodFlowsRun, rpc.FlowsRunParams{Flow: quiet, Assume: true, Accept: true}, nil); err != nil {
			t.Fatal(err)
		}
		eventually(t, "an API run", func() bool {
			return call(c, rpc.MethodFlowsRuns, rpc.FlowID{ID: st.ID}, &runs) == nil && len(runs.Runs) == 3+i
		})
		s := runs.Runs[0].Steps[1]
		if got := []string{s.Data["reply"], s.Data["status"], s.Error}[i]; got != want {
			t.Errorf("%d: %+v", i, s)
		}
		req.URL = api.URL + "/away"
		if i == 1 {
			req.URL = "http://127.0.0.1:1/"
		}
		quiet.Nodes[2].Cfg = req
	}
	select {
	case k := <-leaked:
		t.Errorf("sent on with key %q", k)
	default:
	}
	req.URL = "https://{reply}/x"
	quiet.Nodes[2].Cfg = req
	wantCode(t, call(c, rpc.MethodFlowsSave, rpc.FlowsSaveParams{Flow: quiet}, nil), rpc.CodeInvalid)

	wantCode(t, call(c, rpc.MethodFlowsSpeak, rpc.FlowsSpeakParams{Text: "x", Volume: 50}, nil), rpc.CodeUnsupported)
	if err := call(c, rpc.MethodFlowsRemove, rpc.FlowID{ID: st.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if err := call(c, rpc.MethodAICloudServiceRemove, rpc.AICloudServiceID{ID: cloud.Services[0].ID}, nil); err != nil {
		t.Error(err)
	}
}

func TestFlowEvents(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	defer e.app.StartFlows(context.Background(), &speech.Speaker{OS: "none"})()
	ids := map[string]string{}
	for name, n := range map[string]flows.Node{
		"loss":   {ID: "e", Type: flows.Device, Cfg: flows.Cfg{Kind: flows.DeviceLoss}},
		"loiter": {ID: "e", Type: flows.Behave, Cfg: flows.Cfg{Rule: "loiter"}},
	} {
		f := flows.Flow{Name: name, On: true, Nodes: []flows.Node{{ID: "s", Type: flows.Start, Cfg: flows.Cfg{Cams: []flows.Cam{{Device: d.ID, Channel: 1}}}}, n,
			{ID: "m", Type: flows.Mark, Cfg: flows.Cfg{Label: name}}}, Edges: []flows.Edge{{ID: "1", From: "s", Port: "out", To: "e"}, {ID: "2", From: "e", Port: "yes", To: "m"}}}
		var st rpc.FlowState
		if err := call(c, rpc.MethodFlowsSave, rpc.FlowsSaveParams{Flow: f}, &st); err != nil {
			t.Fatal(err)
		}
		ids[name] = st.ID
	}
	count := func(name string) int {
		var r rpc.FlowsRunsResult
		_ = call(c, rpc.MethodFlowsRuns, rpc.FlowID{ID: ids[name]}, &r)
		return len(r.Runs)
	}
	now := time.Now()
	loss := model.Event{ID: 900, DeviceID: d.ID, Kind: model.EventVideoLoss, Start: now} // channel 0: the whole recorder
	e.app.NotifyEvent(loss)
	loss.End = now.Add(time.Second) // the same one, over
	e.app.NotifyEvent(loss)
	e.app.NotifyEvent(model.Event{ID: 901, DeviceID: d.ID, Channel: 1, Kind: model.EventViolation, Raw: "loiter", Start: now, Source: model.SourceAI})
	eventually(t, "both", func() bool { return count("loss") == 1 && count("loiter") == 1 })
	// Paused: nothing runs.
	if err := e.store.SetSetting(context.Background(), ai.PausedKey, "1"); err != nil {
		t.Fatal(err)
	}
	e.app.NotifyEvent(model.Event{ID: 902, DeviceID: d.ID, Channel: 1, Kind: model.EventViolation, Raw: "loiter", Start: now, Source: model.SourceAI})
	time.Sleep(100 * time.Millisecond)
	if count("loiter") != 1 {
		t.Error("ran while paused")
	}
}

// A block that fails is told in the app and to the chats chosen, once.
func TestFlowFailureTold(t *testing.T) {
	const token = "123456:abcdefghijklmnopqrstuvwxyz"
	tg := fakes.NewTelegramAPI(token, "42")
	defer tg.Close()
	e := newEnv(t, func(d *app.Deps) { d.TelegramAPI = tg.URL() })
	c := e.connect()
	d := e.addHik(c)
	defer e.app.StartFlows(context.Background(), &speech.Speaker{OS: "none"})()
	var mu sync.Mutex
	var told []store.Notice
	e.app.SetNotices(func(n store.Notice) { mu.Lock(); defer mu.Unlock(); told = append(told, n) })
	bot := addBot(t, c, "telegram", token, false, "42")
	f := flows.Flow{Name: "Gate", On: true, Nodes: []flows.Node{
		{ID: "s", Type: flows.Start, Cfg: flows.Cfg{Cams: []flows.Cam{{Device: d.ID, Channel: 1}}, Alarm: flows.Tele, Busy: flows.BusyQueue, Identity: bot, Chats: []string{"42"}}},
		{ID: "e", Type: flows.Device, Cfg: flows.Cfg{Kind: flows.DeviceLoss}},
		{ID: "a", Type: flows.API, Cfg: flows.Cfg{Method: "GET", URL: "http://127.0.0.1:1/"}},
	}, Edges: []flows.Edge{{ID: "1", From: "s", Port: "out", To: "e"}, {ID: "2", From: "e", Port: "yes", To: "a"}}}
	var st rpc.FlowState
	if err := call(c, rpc.MethodFlowsSave, rpc.FlowsSaveParams{Flow: f, Accept: true}, &st); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(st.Sends, flows.Tele) {
		t.Errorf("sends %v", st.Sends)
	}
	// A run is listed a moment before it is over: the second event waits for it.
	for i := range 2 {
		e.app.NotifyEvent(model.Event{ID: int64(900 + i), DeviceID: d.ID, Kind: model.EventVideoLoss, Start: time.Now()})
		var r rpc.FlowsRunsResult
		eventually(t, "a run", func() bool {
			return call(c, rpc.MethodFlowsRuns, rpc.FlowID{ID: st.ID}, &r) == nil && len(r.Runs) == i+1
		})
	}
	eventually(t, "a message", func() bool { return len(tg.Messages()) == 1 })
	time.Sleep(50 * time.Millisecond)
	if m := tg.Messages(); len(m) != 1 || !strings.Contains(m[0].Text, "“Gate” failed at: Call an API") || strings.Contains(m[0].Text, "127.0.0.1") {
		t.Errorf("%+v", m)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(told) != 1 || told[0].Kind != "scenario.failed" || told[0].Params["block"] != flows.API || told[0].Params["error"] == "" || told[0].Params["flow"] != st.ID || told[0].Params["run"] == "" {
		t.Errorf("%+v", told)
	}
}

// Using a phone is told by a rule that needs a model for phones: a camera
// without one is said to lack both.
func TestFlowPhoneNeeds(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	defer e.app.StartFlows(context.Background(), &speech.Speaker{OS: "none"})()
	f := flows.Flow{Name: "Phone", Nodes: []flows.Node{
		{ID: "s", Type: flows.Start, Cfg: flows.Cfg{Cams: []flows.Cam{{Device: d.ID, Channel: 1}}}},
		{ID: "b", Type: flows.Behave, Cfg: flows.Cfg{Rule: "using_phone"}},
		{ID: "n", Type: flows.Notice, Cfg: flows.Cfg{Text: "x"}},
	}, Edges: []flows.Edge{{ID: "1", From: "s", Port: "out", To: "b"}, {ID: "2", From: "b", Port: "yes", To: "n"}}}
	var st rpc.FlowState
	if err := call(c, rpc.MethodFlowsSave, rpc.FlowsSaveParams{Flow: f}, &st); err != nil {
		t.Fatal(err)
	}
	var what []string
	for _, n := range st.Needs {
		what = append(what, strings.TrimSpace(n.What+" "+n.Class+n.Rule))
	}
	if got := strings.Join(what, ", "); got != "model phone, ai using_phone, rule using_phone" && got != "model phone, ai, rule using_phone" {
		t.Errorf("needs %s", got)
	}
}
