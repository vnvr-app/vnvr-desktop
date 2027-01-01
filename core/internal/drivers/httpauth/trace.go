package httpauth

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/diag"
)

// traceTransport records each device HTTP exchange for the diagnostics report
// (diag.Trace of the request) and logs it at debug level: method, host, path,
// status, whether an Authorization header was sent, and the time taken. It
// never logs headers, query strings or bodies.
type traceTransport struct{ base http.RoundTripper }

func (t traceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	trace := diag.From(req.Context())
	debug := slog.Default().Enabled(req.Context(), slog.LevelDebug)
	if trace == nil && !debug {
		return base.RoundTrip(req)
	}
	start := time.Now()
	resp, err := base.RoundTrip(req)
	ms := time.Since(start).Milliseconds()
	if trace != nil {
		try := diag.Try{Proto: "http", Method: req.Method, Path: diag.PathPattern(req.URL.RequestURI()),
			Sent: diag.Scheme(req.Header.Get("Authorization")), MS: ms}
		if err != nil {
			try.Error = diag.Class(NetError(req.Context(), err))
		} else {
			try.Status = resp.StatusCode
			try.Offered = diag.Offered(resp.Header.Values("WWW-Authenticate"))
			try.Server = diag.Server(resp.Header.Get("Server"))
			try.Codes = diag.Codes(peek(resp))
			if to, err := resp.Location(); err == nil && resp.StatusCode/100 == 3 && (to.Scheme == "http" || to.Scheme == "https") {
				// Where to, without the address.
				try.Codes = append(try.Codes, "redirect to "+to.Scheme)
			}
		}
		trace.Add(req.Context(), try)
	}
	if debug {
		attrs := []any{"method", req.Method, "host", req.URL.Host, "path", req.URL.Path,
			"auth", req.Header.Get("Authorization") != "", "ms", ms}
		if err != nil {
			attrs = append(attrs, "err", err.Error())
		} else {
			attrs = append(attrs, "status", resp.StatusCode)
		}
		slog.Default().Log(context.Background(), slog.LevelDebug, "device http", attrs...)
	}
	return resp, err
}

// peek reads the start of an error answer (devices also send errors in short
// 200 bodies) and puts it back. Streams and pictures are left alone.
func peek(resp *http.Response) []byte {
	if resp.StatusCode < 400 && (resp.ContentLength <= 0 || resp.ContentLength > 4096) {
		return nil
	}
	head, err := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	var rest io.Reader = resp.Body
	if err != nil {
		rest = errReader{err}
	}
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(head), rest), resp.Body}
	return head
}
