package app_test

import (
	"context"
	"encoding/json"
	"net"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// webClient is a connection of the web interface whose password was not typed
// again; asked collects the methods that wanted it.
func (e *env) webClient(asked *[]string) *rpc.Client {
	e.t.Helper()
	ours, theirs := net.Pipe()
	go e.srv.ServeWeb(theirs, rpc.WebOptions{
		Actor: rpc.Actor{Kind: rpc.ActorWeb, ID: "192.168.1.2"},
		Guard: func(string, json.RawMessage) error { return nil },
		Confirm: func(method string) error {
			*asked = append(*asked, method)
			return rpc.NewError(rpc.CodeConfirm, "Type the administrator password to continue")
		},
	})
	c := rpc.NewClient(ours, nil)
	e.t.Cleanup(func() { c.Close() })
	if err := c.Call(context.Background(), rpc.MethodHello, rpc.HelloParams{Proto: 1}, &rpc.HelloResult{}); err != nil {
		e.t.Fatal(err)
	}
	return c
}

// A browser left signed in must not be able to point a device, and with it the
// stored password, at another address, or alerts at another chat.
func TestWebAsksBeforeSecretsMove(t *testing.T) {
	e := newEnv(t)
	local := e.connect()
	d := e.addHik(local)
	var asked []string
	web := e.webClient(&asked)

	var res rpc.DeviceResult
	err := call(web, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: d.ID, Host: ptrS("192.168.1.200")}, &res)
	wantCode(t, err, rpc.CodeConfirm)
	err = call(web, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: d.ID, Host: ptrS("192.168.1.200"), Username: ptrS("other")}, &res)
	wantCode(t, err, rpc.CodeConfirm)
	// A rename sends nothing anywhere.
	if err := call(web, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: d.ID, Name: ptrS("Gate")}, &res); err != nil {
		t.Fatal(err)
	}

	chats := rpc.NotifyConfigSetParams{Telegram: &rpc.TelegramConfigSet{ChatIDs: []string{"111"}}}
	wantCode(t, call(web, rpc.MethodNotifyConfigSet, chats, nil), rpc.CodeConfirm)
	if err := call(local, rpc.MethodNotifyConfigSet, chats, nil); err != nil {
		t.Fatal(err)
	}
	if err := call(web, rpc.MethodNotifyConfigSet, chats, nil); err != nil {
		t.Fatal("saving the same chats", err)
	}
	address := "https://hooks.example.com/x"
	hook := rpc.NotifyConfigSetParams{Webhook: &rpc.WebhookConfigSet{URL: &address}}
	wantCode(t, call(web, rpc.MethodNotifyConfigSet, hook, nil), rpc.CodeConfirm)

	want := []string{"devices.update", "devices.update", "notify.config.set", "notify.config.set"}
	if len(asked) != len(want) {
		t.Fatal(asked)
	}
}
