package gate

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestWebhookCheck(t *testing.T) {
	ok := []Webhook{
		{Enabled: true, URL: "https://park.example/vnvr"},
		{Enabled: true, URL: "http://192.168.1.20:8080/in", Secret: "0123456789abcdef", Events: []string{EventIn, EventOut}},
		{},
	}
	for _, w := range ok {
		if err := w.Check(); err != nil {
			t.Fatalf("%+v: %v", w, err)
		}
	}
	bad := []Webhook{
		{Enabled: true, URL: "ftp://x/y"},
		{Enabled: true, URL: "https://user:pw@park.example/"},
		{Enabled: true, URL: "park.example/x"},
		{Enabled: true, URL: "https://park.example/", Secret: "short"},
		{Enabled: true, URL: "https://park.example/", Events: []string{"in", "in"}},
		{Enabled: true, URL: "https://park.example/", Events: []string{"test"}},
	}
	for _, w := range bad {
		if err := w.Check(); err == nil {
			t.Fatalf("%+v: want an error", w)
		}
	}
	w := &Webhook{Enabled: true, URL: "https://x/", Events: []string{EventOut}}
	if w.Wants(EventIn) || !w.Wants(EventOut) || !w.Wants(EventTest) || (&Webhook{URL: "https://x/"}).Wants(EventIn) {
		t.Fatal("wants")
	}
	g := Gate{Webhook: &Webhook{Secret: "s3cret-s3cret-s3"}}
	if r := g.Redacted(); r.Webhook.Secret != "" || !r.Webhook.HasSecret || g.Webhook.Secret == "" {
		t.Fatalf("redacted %+v", r.Webhook)
	}
}

func TestSenderSignsAndRetries(t *testing.T) {
	old := retryAfter
	retryAfter = []time.Duration{10 * time.Millisecond, 10 * time.Millisecond}
	defer func() { retryAfter = old }()
	var mu sync.Mutex
	calls := 0
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		calls++
		if r.Header.Get("X-VNVR-Signature") != Sign("0123456789abcdef", b) || r.Header.Get("X-VNVR-Event") != "in" {
			t.Errorf("headers %v", r.Header)
		}
		got = append(got, string(b))
		if calls == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()
	s := &Sender{}
	defer s.Close()
	s.Enqueue(Delivery{GateID: "g", ID: "d1", Event: "in", URL: srv.URL, Secret: "0123456789abcdef", Body: []byte(`{"event":"in"}`)})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if st := s.Status("g"); st.Sent == 1 {
			if st.Pending != 0 || st.Failed != 0 || !st.LastOK {
				t.Fatalf("status %+v", st)
			}
			mu.Lock()
			defer mu.Unlock()
			if calls != 2 || got[1] != `{"event":"in"}` {
				t.Fatalf("calls %d %v", calls, got)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("not delivered: %+v", s.Status("g"))
}

func TestSenderGivesUp(t *testing.T) {
	old := retryAfter
	retryAfter = []time.Duration{5 * time.Millisecond}
	defer func() { retryAfter = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://elsewhere.example/", http.StatusFound)
	}))
	defer srv.Close()
	s := &Sender{}
	defer s.Close()
	r := s.Post(context.Background(), Delivery{URL: srv.URL, Body: []byte(`{}`)})
	if r.Code != http.StatusFound || r.Error == "" {
		t.Fatalf("a redirect is not followed: %+v", r)
	}
	s.Enqueue(Delivery{GateID: "g", URL: srv.URL, Body: []byte(`{}`)})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if st := s.Status("g"); st.Failed == 1 {
			if st.Pending != 0 || st.LastOK || st.LastCode != http.StatusFound {
				t.Fatalf("status %+v", st)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("not given up: %+v", s.Status("g"))
}

func TestPayloadOfAVisit(t *testing.T) {
	in := time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC)
	v := Visit{ID: 9, Plate: "51F12345", VehicleID: 3, VehicleName: "Xe 05", State: StateOut, InAt: in, InDevice: "d", InChannel: 1,
		OutAt: in.Add(95 * time.Minute), OutDevice: "d", OutChannel: 8, Match: 0.3}
	p := VisitPayload(v, "51F-123.45", func(_ string, ch int) string { return map[int]string{1: "Cổng vào", 8: "Cổng ra"}[ch] })
	b, _ := json.Marshal(p)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if m["minutes"] != 95.0 || m["inCamera"] != "Cổng vào" || m["outCamera"] != "Cổng ra" || m["known"] != true || m["display"] != "51F-123.45" {
		t.Fatalf("payload %s", b)
	}
	if EventOf(Outcome{Visit: v}) != EventOut || EventOf(Outcome{Visit: Visit{State: StateInside}}) != EventIn || EventOf(Outcome{Ignored: true, Visit: v}) != "" ||
		EventOf(Outcome{Visit: Visit{State: StateMissedExit}}) != "" {
		t.Fatal("events")
	}
}
