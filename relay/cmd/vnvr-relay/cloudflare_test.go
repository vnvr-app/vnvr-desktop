package main

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/relay/internal/cfturn"
	"github.com/vnvr-app/vnvr-desktop/relay/internal/devturn"
	"github.com/vnvr-app/vnvr-desktop/relay/internal/server"
)

const testID = "2b9c5ee75e3a45f034f2a9d688661035"

func TestCloudflareFromEnv(t *testing.T) {
	set := func(id, secret, account, token, budget string) (*cloudflare, error) {
		t.Setenv("CF_TURN_KEY_ID", id)
		t.Setenv("CF_TURN_KEY_SECRET", secret)
		t.Setenv("CF_ACCOUNT_ID", account)
		t.Setenv("CF_ANALYTICS_TOKEN", token)
		t.Setenv("CF_TURN_BYTES_PER_MONTH", budget)
		return cloudflareFromEnv()
	}
	if cf, err := set("", "", "", "", "950GB"); cf != nil || err != nil {
		t.Fatal(cf, err)
	}
	if cf, err := set(testID, "s", "", "", ""); err != nil || cf.meter != nil || cf.turn.TTL != cfturn.MaxTTL {
		t.Fatal(cf, err)
	}
	if cf, err := set(testID, "s", testID, "t", "950GB"); err != nil || cf.meter == nil || cf.turn.Budget != 950e9 {
		t.Fatal(cf, err)
	}
	for _, bad := range [][5]string{{testID, "", "", "", ""}, {"short", "s", "", "", ""}, {testID, "s", testID, "", ""}, {testID, "s", "x", "t", ""}, {testID, "s", "", "", "950GB"}} {
		if _, err := set(bad[0], bad[1], bad[2], bad[3], bad[4]); err == nil {
			t.Fatalf("%v accepted", bad)
		}
	}
}

// The check command against a real TURN server (the development one).
func TestCheck(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	ts, err := devturn.Start(addr, net.IPv4(127, 0, 0, 1), "turnsecret")
	if err != nil {
		t.Fatal(err)
	}
	defer ts.Close()
	user := server.Username(time.Now().Add(time.Minute), "njfhxd4h2aivoema", "s")
	cred := server.Credential("turnsecret", user)
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"iceServers": []any{map[string]any{
			"urls": []string{"turn:" + addr + "?transport=udp", "turn:" + addr + "?transport=tcp"}, "username": user, "credential": cred}}})
	}))
	defer hs.Close()
	cf := &cloudflare{turn: &cfturn.Client{KeyID: testID, Secret: "s3cret", API: hs.URL}}
	var out bytes.Buffer
	if !cf.check(&out) || strings.Count(out.String(), "PASS") != 3 || strings.Contains(out.String(), "s3cret") {
		t.Fatal(out.String())
	}
	cred = "wrong"
	out.Reset()
	if cf.check(&out) {
		t.Fatal(out.String())
	}
}
