package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
)

// openAt opens an in-memory database migrated to version v only.
func openAt(t *testing.T, v int) *SQLite {
	t.Helper()
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	s := &SQLite{db: db}
	if err := s.migrateTo(context.Background(), v); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func seedDevices(t *testing.T, s *SQLite, ids ...string) {
	t.Helper()
	for _, id := range ids {
		// Plain SQL: PutDevice writes columns later migrations add.
		_, err := s.db.Exec(`INSERT INTO devices (id, name, host, port, vendor, info, channels, created_at) VALUES (?, ?, '192.0.2.1', 80, '', '{}', '[]', 0)`, id, id)
		if err != nil {
			t.Fatal(err)
		}
	}
}

type migrated struct {
	DeviceID string
	Channel  int
	Rule     map[string]any
}

func rulesOf(t *testing.T, s *SQLite) []migrated {
	t.Helper()
	list, err := s.ListAlertRules(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := []migrated{}
	for _, r := range list {
		m := migrated{DeviceID: r.DeviceID, Channel: r.Channel}
		if err := json.Unmarshal([]byte(r.Rule), &m.Rule); err != nil {
			t.Fatalf("rule %q: %v", r.Rule, err)
		}
		out = append(out, m)
	}
	return out
}

func TestMigration10(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name     string
		setting  string // "" = none saved
		want     map[[2]any]bool
		wantRule map[string]any
	}{
		{name: "never saved", want: map[[2]any]bool{}},
		{name: "linked but off", setting: `{"enabled":false,"chatIds":["1"],"kinds":["person"],"allChannels":true,"cooldownSec":60}`, want: map[[2]any]bool{}},
		{name: "unreadable", setting: `{not json`, want: map[[2]any]bool{}},
		{name: "all channels", setting: `{"enabled":true,"chatIds":["1"],"kinds":["person","line"],"allChannels":true,"channels":[],"cooldownSec":120,"quietStart":"22:00","quietEnd":"06:00"}`,
			want:     map[[2]any]bool{{"d1", 0}: true, {"d2", 0}: true},
			wantRule: map[string]any{"enabled": true, "kinds": []any{"person", "line"}, "source": "any", "cooldownSec": float64(120)}},
		{name: "channel list", setting: `{"enabled":true,"chatIds":["1"],"kinds":["vehicle"],"allChannels":false,"channels":[{"deviceId":"d1","channel":2},{"deviceId":"gone","channel":1},{"deviceId":"d2","channel":0},{"deviceId":"d2","channel":4}],"cooldownSec":30}`,
			want:     map[[2]any]bool{{"d1", 2}: true, {"d2", 4}: true},
			wantRule: map[string]any{"enabled": true, "kinds": []any{"vehicle"}, "source": "any", "cooldownSec": float64(30)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := openAt(t, 9)
			seedDevices(t, s, "d1", "d2")
			if c.setting != "" {
				if err := s.SetSetting(ctx, "notify.telegram", c.setting); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.migrate(ctx); err != nil {
				t.Fatal(err)
			}
			if v, _ := s.SchemaVersion(ctx); v != len(migrations) {
				t.Fatalf("schema %d", v)
			}
			got := rulesOf(t, s)
			if len(got) != len(c.want) {
				t.Fatalf("rules %+v, want %v", got, c.want)
			}
			for _, r := range got {
				if !c.want[[2]any{r.DeviceID, r.Channel}] {
					t.Fatalf("unexpected rule %+v", r)
				}
				b1, _ := json.Marshal(r.Rule)
				b2, _ := json.Marshal(c.wantRule)
				if string(b1) != string(b2) {
					t.Fatalf("rule %s, want %s", b1, b2)
				}
			}
			// The old setting stays (quiet hours and chats are still read).
			if c.setting != "" {
				if v, _ := s.GetSetting(ctx, "notify.telegram"); v != c.setting {
					t.Fatalf("setting changed: %q", v)
				}
			}
		})
	}
}

func TestAlertRulesCRUD(t *testing.T) {
	ctx := context.Background()
	s := openAt(t, len(migrations))
	seedDevices(t, s, "d1")
	if err := s.PutAlertRule(ctx, AlertRule{DeviceID: "d1", Channel: 0, Rule: `{"enabled":true}`}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutAlertRule(ctx, AlertRule{DeviceID: "d1", Channel: 2, Rule: `{"enabled":false}`}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutAlertRule(ctx, AlertRule{DeviceID: "d1", Channel: 2, Rule: `{"enabled":true}`}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutAlertRule(ctx, AlertRule{DeviceID: "nope", Channel: 1, Rule: `{}`}); err == nil {
		t.Fatal("rule of a missing device stored")
	}
	list, _ := s.ListAlertRules(ctx)
	if len(list) != 2 || list[1].Rule != `{"enabled":true}` {
		t.Fatalf("list %+v", list)
	}
	if err := s.DeleteAlertRule(ctx, "d1", 2); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteDevice(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.ListAlertRules(ctx); len(list) != 0 {
		t.Fatalf("rules left after the device was removed: %+v", list)
	}
}
