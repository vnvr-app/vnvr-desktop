package gate

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// A newer VNVR saved a gate with a kind and fields this build does not know
// (as after going back to an older version). Saving the gate again here
// changes what the user changed and keeps the rest.
func TestSaveKeepsWhatANewerVersionAdded(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	g := yard(t, s, Gate{})
	// What a newer VNVR would have written.
	if _, err := s.DB.ExecContext(ctx, `UPDATE ai_gates SET kind = 'school',
		lanes = '[{"deviceId":"dev1","channel":1,"role":"in","barrier":"relay-1"},{"deviceId":"dev1","channel":2,"role":"out","zoneHint":[1,2]}]',
		webhook = '{"enabled":true,"url":"https://x.local/h","secret":"s3cret","format":"v2","headers":{"A":"b"}}'
		WHERE id = ?`, g.ID); err != nil {
		t.Fatal(err)
	}

	got, err := s.Gate(ctx, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != "school" {
		t.Fatalf("kind %q", got.Kind)
	}
	// The user renames the gate, drops camera 2, and turns pictures on.
	got.Name = "Cổng chính"
	got.Lanes = got.Lanes[:1]
	got.Lanes = append(got.Lanes, Lane{DeviceID: "dev1", Channel: 3, Role: RoleOut})
	got.Webhook.Secret = ""
	got.Webhook.Pictures = true
	if err := got.Check(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutGate(ctx, got); err != nil {
		t.Fatal(err)
	}

	var kind, lanes, hook string
	if err := s.DB.QueryRowContext(ctx, `SELECT kind, lanes, webhook FROM ai_gates WHERE id = ?`, g.ID).Scan(&kind, &lanes, &hook); err != nil {
		t.Fatal(err)
	}
	if kind != "school" {
		t.Errorf("kind %q, want school kept", kind)
	}
	var ls []map[string]any
	if err := json.Unmarshal([]byte(lanes), &ls); err != nil || len(ls) != 2 {
		t.Fatalf("lanes %s", lanes)
	}
	if ls[0]["barrier"] != "relay-1" {
		t.Errorf("lane 1 lost its unknown field: %s", lanes)
	}
	if strings.Contains(lanes, "zoneHint") {
		t.Errorf("removed camera 2 kept its field: %s", lanes)
	}
	var w map[string]any
	if err := json.Unmarshal([]byte(hook), &w); err != nil {
		t.Fatal(err)
	}
	if w["format"] != "v2" || w["headers"] == nil {
		t.Errorf("webhook lost its unknown fields: %s", hook)
	}
	if w["pictures"] != true || w["secret"] != "s3cret" {
		t.Errorf("webhook change or secret lost: %s", hook)
	}
}

// A kind must still look like a code.
func TestKindFormat(t *testing.T) {
	for kind, ok := range map[string]bool{KindDepot: true, KindParking: true, "school": true, "": false, "Bãi xe": false, "x;drop": false} {
		g := Gate{ID: "g", Name: "G", Kind: kind, Lanes: []Lane{{DeviceID: "d", Channel: 1, Role: RoleBoth}}}
		if err := g.Check(nil); (err == nil) != ok {
			t.Errorf("kind %q: err %v", kind, err)
		}
	}
}
