package acl

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func TestCheck(t *testing.T) {
	viewer := Grant{Role: proto.RoleViewer, Channels: []proto.Chan{{DeviceID: "d1", Channel: 2}}}
	op := Grant{Role: proto.RoleOperator}
	owner1 := Grant{Role: proto.RoleOwner, Channels: []proto.Chan{{DeviceID: "d1", Channel: 2}}}
	cases := []struct {
		g      Grant
		method string
		params string
		want   error
	}{
		{viewer, "settings.set", `{"key":"x","value":"y"}`, ErrForbidden},
		{op, "devices.add", `{}`, ErrForbidden},
		{op, "hub.clients.revoke", `{}`, ErrForbidden},
		{op, "recording.config.set", `{}`, ErrForbidden},
		{Grant{Role: proto.RoleOwner}, "storage.get", `{}`, ErrForbidden},
		{Grant{Role: proto.RoleOwner}, "storage.pictures.clear", `{"kinds":["events"]}`, ErrForbidden},
		{viewer, "playback.open", `{"deviceId":"d1","channel":2}`, ErrForbidden},
		{viewer, "ptz.move", `{"deviceId":"d1","channel":2}`, ErrForbidden},
		{viewer, "live.open", `{"deviceId":"d1","channel":2,"stream":"sub"}`, nil},
		{viewer, "live.open", `{"deviceId":"d1","channel":3,"stream":"sub"}`, ErrNotFound},
		{viewer, "events.list", `{"deviceId":"d2"}`, ErrNotFound},
		{viewer, "events.list", `{"from":"2026-01-01T00:00:00Z"}`, nil},
		{op, "ptz.move", `{"deviceId":"d9","channel":1}`, nil},
		{op, "talk.open", `{"deviceId":"d9","channel":1}`, nil},
		{op, "talk.data", `{"talkId":"t1","data":""}`, nil},
		{viewer, "talk.open", `{"deviceId":"d1","channel":2}`, ErrForbidden},
		{viewer, "talk.data", `{"talkId":"t1","data":""}`, ErrForbidden},
		{op, "live.close", `{"trackId":"t"}`, nil},
		{op, "access.list", `{}`, ErrForbidden},
		{op, "access.revoke", `{"id":"x"}`, ErrForbidden},
		{Grant{Role: proto.RoleOwner}, "access.revoke", `{"id":"x"}`, nil},

		// AI search (hub-remote-ai): owner only, every channel of the list in the grant.
		{op, "ai.search", `{"channels":[{"deviceId":"d1","channel":1}]}`, ErrForbidden},
		{viewer, "ai.live.start", `{"channels":[{"deviceId":"d1","channel":2}]}`, ErrForbidden},
		{owner1, "ai.search", `{"channels":[{"deviceId":"d1","channel":2}],"from":"2026-01-01T00:00:00Z"}`, nil},
		{owner1, "ai.search", `{"channels":[{"deviceId":"d1","channel":2},{"deviceId":"d1","channel":3}]}`, ErrNotFound},
		{owner1, "ai.live.start", `{"channels":[{"deviceId":"d1","channel":0}]}`, ErrNotFound},
		{owner1, "ai.live.start", `{"channels":[{"deviceId":"d1","channel":2}],"kinds":["person"]}`, nil},
		{Grant{Role: proto.RoleOwner}, "ai.live.start", `{"channels":[{"deviceId":"d7","channel":4}]}`, nil},
		{owner1, "ai.scan.cancel", `{"jobId":"j"}`, nil},
		{owner1, "ai.appearance.picture", `{"id":1}`, nil},
		{owner1, "ai.status", `{}`, nil},
		// Counts need only the view permission, for granted channels.
		{viewer, "ai.stats", `{"channels":[{"deviceId":"d1","channel":2}]}`, nil},
		{viewer, "ai.stats", `{"channels":[{"deviceId":"d1","channel":3}]}`, ErrNotFound},
		// Violations need search, for granted channels; rules are set locally.
		{viewer, "ai.violations.list", `{}`, ErrForbidden},
		{owner1, "ai.violations.list", `{"channels":[{"deviceId":"d1","channel":3}]}`, ErrNotFound},
		{owner1, "ai.violations.list", `{"status":"new"}`, nil},
		{owner1, "ai.violations.review", `{"id":1,"status":"confirmed"}`, nil},
		{owner1, "ai.violations.picture", `{"id":1}`, nil},
		{owner1, "ai.rules.types", `{}`, nil},
		// Objects carry pictures: the search permission, granted channels.
		{viewer, "ai.objects.list", `{"channels":[{"deviceId":"d1","channel":2}]}`, ErrForbidden},
		{owner1, "ai.objects.list", `{"channels":[{"deviceId":"d1","channel":2}],"colors":["red"]}`, nil},
		{owner1, "ai.objects.list", `{"channels":[{"deviceId":"d1","channel":3}]}`, ErrNotFound},
		// AI configuration stays local.
		{owner1, "ai.settings.set", `{"deviceId":"d1","channel":2,"enabled":true}`, ErrForbidden},
		{owner1, "ai.scan.list", `{}`, ErrForbidden},
		{owner1, "ai.detectors.select", `{"id":"x"}`, ErrForbidden},
	}
	for _, c := range cases {
		if err := c.g.Check(c.method, json.RawMessage(c.params)); !errors.Is(err, c.want) && !(err == nil && c.want == nil) {
			t.Errorf("%s %s %s: got %v want %v", c.g.Role, c.method, c.params, err, c.want)
		}
	}
}

func TestDevices(t *testing.T) {
	in := []model.Device{
		{ID: "d1", Host: "192.0.2.1", Port: 80, Info: model.DeviceInfo{Serial: "S", ChannelCount: 2},
			Channels: []model.Channel{{Index: 1}, {Index: 2}}, Capabilities: []string{"playback", "ptz"}},
		{ID: "d2", Host: "192.0.2.2", Channels: []model.Channel{{Index: 1}}},
	}
	g := Grant{Role: proto.RoleViewer, Channels: []proto.Chan{{DeviceID: "d1", Channel: 2}}}
	out := g.Devices(in)
	if len(out) != 1 || out[0].Host != "" || out[0].Info.Serial != "" || len(out[0].Channels) != 1 ||
		out[0].Channels[0].Index != 2 || len(out[0].Capabilities) != 0 {
		t.Fatalf("%+v", out)
	}
	if in[0].Host == "" {
		t.Fatal("input modified")
	}
}

func TestGroupsAndOrderFollowTheGrant(t *testing.T) {
	devs := []model.Device{
		{ID: "n1", Channels: []model.Channel{{Index: 1}, {Index: 2}, {Index: 3}}},
		{ID: "c1", GroupID: "ga", Channels: []model.Channel{{Index: 1}}},
		{ID: "c2", GroupID: "ga", Channels: []model.Channel{{Index: 1}}},
		{ID: "c3", GroupID: "gb", Channels: []model.Channel{{Index: 1}}},
	}
	groups := []model.Group{{ID: "ga", Name: "Kho"}, {ID: "gb", Name: "Secret"}, {ID: "gc", Name: "Empty"},
		{ID: "gd", Name: "Doors", Channels: []model.GroupChannel{{DeviceID: "n1", Channel: 1}, {DeviceID: "n1", Channel: 2}}},
		{ID: "ge", Name: "Hidden", Channels: []model.GroupChannel{{DeviceID: "n1", Channel: 3}}}}
	order := map[string][]string{"n1": {"n1:3", "n1:1"}, "g:ga": {"c2:1", "c1:1"}, "g:gb": {"c3:1"}}

	g := Grant{Role: proto.RoleViewer, Channels: []proto.Chan{{DeviceID: "n1", Channel: 1}, {DeviceID: "c1", Channel: 1}}}
	seen := g.Devices(devs)
	if got := g.Groups(groups, seen); !reflect.DeepEqual(got, []model.Group{groups[0], {ID: "gd", Name: "Doors", Channels: []model.GroupChannel{{DeviceID: "n1", Channel: 1}}}}) {
		t.Errorf("groups %+v", got)
	}
	if len(groups[3].Channels) != 2 {
		t.Error("input modified")
	}
	want := map[string][]string{"n1": {"n1:1"}, "g:ga": {"c1:1"}}
	if got := g.Order(order, seen); !reflect.DeepEqual(got, want) {
		t.Errorf("order %+v", got)
	}

	all := Grant{Role: proto.RoleOwner}
	if got := all.Groups(groups, all.Devices(devs)); len(got) != 5 || len(got[3].Channels) != 2 {
		t.Errorf("every channel: groups %+v", got)
	}
	if got := all.Order(order, devs); !reflect.DeepEqual(got, order) {
		t.Errorf("every channel: order %+v", got)
	}
}
