package gate

// Webhooks of a gate: each entry, exit and
// visit closed by hand is POSTed as JSON to the URL of the car park
// software, signed with HMAC-SHA256 of the body. Deliveries are queued in
// memory and retried 3 times (5 s, 30 s, 2 min); none is kept across a
// restart, and the gate's status says what failed.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Webhook events.
const (
	EventIn     = "in"
	EventOut    = "out"
	EventClosed = "closed"
	EventTest   = "test"
)

// Webhook is where a gate sends its passes.
type Webhook struct {
	Enabled bool   `json:"enabled"`
	URL     string `json:"url"`
	// Secret signs the body; write-only: the RPC never returns it, only
	// HasSecret. An empty Secret on a save keeps the one stored.
	Secret    string `json:"secret,omitempty"`
	HasSecret bool   `json:"hasSecret,omitempty"`
	// Events: in, out, closed (empty: all three).
	Events []string `json:"events,omitempty"`
	// Pictures adds the plate picture (JPEG, base64) to each pass.
	Pictures bool `json:"pictures,omitempty"`
}

// Wants reports whether the webhook sends event ev.
func (w *Webhook) Wants(ev string) bool {
	if w == nil || !w.Enabled || w.URL == "" {
		return false
	}
	if ev == EventTest || len(w.Events) == 0 {
		return true
	}
	for _, e := range w.Events {
		if e == ev {
			return true
		}
	}
	return false
}

// Check validates a webhook: an http(s) URL without credentials in it, at
// most 500 characters, a secret of 16–128 characters when one is given.
func (w *Webhook) Check() error {
	if w == nil {
		return nil
	}
	if w.Enabled || w.URL != "" {
		u, err := url.Parse(w.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || len(w.URL) > 500 || u.Fragment != "" {
			return fmt.Errorf("%w: webhook url", ErrInvalid)
		}
	}
	if w.Secret != "" && (len(w.Secret) < 16 || len(w.Secret) > 128) {
		return fmt.Errorf("%w: webhook secret", ErrInvalid)
	}
	seen := map[string]bool{}
	for _, e := range w.Events {
		if (e != EventIn && e != EventOut && e != EventClosed) || seen[e] {
			return fmt.Errorf("%w: webhook events", ErrInvalid)
		}
		seen[e] = true
	}
	return nil
}

// NewSecret makes a random secret (32 hex characters).
func NewSecret() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Sign is the X-VNVR-Signature header of body: "sha256=" and the hex HMAC.
func Sign(secret string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// WebhookStatus is what the last deliveries of a gate did.
type WebhookStatus struct {
	LastAt    time.Time `json:"lastAt,omitzero"`
	LastOK    bool      `json:"lastOk"`
	LastCode  int       `json:"lastCode,omitempty"`
	LastError string    `json:"lastError,omitempty"` // English
	Sent      int       `json:"sent"`
	Failed    int       `json:"failed"` // given up after the retries, or dropped
	Pending   int       `json:"pending"`
}

// Delivery is one POST.
type Delivery struct {
	GateID string
	ID     string
	Event  string
	URL    string
	Secret string
	Body   []byte
	try    int
}

// Result is the answer to one POST.
type Result struct {
	Code  int    `json:"code,omitempty"`
	Ms    int64  `json:"ms"`
	Error string `json:"error,omitempty"` // English
}

// Retries after the first attempt.
var retryAfter = []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute}

// MaxQueue is the most deliveries waiting; more drop the oldest.
const MaxQueue = 1000

// Sender delivers webhooks one at a time, in order.
type Sender struct {
	Client *http.Client

	mu      sync.Mutex
	queue   []Delivery
	status  map[string]*WebhookStatus
	wake    chan struct{}
	started bool
	closed  bool
	timers  map[*time.Timer]struct{}
}

func (s *Sender) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return &http.Client{
		Timeout: 8 * time.Second,
		// A redirect could carry the signed body elsewhere.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Status returns a gate's status (zero when none was sent).
func (s *Sender) Status(gateID string) WebhookStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.status[gateID]; st != nil {
		return *st
	}
	return WebhookStatus{}
}

func (s *Sender) st(gateID string) *WebhookStatus {
	if s.status == nil {
		s.status = map[string]*WebhookStatus{}
	}
	if s.status[gateID] == nil {
		s.status[gateID] = &WebhookStatus{}
	}
	return s.status[gateID]
}

// Enqueue queues a delivery and starts the worker on first use.
func (s *Sender) Enqueue(d Delivery) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if !s.started {
		s.started = true
		s.wake = make(chan struct{}, 1)
		s.timers = map[*time.Timer]struct{}{}
		go s.run()
	}
	if len(s.queue) >= MaxQueue {
		old := s.queue[0]
		s.queue = s.queue[1:]
		st := s.st(old.GateID)
		st.Failed++
		st.Pending--
	}
	s.queue = append(s.queue, d)
	if d.try == 0 {
		s.st(d.GateID).Pending++
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Close stops the worker; queued deliveries are dropped.
func (s *Sender) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	for t := range s.timers {
		t.Stop()
	}
	if s.wake != nil {
		close(s.wake)
	}
}

func (s *Sender) run() {
	for range s.wake {
		for {
			s.mu.Lock()
			if s.closed || len(s.queue) == 0 {
				s.mu.Unlock()
				break
			}
			d := s.queue[0]
			s.queue = s.queue[1:]
			s.mu.Unlock()
			s.attempt(d)
		}
	}
}

func (s *Sender) attempt(d Delivery) {
	r := s.Post(context.Background(), d)
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.st(d.GateID)
	st.LastAt, st.LastOK, st.LastCode, st.LastError = time.Now().UTC(), r.Error == "", r.Code, r.Error
	if r.Error == "" {
		st.Sent++
		st.Pending--
		return
	}
	if d.try >= len(retryAfter) || s.closed {
		st.Failed++
		st.Pending--
		return
	}
	wait := retryAfter[d.try]
	d.try++
	var t *time.Timer
	t = time.AfterFunc(wait, func() {
		s.mu.Lock()
		delete(s.timers, t)
		s.mu.Unlock()
		s.Enqueue(d)
	})
	s.timers[t] = struct{}{}
}

// Post sends one delivery now and says what came back.
func (s *Sender) Post(ctx context.Context, d Delivery) Result {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.URL, bytes.NewReader(d.Body))
	if err != nil {
		return Result{Error: "The webhook address is not valid"}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "VNVR-webhook/1")
	req.Header.Set("X-VNVR-Event", d.Event)
	req.Header.Set("X-VNVR-Delivery", d.ID)
	if d.Secret != "" {
		req.Header.Set("X-VNVR-Signature", Sign(d.Secret, d.Body))
	}
	resp, err := s.client().Do(req)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) && ue.Timeout() {
			return Result{Ms: ms, Error: "The receiving program did not answer in time"}
		}
		return Result{Ms: ms, Error: "Could not reach the webhook address"}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return Result{Code: resp.StatusCode, Ms: ms, Error: "The receiving program answered with an error"}
	}
	return Result{Code: resp.StatusCode, Ms: ms}
}

// redact returns w without its secret, for answers to the UI.
func (w *Webhook) redact() *Webhook {
	if w == nil {
		return nil
	}
	c := *w
	c.HasSecret = c.Secret != ""
	c.Secret = ""
	return &c
}

// Redacted returns g without its webhook secret.
func (g Gate) Redacted() Gate {
	g.Webhook = g.Webhook.redact()
	return g
}

// trimEvents normalises the event list.
func (w *Webhook) normalise() {
	if w == nil {
		return
	}
	w.URL = strings.TrimSpace(w.URL)
}

// Payload is the JSON body of a webhook.
type Payload struct {
	Event    string         `json:"event"` // in, out, closed or test
	Delivery string         `json:"delivery"`
	SentAt   time.Time      `json:"sentAt"`
	Gate     PayloadGate    `json:"gate"`
	Visit    *PayloadVisit  `json:"visit,omitempty"`
	Status   *PayloadStatus `json:"status,omitempty"`
}

// PayloadGate names the gate.
type PayloadGate struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Capacity int    `json:"capacity,omitempty"`
}

// PayloadStatus is the gate's count after the pass.
type PayloadStatus struct {
	Inside int  `json:"inside"`
	Free   *int `json:"free,omitempty"`
}

// PayloadVisit is the visit the pass belongs to.
type PayloadVisit struct {
	ID         int64      `json:"id"`
	Plate      string     `json:"plate"`   // normalised; '' unreadable
	Display    string     `json:"display"` // as printed
	Class      string     `json:"class,omitempty"`
	Confidence string     `json:"confidence,omitempty"`
	Known      bool       `json:"known"` // on the vehicle list
	Vehicle    string     `json:"vehicle,omitempty"`
	Group      string     `json:"group,omitempty"`
	State      string     `json:"state"`
	InAt       *time.Time `json:"inAt,omitempty"`
	InCamera   string     `json:"inCamera,omitempty"`
	OutAt      *time.Time `json:"outAt,omitempty"`
	OutCamera  string     `json:"outCamera,omitempty"`
	Minutes    *int       `json:"minutes,omitempty"`
	Match      float64    `json:"match"`
	Note       string     `json:"note,omitempty"`
	PlateJPEG  string     `json:"plateJpeg,omitempty"` // base64, when the webhook asks for pictures
}

// VisitPayload fills a PayloadVisit; camera names a camera.
func VisitPayload(v Visit, display string, camera func(deviceID string, channel int) string) *PayloadVisit {
	p := &PayloadVisit{ID: v.ID, Plate: v.Plate, Display: display, Class: v.Class, Confidence: v.Confidence, Known: v.VehicleID != 0,
		Vehicle: v.VehicleName, Group: v.Group, State: v.State, Match: v.Match, Note: v.Note}
	if !v.InAt.IsZero() {
		t := v.InAt
		p.InAt, p.InCamera = &t, camera(v.InDevice, v.InChannel)
	}
	if !v.OutAt.IsZero() {
		t := v.OutAt
		p.OutAt = &t
		if v.OutDevice != "" {
			p.OutCamera = camera(v.OutDevice, v.OutChannel)
		}
	}
	if p.InAt != nil && p.OutAt != nil {
		m := int(p.OutAt.Sub(*p.InAt).Minutes())
		p.Minutes = &m
	}
	return p
}

// EventOf is the webhook event of a pass outcome ("" for none).
func EventOf(o Outcome) string {
	if o.Ignored {
		return ""
	}
	switch o.Visit.State {
	case StateInside:
		return EventIn
	case StateOut, StateExitOnly:
		return EventOut
	}
	return ""
}
