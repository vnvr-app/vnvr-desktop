package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/relay/internal/usage"
)

func TestAccountUsage(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	store, _ := usage.Open("", func() time.Time { return now })
	store.SetAccount("hubone", "acct-1")
	store.SetAccount("hubtwo", "acct-1")
	store.SetAccount("hubother", "acct-2")
	store.Add("hubone", 100)
	store.Add("hubtwo", 20)
	store.Add("hubother", 7)
	store.Add("noaccount", 3)
	o := Options{Usage: store, Metered: true, TURNBytesPerHubPerMonth: 5000, Now: func() time.Time { return now }}

	ask := func(s *Server, method, target, auth string) (int, string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, target, nil)
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		s.ServeHTTP(w, r)
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	if code, _ := ask(New(o), "GET", "/v1/usage?account=acct-1", "Bearer "); code != http.StatusNotFound {
		t.Fatalf("without a token the path must not exist: %d", code)
	}
	o.UsageToken = "s3cret"
	s := New(o)
	for auth, want := range map[string]int{"": 401, "Bearer wrong": 401, "s3cret": 401} {
		if code, _ := ask(s, "GET", "/v1/usage?account=acct-1", auth); code != want {
			t.Errorf("auth %q: %d", auth, code)
		}
	}
	if code, _ := ask(s, "POST", "/v1/usage?account=acct-1", "Bearer s3cret"); code != 405 {
		t.Errorf("POST: %d", code)
	}
	for _, q := range []string{"", "?account=", "?account=a%20b", "?account=" + strings.Repeat("a", 65)} {
		if code, _ := ask(s, "GET", "/v1/usage"+q, "Bearer s3cret"); code != 400 {
			t.Errorf("%q: %d", q, code)
		}
	}
	code, body := ask(s, "GET", "/v1/usage?account=acct-1", "Bearer s3cret")
	want := `{"metered":true,"bytes":120,"cap":5000,"periodStart":1796083200,"resetAt":1798761600}`
	if code != 200 || body != want {
		t.Fatalf("%d %s, want %s", code, body, want)
	}
}
