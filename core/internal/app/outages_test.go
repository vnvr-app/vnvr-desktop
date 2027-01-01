package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
	"github.com/vnvr-app/vnvr-desktop/core/internal/outage"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

func TestOutagesRPC(t *testing.T) {
	e := newEnv(t, func(d *app.Deps) { d.Knock = fakes.Knock })
	c := e.connect()
	wantCode(t, call(c, rpc.MethodOutagesGet, nil, nil), rpc.CodeUnsupported) // not started
	d := e.addHik(c)
	e.hik.SetDown(3)
	stop := e.app.StartOutages(context.Background(), "PC")
	defer stop()

	var res rpc.OutagesResult
	waitFor(t, "the first look", func() bool {
		_ = call(c, rpc.MethodOutagesGet, nil, &res)
		return len(res.Status.Devices) == 1 && res.Status.Devices[0].State == outage.StateOK
	})
	cams := res.Status.Devices[0].Cameras
	if cams[0].State != outage.StateOK || cams[2].State != outage.StateUnknown {
		t.Fatalf("cameras %+v", cams)
	}
	if !res.Config.Enabled || res.Config.Send || res.Config.WaitSec != outage.DefaultWait {
		t.Fatalf("defaults %+v", res.Config)
	}
	cfg := res.Config
	cfg.WaitSec = 1
	wantCode(t, call(c, rpc.MethodOutagesConfigSet, cfg, nil), rpc.CodeInvalid)
	cfg.WaitSec, cfg.Send = 300, true // to nobody
	wantCode(t, call(c, rpc.MethodOutagesConfigSet, cfg, nil), rpc.CodeInvalid)
	cfg.To = []outage.Target{{Account: "a"}} // an account, and no chat
	wantCode(t, call(c, rpc.MethodOutagesConfigSet, cfg, nil), rpc.CodeInvalid)
	cfg.Send, cfg.To = false, nil
	cfg.WaitSec, cfg.OffDevices = 300, []string{d.ID}
	if err := call(c, rpc.MethodOutagesConfigSet, cfg, &res); err != nil || res.Status.Devices[0].State != outage.StateOff {
		t.Fatalf("%v %+v", err, res.Status.Devices)
	}

	for i := range 3 {
		if _, err := e.store.PutOutage(context.Background(), store.Outage{Kind: outage.KindDevice, DeviceID: d.ID, Device: "Shop", Start: time.Unix(int64(1000+i), 0), End: time.Unix(2000, 0), Noticed: 3, Sent: 3}); err != nil {
			t.Fatal(err)
		}
	}
	var h rpc.OutagesHistoryResult
	if err := call(c, rpc.MethodOutagesHistory, rpc.OutagesHistoryParams{Limit: 2}, &h); err != nil || len(h.Items) != 2 || !h.More || h.Items[0].Start.Unix() != 1002 {
		t.Fatalf("%v %+v", err, h)
	}
	if err := call(c, rpc.MethodOutagesHistory, rpc.OutagesHistoryParams{Limit: 2, Before: h.Items[1].ID}, &h); err != nil || len(h.Items) != 1 || h.More {
		t.Fatalf("%v %+v", err, h)
	}
}

// A message goes out to the chats chosen and to no other, in the user's language, and a
// failure is told to the caller.
func TestBroadcast(t *testing.T) {
	api := fakes.NewTelegramAPI(botToken, "1001", "1002")
	defer api.Close()
	n := notify.New(notify.Options{Settings: settings{}, Vault: fakes.NewMemVault(), BaseURL: api.URL(), MaxAttempts: 1, RetryBase: time.Millisecond})
	defer n.Close()
	ctx := context.Background()
	if err := n.Broadcast(ctx, nil, "x", notify.WebhookPayload{}); !errors.Is(err, notify.ErrNobody) {
		t.Fatal(err)
	}
	e := newEnv(t, func(d *app.Deps) { d.TelegramAPI = api.URL() })
	c := e.connect()
	addBot(t, c, "telegram", botToken, true, "1001")
	bot := addBot(t, c, "telegram", botToken, false, "1001", "1002") // not for alerts
	other := []outage.Target{{Account: bot, Chat: "1002"}}
	if err := e.app.SendOutage(ctx, other, outage.Batch{Tell: outage.TellLost, Items: []store.Outage{{Kind: outage.KindDevice, Device: "Shop", Start: time.Now()}}}); err != nil {
		t.Fatal(err)
	}
	for _, to := range [][]outage.Target{nil, {{Account: bot, Chat: "1003"}}, {{Account: "gone", Chat: "1001"}}} {
		if err := e.app.SendOutage(ctx, to, outage.Batch{Tell: outage.TellLost, Items: []store.Outage{{Kind: outage.KindDevice, Device: "Shop"}}}); !errors.Is(err, notify.ErrNobody) {
			t.Fatalf("%v: %v", to, err)
		}
	}
	m := api.Messages()
	if len(m) != 1 || m[0].ChatID != "1002" || !strings.Contains(m[0].Text, "Shop") {
		t.Fatalf("%+v", m)
	}
	api.Fail(fakes.TelegramFailure{Status: 401, Description: "Unauthorized"})
	if err := e.app.SendOutage(ctx, other, outage.Batch{Tell: outage.TellLost, Items: []store.Outage{{Kind: outage.KindDevice, Device: "Shop"}}}); err == nil {
		t.Fatal("nobody got it, and no error")
	}
}

type settings map[string]string

func (s settings) GetSetting(_ context.Context, k string) (string, error) { return s[k], nil }
func (s settings) SetSetting(_ context.Context, k, v string) error        { s[k] = v; return nil }
