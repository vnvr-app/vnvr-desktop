package app_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/scan"
	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// stubScanner holds jobs whose state the test sets.
type stubScanner struct {
	mu   sync.Mutex
	jobs map[string]scan.Progress
}

func (s *stubScanner) Search(context.Context, scan.Query) (scan.Result, error) {
	return scan.Result{}, nil
}

func (s *stubScanner) Status(id string) (scan.Progress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.jobs[id]
	if !ok {
		return p, scan.ErrNotFound
	}
	return p, nil
}

func (s *stubScanner) List() []scan.Progress                          { return nil }
func (s *stubScanner) Cancel(context.Context, string) error           { return nil }
func (s *stubScanner) Picture(context.Context, int64) ([]byte, error) { return nil, scan.ErrNotFound }

func (s *stubScanner) put(p scan.Progress) {
	s.mu.Lock()
	s.jobs[p.JobID] = p
	s.mu.Unlock()
}

// A Playback scan that asked for it sends one message when it ends, and
// only one; a cancelled scan or one that did not ask sends none.
func TestScanFinishedMessage(t *testing.T) {
	api := fakes.NewTelegramAPI(botToken, "1001")
	defer api.Close()
	e := newEnv(t, func(d *app.Deps) { d.TelegramAPI = api.URL() })
	if err := e.app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	c := e.connect()
	wantCode(t, call(c, rpc.MethodAIScanNotify, rpc.AIScanNotifyParams{JobID: "a", Notify: true}, nil), rpc.CodeUnsupported)

	sc := &stubScanner{jobs: map[string]scan.Progress{}}
	e.app.SetScanner(sc)
	from := time.Date(2026, 12, 18, 8, 0, 0, 0, time.Local)
	q := scan.Query{Channels: []scan.Channel{{DeviceID: "d", Channel: 1}, {DeviceID: "d", Channel: 2}}, From: from, To: from.Add(2 * time.Hour)}
	for _, id := range []string{"a", "b", "c", "d"} {
		sc.put(scan.Progress{JobID: id, State: scan.StateRunning, Query: q})
	}
	wantCode(t, call(c, rpc.MethodAIScanNotify, rpc.AIScanNotifyParams{JobID: "nope", Notify: true}, nil), rpc.CodeNotFound)

	tok := botToken
	if err := call(c, rpc.MethodNotifyConfigSet, rpc.NotifyConfigSetParams{Telegram: &rpc.TelegramConfigSet{Enabled: true, Token: &tok, ChatIDs: []string{"1001"}}}, nil); err != nil {
		t.Fatal(err)
	}
	var res rpc.AIScanNotifyResult
	for _, id := range []string{"a", "b", "c"} {
		if err := call(c, rpc.MethodAIScanNotify, rpc.AIScanNotifyParams{JobID: id, Notify: true}, &res); err != nil || res.Sent {
			t.Fatalf("notify %s: %+v %v", id, res, err)
		}
	}
	// b changes its mind; c is cancelled; d never asked.
	if err := call(c, rpc.MethodAIScanNotify, rpc.AIScanNotifyParams{JobID: "b", Notify: false}, nil); err != nil {
		t.Fatal(err)
	}
	end := func(id, state string, found int) {
		p := scan.Progress{JobID: id, State: state, Found: found, Query: q}
		sc.put(p)
		e.app.NotifyScan("ai.scan.progress", p)
	}
	end("a", scan.StateDone, 7)
	end("a", scan.StateDone, 7) // published twice: still one message
	end("b", scan.StateDone, 1)
	end("c", scan.StateCancelled, 0)
	end("d", scan.StateDone, 2)

	// A scan that ended before the request: sent at once.
	sc.put(scan.Progress{JobID: "e", State: scan.StateFailed, Query: q})
	if err := call(c, rpc.MethodAIScanNotify, rpc.AIScanNotifyParams{JobID: "e", Notify: true}, &res); err != nil || !res.Sent {
		t.Fatalf("ended scan: %+v %v", res, err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for len(api.Messages()) < 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	msgs := api.Messages()
	if len(msgs) != 2 {
		t.Fatalf("messages %+v", msgs)
	}
	if !strings.Contains(msgs[0].Text, "7") || !strings.Contains(msgs[0].Text, "2") || !strings.Contains(msgs[1].Text, "⚠️") {
		t.Fatalf("texts %q / %q", msgs[0].Text, msgs[1].Text)
	}
}
