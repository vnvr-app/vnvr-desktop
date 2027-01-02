package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// The webhook provider POSTs one JSON document per alert to an address the
// user chooses (an automation tool, a chat bridge, their own server). The
// address may hold a secret (many services put the key in the path), so it
// lives in the vault and never appears in errors or logs.

const (
	// SignatureHeader carries "sha256=<hex HMAC-SHA256 of the body>" when a
	// secret is set.
	SignatureHeader = "X-VNVR-Signature"
	maxWebhookURL   = 2048
	minSecret       = 8
	maxSecret       = 256
)

// WebhookPayload is the body of every webhook call.
type WebhookPayload struct {
	Type    string         `json:"type"` // "vnvr.alert", "vnvr.alert.over", "vnvr.scan", "vnvr.person", "vnvr.vehicle", "vnvr.scenario", "vnvr.outage" or "vnvr.test"
	Version int            `json:"version"`
	Event   *WebhookEvent  `json:"event,omitempty"`
	Scan    *WebhookScan   `json:"scan,omitempty"`
	Person  *WebhookPerson `json:"person,omitempty"`
	// Vehicle is set for "vnvr.vehicle".
	Vehicle *WebhookVehicle `json:"vehicle,omitempty"`
	// Scenario is set for "vnvr.scenario".
	Scenario *WebhookScenario `json:"scenario,omitempty"`
	// Outage is set for "vnvr.outage".
	Outage *WebhookOutage `json:"outage,omitempty"`
	Text   string         `json:"text"`
	// Picture is the event's JPEG, base64, when it has one.
	Picture string `json:"picture,omitempty"`
}

// WebhookOutage tells what was lost or is back ("vnvr.outage").
type WebhookOutage struct {
	// State is "lost", "back", "unstable" or "steady".
	State string              `json:"state"`
	Items []WebhookOutageItem `json:"items"`
}

// WebhookOutageItem is one thing of a WebhookOutage.
type WebhookOutageItem struct {
	// Kind is "device", "camera", "recording", "diskFull", "diskAway" or "vnvr".
	Kind       string     `json:"kind"`
	DeviceID   string     `json:"deviceId,omitempty"`
	DeviceName string     `json:"deviceName,omitempty"`
	Channel    int        `json:"channel,omitempty"`
	Camera     string     `json:"camera,omitempty"`
	Start      time.Time  `json:"start"`
	End        *time.Time `json:"end,omitempty"`
}

// WebhookScenario describes what a scenario tells another system
// ("vnvr.scenario").
type WebhookScenario struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	DeviceID string    `json:"deviceId"`
	Channel  int       `json:"channel"`
	Camera   string    `json:"camera"`
	At       time.Time `json:"at"`
	// Speak is set when Text is to be read aloud on a speaker, Volume in
	// percent.
	Speak  bool `json:"speak,omitempty"`
	Volume int  `json:"volume,omitempty"`
}

// WebhookPerson describes somebody recognised ("vnvr.person").
type WebhookPerson struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	DeviceID   string    `json:"deviceId"`
	DeviceName string    `json:"deviceName"`
	Channel    int       `json:"channel"`
	Camera     string    `json:"camera"`
	At         time.Time `json:"at"`
	Test       bool      `json:"test,omitempty"`
}

// WebhookVehicle describes a pass through a gate ("vnvr.vehicle").
type WebhookVehicle struct {
	Event      string    `json:"event"` // "in", "out" or "overstay"
	Unknown    bool      `json:"unknown,omitempty"`
	Gate       string    `json:"gate"`
	Plate      string    `json:"plate"`
	Name       string    `json:"name,omitempty"`
	DeviceID   string    `json:"deviceId"`
	DeviceName string    `json:"deviceName"`
	Channel    int       `json:"channel"`
	Camera     string    `json:"camera"`
	At         time.Time `json:"at"`
}

// WebhookScan describes a finished Playback AI scan ("vnvr.scan").
type WebhookScan struct {
	JobID   string    `json:"jobId"`
	Failed  bool      `json:"failed"`
	Found   int       `json:"found"`
	Cameras int       `json:"cameras"`
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
}

// WebhookEvent describes the event of an alert.
type WebhookEvent struct {
	ID         int64           `json:"id"`
	Kind       model.EventKind `json:"kind"`
	Source     string          `json:"source"` // "ai" or "device"
	DeviceID   string          `json:"deviceId"`
	DeviceName string          `json:"deviceName"`
	Channel    int             `json:"channel"`
	Camera     string          `json:"camera,omitempty"`
	Start      time.Time       `json:"start"`
	// End is set for lost video and a covered camera once it is over.
	End *time.Time `json:"end,omitempty"`
	// Raw is the vendor's code, or the rule type of a violation.
	Raw string `json:"raw,omitempty"`
	// Held > 0: a summary of that many violation alerts the hourly budget
	// held back (this event is the last of them).
	Held int `json:"held,omitempty"`
}

// ValidWebhookURL reports whether s is an http(s) address with a host.
func ValidWebhookURL(s string) bool {
	if len(s) > maxWebhookURL {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil
}

// MaskURL shows the scheme and host only: "https://hooks.example.com/…".
func MaskURL(s string) string {
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "••••"
	}
	out := u.Scheme + "://" + u.Host
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
		out += "/…"
	}
	return out
}

// Webhook posts payloads.
type Webhook struct {
	HTTP *http.Client
}

type patient struct{}

// Patient lets a post take until ctx ends, for a time limit of the user's own.
func Patient(ctx context.Context) context.Context { return context.WithValue(ctx, patient{}, true) }

func (w *Webhook) client(ctx context.Context) *http.Client {
	if w.HTTP != nil {
		return w.HTTP
	}
	if _, ends := ctx.Deadline(); ends && ctx.Value(patient{}) != nil {
		return &http.Client{}
	}
	return &http.Client{Timeout: 20 * time.Second}
}

// Sign is the value of SignatureHeader for body.
func Sign(secret string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// Post sends p to address, signed with secret when it is not empty. Any 2xx
// is success; 429 is a *RateLimitError, other answers an *APIError.
func (w *Webhook) Post(ctx context.Context, address, secret string, p WebhookPayload) error {
	body, err := json.Marshal(p)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return errors.New("notify: cannot build the webhook request") // the address may hold a secret
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "VNVR")
	if secret != "" {
		req.Header.Set(SignatureHeader, Sign(secret, body))
	}
	resp, err := w.client(ctx).Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("%w: %v", ErrNetwork, ctx.Err())
		}
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // drop the address
		}
		return fmt.Errorf("%w: %v", ErrNetwork, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusTooManyRequests:
		after := 5 * time.Second
		if s, err := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After"))); err == nil && s > 0 {
			after = time.Duration(s) * time.Second
		}
		return &RateLimitError{RetryAfter: after}
	}
	return &APIError{Status: resp.StatusCode, Description: http.StatusText(resp.StatusCode)}
}
