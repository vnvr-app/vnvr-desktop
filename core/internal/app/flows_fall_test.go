package app_test

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/ask"
	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/flows"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/speech"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// The sample "Somebody has fallen", from the timer to the message on a phone:
// a picture, the question, one message in ten minutes.
func TestFallSample(t *testing.T) {
	const token = "123456:abcdefghijklmnopqrstuvwxyz"
	tg := fakes.NewTelegramAPI(token, "42")
	defer tg.Close()
	e := newEnv(t, func(d *app.Deps) { d.TelegramAPI = tg.URL() })
	c := e.connect()
	d := e.addHik(c)
	var pic bytes.Buffer
	jpeg.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 64, 36)), nil)
	e.hik.Picture = pic.Bytes()
	answer := "yes"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"choices":[{"message":{"content":"{\"answer\":\"`+answer+`\",\"reason\":\"lying by the stairs\"}"}}]}`)
	}))
	defer srv.Close()
	defer e.app.StartCloudAI(context.Background(), &ask.Client{Base: map[string]string{ask.KindOpenAI: srv.URL}}, 0)()
	said := make(chan store.Notice, 9)
	e.app.SetNotices(func(n store.Notice) { said <- n })
	defer e.app.StartFlows(context.Background(), &speech.Speaker{OS: "none"})()
	var cloud rpc.AICloud
	if err := call(c, rpc.MethodAICloudServiceSet, rpc.AICloudServiceSetParams{Kind: "openai", Name: "AI", Model: "m", DailyMax: 9, Key: "k", Accept: true}, &cloud); err != nil {
		t.Fatal(err)
	}
	bot := addBot(t, c, "telegram", token, false, "42")
	f := flows.Flow{Name: "Fall", Nodes: []flows.Node{
		{ID: "s", Type: flows.Start, Cfg: flows.Cfg{Cams: []flows.Cam{{Device: d.ID, Channel: 1}}}},
		{ID: "c", Type: flows.Clock, Cfg: flows.Cfg{Every: 60}},
		{ID: "p", Type: flows.Snap},
		{ID: "a", Type: flows.Ask, Cfg: flows.Cfg{Service: cloud.Services[0].ID, Question: "Fallen?"}},
		{ID: "o", Type: flows.Once, Cfg: flows.Cfg{Gap: 600}},
		{ID: "n", Type: flows.Notice, Cfg: flows.Cfg{Text: "Fallen at {camera}", Loud: true}},
		{ID: "t", Type: flows.Tele, Cfg: flows.Cfg{Identity: bot, Chats: []string{"42"}, Text: "Fallen: {answer}", Picture: true, Retry: 2}},
		{ID: "u", Type: flows.Notice, Cfg: flows.Cfg{Text: "Not sure"}},
	}, Edges: []flows.Edge{{ID: "1", From: "s", Port: "out", To: "c"}, {ID: "2", From: "c", Port: "yes", To: "p"}, {ID: "3", From: "p", Port: "out", To: "a"},
		{ID: "4", From: "a", Port: "yes", To: "o"}, {ID: "5", From: "o", Port: "yes", To: "n"}, {ID: "6", From: "o", Port: "yes", To: "t"}, {ID: "7", From: "a", Port: "unsure", To: "u"}}}
	var st rpc.FlowState
	if err := call(c, rpc.MethodFlowsSave, rpc.FlowsSaveParams{Flow: f}, &st); err != nil {
		t.Fatal(err)
	}
	for i, c2 := range []struct{ answer, way string }{{"yes", "cpaont"}, {"no", "cpa"}, {"unsure", "cpau"}} {
		answer = c2.answer
		if err := call(c, rpc.MethodFlowsRun, rpc.FlowsRunParams{Flow: st.Flow, Accept: true}, nil); err != nil {
			t.Fatal(err)
		}
		var runs rpc.FlowsRunsResult
		eventually(t, "run "+c2.answer, func() bool {
			return call(c, rpc.MethodFlowsRuns, rpc.FlowID{ID: st.ID}, &runs) == nil && len(runs.Runs) == i+1
		})
		way := ""
		for _, s := range runs.Runs[0].Steps {
			way += s.Node
			if s.Error != "" {
				t.Errorf("%s: %+v", c2.answer, s)
			}
		}
		if len(way) != len(c2.way) || !strings.HasPrefix(way, c2.way[:3]) {
			t.Errorf("%s: went %q, want %q", c2.answer, way, c2.way)
		}
	}
	if n := <-said; n.Level != rpc.LevelWarn || n.Params["loud"] != "1" || !strings.HasPrefix(n.Params["text"], "Fallen at") {
		t.Errorf("%+v", n)
	}
	if m := tg.Messages(); len(m) != 1 || m[0].Text != "Fallen: lying by the stairs" || len(m[0].Photo) == 0 {
		t.Errorf("%+v", m)
	}
}
