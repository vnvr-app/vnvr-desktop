// Package cfturn makes short-lived TURN credentials with the owner's own
// Cloudflare Realtime TURN key (docs/reference/hub-protocol.md, "The owner's
// own TURN"). The relay has the same for VNVR's key (relay/internal/cfturn).
//
// Cloudflare sees the IP addresses of both ends, times and volume, and
// encrypted packets, like any TURN server.
package cfturn

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
)

// DefaultAPI is Cloudflare's credential endpoint.
const DefaultAPI = "https://rtc.live.cloudflare.com/v1/turn/keys"

// TTL is how long credentials last. Cloudflare cuts a relayed session when
// its credentials expire; the viewer then connects again.
const TTL = 24 * time.Hour

// Errors of Generate. They never carry the token.
var (
	ErrRefused     = errors.New("cloudflare turn: the key was refused")
	ErrUnreachable = errors.New("cloudflare turn: no usable answer")
)

var keyID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// ValidKeyID says whether s looks like a TURN key ID.
func ValidKeyID(s string) bool { return keyID.MatchString(s) }

// Client asks Cloudflare for credentials. The zero value works.
type Client struct {
	API     string        // DefaultAPI
	Timeout time.Duration // 3 s
	HTTP    *http.Client
}

// Generate returns the STUN and TURN servers for one session.
func (c *Client) Generate(ctx context.Context, key, token string) ([]proto.ICEServer, error) {
	timeout, api, hc := c.Timeout, c.API, c.HTTP
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	if api == "" {
		api = DefaultAPI
	}
	if hc == nil {
		// The token goes to Cloudflare only: a redirect is not followed.
		hc = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	body, _ := json.Marshal(map[string]int{"ttl": int(TTL / time.Second)})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, api+"/"+url.PathEscape(key)+"/credentials/generate-ice-servers", bytes.NewReader(body))
	if err != nil {
		return nil, ErrUnreachable
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := hc.Do(req)
	if err != nil {
		return nil, ErrUnreachable
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusUnauthorized ||
		res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusNotFound:
		return nil, ErrRefused
	case res.StatusCode/100 != 2:
		return nil, ErrUnreachable
	}
	var out struct {
		ICEServers []proto.ICEServer `json:"iceServers"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&out) != nil {
		return nil, ErrUnreachable
	}
	var ice []proto.ICEServer
	turn := false
	for _, s := range out.ICEServers {
		s.URLs = pick(s.URLs)
		if len(s.URLs) == 0 {
			continue
		}
		turn = turn || s.Username != "" && s.Credential != ""
		ice = append(ice, s)
	}
	if !turn {
		return nil, ErrUnreachable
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
