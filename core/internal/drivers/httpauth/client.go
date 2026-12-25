package httpauth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
)

// DefaultTimeout bounds every device HTTP request when the Target has no client.
const DefaultTimeout = 5 * time.Second

// MaxBody caps how much of a device response is read (XML, text or JPEG).
const MaxBody = 16 << 20

// Client returns an http.Client for t that answers Digest and Basic challenges
// with t.Creds. A client given in t keeps its timeout, jar and redirect policy;
// only its transport is wrapped.
func Client(t drivers.Target) *http.Client {
	var c http.Client
	if t.Client != nil {
		c = *t.Client
	} else {
		c.Timeout = DefaultTimeout
		if t.Timeout > 0 {
			c.Timeout = t.Timeout
		}
	}
	c.Transport = New(traceTransport{c.Transport}, t.Creds.Username, t.Creds.Password)
	// Never follow a redirect to another host with our credentials.
	if c.CheckRedirect == nil {
		c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) > 0 && req.URL.Host != via[0].URL.Host {
				return http.ErrUseLastResponse
			}
			if len(via) >= 5 {
				return http.ErrUseLastResponse
			}
			return nil
		}
	}
	return &c
}

// BaseURL returns scheme://host:port for t, using defaultPort when t.Port is 0
// (443 is used instead of 80 for HTTPS).
func BaseURL(t drivers.Target, defaultPort int) string {
	scheme := "http"
	if t.HTTPS {
		scheme = "https"
		if defaultPort == 80 {
			defaultPort = 443
		}
	}
	port := t.Port
	if port == 0 {
		port = defaultPort
	}
	return scheme + "://" + net.JoinHostPort(t.Host, strconv.Itoa(port))
}

// Response is a fully read device response.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// Do sends req and reads the whole body (up to MaxBody). Network failures and
// timeouts become drivers.ErrUnreachable; a cancelled context is returned as is.
func Do(c *http.Client, req *http.Request) (*Response, error) {
	resp, err := c.Do(req)
	if err != nil {
		return nil, NetError(req.Context(), err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody))
	if err != nil {
		return nil, NetError(req.Context(), err)
	}
	return &Response{Status: resp.StatusCode, Header: resp.Header, Body: body}, nil
}

// Get is Do for a GET of url.
func Get(ctx context.Context, c *http.Client, url string) (*Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	return Do(c, req)
}

// NetError maps a transport error. The message keeps only the error class, so
// no URL ends up in logs.
func NetError(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); errors.Is(ctxErr, context.Canceled) {
		return ctxErr
	}
	var ne net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return fmt.Errorf("%w: timeout", drivers.ErrUnreachable)
	default:
		var oe *net.OpError
		if errors.As(err, &oe) {
			return fmt.Errorf("%w: %s", drivers.ErrUnreachable, oe.Err)
		}
		return fmt.Errorf("%w: connection failed", drivers.ErrUnreachable)
	}
}
