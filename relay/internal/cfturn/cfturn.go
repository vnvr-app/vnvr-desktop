// Package cfturn uses Cloudflare Realtime TURN as the relay's TURN service
// (docs/reference/relay-licence.md): it makes short-lived credentials for a
// session and reads back how many bytes each Hub used.
//
// Relayed video then never crosses the relay's own server. Cloudflare sees
// the IP addresses of both ends and encrypted packets, like any TURN server.
package cfturn

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/relay/internal/wire"
)

// Default endpoints.
const (
	DefaultAPI     = "https://rtc.live.cloudflare.com/v1/turn/keys"
	DefaultGraphQL = "https://api.cloudflare.com/client/v4/graphql"
)

// MaxTTL is the longest life Cloudflare allows. It cuts an allocation when
// its credentials expire, so a viewer left open reconnects this often.
const MaxTTL = 48 * time.Hour

// Reasons to use the relay's own TURN instead.
var (
	ErrPaused = errors.New("cloudflare turn: paused after an error")
	ErrBudget = errors.New("cloudflare turn: monthly budget used")
)

// Client makes TURN credentials. It is safe for concurrent use.
type Client struct {
	KeyID  string // TURN key ID
	Secret string // TURN key secret; never logged, never sent to a Hub or client
	TTL    time.Duration
	// Budget stops the use of Cloudflare for the rest of the month once
	// Used() reaches it (0 = none).
	Budget int64
	Used   func() int64
	// Pause is how long to stay away after an error (30 s), so an outage
	// does not delay every viewer by Timeout (3 s).
	Pause   time.Duration
	Timeout time.Duration
	API     string // DefaultAPI
	HTTP    *http.Client
	Logger  *slog.Logger
	Now     func() time.Time

	mu         sync.Mutex
	until      time.Time
	overBudget bool
}

func (c *Client) log() *slog.Logger {
	if c.Logger == nil {
		return slog.New(slog.DiscardHandler)
	}
	return c.Logger
}

func (c *Client) now() time.Time {
	if c.Now == nil {
		return time.Now()
	}
	return c.Now()
}

func (c *Client) blocked() error {
	over := c.Budget > 0 && c.Used != nil && c.Used() >= c.Budget
	c.mu.Lock()
	defer c.mu.Unlock()
	if over != c.overBudget {
		c.overBudget = over
		if over {
			c.log().Warn("Cloudflare TURN budget used; new sessions use this relay's own TURN until next month", "budget", c.Budget)
		} else {
			c.log().Info("Cloudflare TURN budget available again")
		}
	}
	if over {
		return ErrBudget
	}
	if c.now().Before(c.until) {
		return ErrPaused
	}
	return nil
}

// ICEServers returns STUN and TURN servers for one session of hub.
func (c *Client) ICEServers(ctx context.Context, hub string) ([]wire.ICEServer, error) {
	if err := c.blocked(); err != nil {
		return nil, err
	}
	ice, err := c.Generate(ctx, hub)
	if err != nil {
		pause := c.Pause
		if pause <= 0 {
			pause = 30 * time.Second
		}
		c.mu.Lock()
		c.until = c.now().Add(pause)
		c.mu.Unlock()
		c.log().Error("Cloudflare TURN failed; using this relay's own TURN", "err", err, "retry_in", pause)
	}
	return ice, err
}

// STUNURLs is Cloudflare's STUN, for answers without TURN. It needs no
// credentials and is free.
func (c *Client) STUNURLs() []string { return []string{"stun:stun.cloudflare.com:3478"} }

// Generate asks Cloudflare for credentials, whatever the budget or pause.
func (c *Client) Generate(ctx context.Context, hub string) ([]wire.ICEServer, error) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ttl := c.TTL
	if ttl <= 0 || ttl > MaxTTL {
		ttl = MaxTTL
	}
	api := c.API
	if api == "" {
		api = DefaultAPI
	}
	var out struct {
		ICEServers []struct {
			URLs       []string `json:"urls"`
			Username   string   `json:"username"`
			Credential string   `json:"credential"`
		} `json:"iceServers"`
	}
	err := post(ctx, c.HTTP, api+"/"+url.PathEscape(c.KeyID)+"/credentials/generate-ice-servers", c.Secret,
		map[string]any{"ttl": int(ttl / time.Second), "customIdentifier": hub}, &out)
	if err != nil {
		return nil, err
	}
	var ice []wire.ICEServer
	turn := false
	for _, s := range out.ICEServers {
		urls := pick(s.URLs)
		if len(urls) == 0 {
			continue
		}
		turn = turn || s.Username != "" && s.Credential != ""
		ice = append(ice, wire.ICEServer{URLs: urls, Username: s.Username, Credential: s.Credential})
	}
	if !turn {
		return nil, errors.New("the answer has no TURN server")
	}
	return ice, nil
}

// pick keeps one URL for STUN and for TURN over UDP, TCP and TLS. Cloudflare
// lists each on two ports, and every URL costs both ends an allocation and
// connect time. TLS uses 443, the port strict networks leave open.
func pick(urls []string) []string {
	best := map[string]string{}
	var order []string
	for _, u := range urls {
		scheme, rest, ok := strings.Cut(u, ":")
		if !ok || (scheme != "stun" && scheme != "turn" && scheme != "turns") {
			continue
		}
		host, query, _ := strings.Cut(rest, "?")
		kind := scheme + "?" + query
		if _, seen := best[kind]; !seen {
			order = append(order, kind)
			best[kind] = u
		} else if scheme == "turns" && strings.HasSuffix(host, ":443") {
			best[kind] = u
		}
	}
	out := make([]string, 0, len(order))
	for _, k := range order {
		out = append(out, best[k])
	}
	return out
}

// post sends JSON and decodes a 2xx JSON answer. Errors never carry the token.
func post(ctx context.Context, hc *http.Client, endpoint, token string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return errors.New("bad endpoint")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	if hc == nil {
		hc = http.DefaultClient
	}
	res, err := hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(out); err != nil {
		return fmt.Errorf("unreadable answer: %w", err)
	}
	return nil
}

var hexID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// ValidAccountID says whether s looks like a Cloudflare account ID.
func ValidAccountID(s string) bool { return hexID.MatchString(s) }

// ValidKeyID says whether s looks like a TURN key ID.
func ValidKeyID(s string) bool { return hexID.MatchString(s) }

// Meter reads bytes per Hub from Cloudflare's TURN analytics.
type Meter struct {
	AccountID string
	KeyID     string
	Token     string // API token with only "Account Analytics: Read"
	GraphQL   string // DefaultGraphQL
	HTTP      *http.Client
	Interval  time.Duration // 5 minutes
	// OnDay gets the day's totals so far, by Hub id; "" holds everything
	// that names no Hub.
	OnDay  func(day time.Time, totals map[string]int64)
	Logger *slog.Logger
	Now    func() time.Time
}

const maxRows = 10000

// Day returns the bytes sent to TURN clients on day (UTC), by Hub id.
func (m *Meter) Day(ctx context.Context, day time.Time) (map[string]int64, error) {
	if !ValidAccountID(m.AccountID) || !ValidKeyID(m.KeyID) {
		return nil, errors.New("bad account ID or key ID")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	d := day.UTC().Format(time.DateOnly)
	// Both IDs are checked hex and d is a date, so nothing needs escaping.
	q := fmt.Sprintf(`query { viewer { accounts(filter: {accountTag: "%s"}) { callsTurnUsageAdaptiveGroups(limit: %d, filter: {date_geq: "%s", date_leq: "%s", keyId: "%s"}, orderBy: [sum_egressBytes_DESC]) { dimensions { customIdentifier } sum { egressBytes } } } } }`,
		m.AccountID, maxRows, d, d, m.KeyID)
	endpoint := m.GraphQL
	if endpoint == "" {
		endpoint = DefaultGraphQL
	}
	var out struct {
		Data struct {
			Viewer struct {
				Accounts []struct {
					Groups []struct {
						Dimensions struct {
							ID string `json:"customIdentifier"`
						} `json:"dimensions"`
						Sum struct {
							Egress int64 `json:"egressBytes"`
						} `json:"sum"`
					} `json:"callsTurnUsageAdaptiveGroups"`
				} `json:"accounts"`
			} `json:"viewer"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := post(ctx, m.HTTP, endpoint, m.Token, map[string]string{"query": q}, &out); err != nil {
		return nil, err
	}
	if len(out.Errors) > 0 {
		return nil, fmt.Errorf("analytics: %s", out.Errors[0].Message)
	}
	if len(out.Data.Viewer.Accounts) == 0 {
		return nil, errors.New("analytics: the token cannot read this account")
	}
	totals := map[string]int64{}
	rows := 0
	for _, a := range out.Data.Viewer.Accounts {
		rows += len(a.Groups)
		for _, g := range a.Groups {
			id := g.Dimensions.ID
			if !wire.ValidID(id) {
				id = ""
			}
			totals[id] += g.Sum.Egress
		}
	}
	if rows >= maxRows && m.Logger != nil {
		m.Logger.Warn("Cloudflare TURN usage is incomplete: too many Hubs in one day", "rows", rows)
	}
	return totals, nil
}

// Poll reads yesterday (late data) and today.
func (m *Meter) Poll(ctx context.Context) error {
	now := time.Now()
	if m.Now != nil {
		now = m.Now()
	}
	for _, d := range []time.Time{now.UTC().AddDate(0, 0, -1), now.UTC()} {
		t, err := m.Day(ctx, d)
		if err != nil {
			return err
		}
		m.OnDay(d, t)
	}
	return nil
}

// Run polls until ctx ends.
func (m *Meter) Run(ctx context.Context) {
	log := m.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	every := m.Interval
	if every <= 0 {
		every = 5 * time.Minute
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for ok, first := false, true; ; first = false {
		err := m.Poll(ctx)
		if ctx.Err() != nil {
			return
		}
		switch {
		case err != nil && (ok || first):
			log.Warn("cannot read Cloudflare TURN usage; limits use the last known numbers", "err", err)
		case err == nil && !ok:
			log.Info("Cloudflare TURN usage is being read", "every", every)
		}
		ok = err == nil
		select {
		case <-t.C:
		case <-ctx.Done():
			return
		}
	}
}
