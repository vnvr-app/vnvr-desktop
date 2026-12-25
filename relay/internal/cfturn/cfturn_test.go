package cfturn

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	key = "2b9c5ee75e3a45f034f2a9d688661035"
	hub = "njfhxd4h2aivoema"
)

// The answer in Cloudflare's documentation (December 2026).
const answer = `{"iceServers":[{"urls":["stun:stun.cloudflare.com:3478","stun:stun.cloudflare.com:443"]},
{"urls":["turn:turn.cloudflare.com:3478?transport=udp","turn:turn.cloudflare.com:3478?transport=tcp","turns:turn.cloudflare.com:5349?transport=tcp","turn:turn.cloudflare.com:443?transport=udp","turn:turn.cloudflare.com:80?transport=tcp","turns:turn.cloudflare.com:443?transport=tcp"],"username":"u","credential":"p"}]}`

func TestICEServers(t *testing.T) {
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			TTL int    `json:"ttl"`
			ID  string `json:"customIdentifier"`
		}
		_ = json.NewDecoder(r.Body).Decode(&b)
		if r.URL.Path != "/"+key+"/credentials/generate-ice-servers" || r.Header.Get("Authorization") != "Bearer s3cret" || b.TTL != 172800 || b.ID != hub {
			t.Errorf("request %s %+v", r.URL.Path, b)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(answer))
	}))
	defer hs.Close()
	c := &Client{KeyID: key, Secret: "s3cret", API: hs.URL}
	ice, err := c.ICEServers(context.Background(), hub)
	if err != nil || len(ice) != 2 {
		t.Fatalf("%+v %v", ice, err)
	}
	if !slices.Equal(ice[0].URLs, []string{"stun:stun.cloudflare.com:3478"}) || ice[0].Username != "" {
		t.Fatalf("stun %+v", ice[0])
	}
	want := []string{"turn:turn.cloudflare.com:3478?transport=udp", "turn:turn.cloudflare.com:3478?transport=tcp", "turns:turn.cloudflare.com:443?transport=tcp"}
	if !slices.Equal(ice[1].URLs, want) || ice[1].Username != "u" || ice[1].Credential != "p" {
		t.Fatalf("turn %+v", ice[1])
	}
}

func TestPauseAfterErrorAndNoSecretInLog(t *testing.T) {
	calls, status := 0, http.StatusUnauthorized
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer hs.Close()
	now := time.Unix(1e9, 0)
	var logs bytes.Buffer
	c := &Client{KeyID: key, Secret: "s3cret", API: hs.URL, Now: func() time.Time { return now }, Logger: slog.New(slog.NewTextHandler(&logs, nil))}
	if _, err := c.ICEServers(context.Background(), hub); err == nil {
		t.Fatal("401 accepted")
	}
	if _, err := c.ICEServers(context.Background(), hub); !errors.Is(err, ErrPaused) || calls != 1 {
		t.Fatalf("%v, %d calls", err, calls)
	}
	status, now = http.StatusCreated, now.Add(31*time.Second)
	if _, err := c.ICEServers(context.Background(), hub); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(logs.String(), "s3cret") || !strings.Contains(logs.String(), "HTTP 401") {
		t.Fatal(logs.String())
	}
}

func TestSlowAnswerAndBudget(t *testing.T) {
	hs := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer hs.Close()
	c := &Client{KeyID: key, API: hs.URL, Timeout: 50 * time.Millisecond}
	start := time.Now()
	if _, err := c.ICEServers(context.Background(), hub); err == nil || time.Since(start) > time.Second {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
	c = &Client{KeyID: key, API: hs.URL, Budget: 100, Used: func() int64 { return 100 }}
	if _, err := c.ICEServers(context.Background(), hub); !errors.Is(err, ErrBudget) {
		t.Fatal(err)
	}
}

func TestMeter(t *testing.T) {
	body := `{"data":{"viewer":{"accounts":[{"callsTurnUsageAdaptiveGroups":[
{"dimensions":{"customIdentifier":"` + hub + `"},"sum":{"egressBytes":500}},
{"dimensions":{"customIdentifier":"check"},"sum":{"egressBytes":7}},{"dimensions":{"customIdentifier":""},"sum":{"egressBytes":3}}]}]}},"errors":null}`
	var queries []string
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Query string }
		_ = json.NewDecoder(r.Body).Decode(&b)
		queries = append(queries, b.Query)
		_, _ = w.Write([]byte(body))
	}))
	defer hs.Close()
	var days []string
	m := &Meter{AccountID: key, KeyID: key, Token: "t", GraphQL: hs.URL,
		Now: func() time.Time { return time.Date(2027, 1, 1, 0, 5, 0, 0, time.UTC) },
		OnDay: func(d time.Time, tot map[string]int64) {
			days = append(days, d.Format(time.DateOnly))
			if tot[hub] != 500 || tot[""] != 10 {
				t.Errorf("%+v", tot)
			}
		}}
	if err := m.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(days, []string{"2026-12-31", "2027-01-01"}) || !strings.Contains(queries[0], `date_leq: "2026-12-31"`) {
		t.Fatal(days, queries)
	}
	for _, bad := range []string{`{"data":null,"errors":[{"message":"not authorized"}]}`, `{"data":{"viewer":{"accounts":[]}}}`, `nope`} {
		body = bad
		if _, err := m.Day(context.Background(), time.Now()); err == nil {
			t.Fatalf("%s accepted", bad)
		}
	}
	m.AccountID = `x"}`
	if _, err := m.Day(context.Background(), time.Now()); err == nil {
		t.Fatal("bad account accepted")
	}
}
