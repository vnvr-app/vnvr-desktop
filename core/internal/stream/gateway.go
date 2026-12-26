package stream

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// DefaultTicketTTL is how long a ticket's token may wait before first use.
const DefaultTicketTTL = 60 * time.Second

// Origins of the Tauri 2 webview (macOS/Linux and Windows).
var tauriOrigins = []string{"tauri://localhost", "http://tauri.localhost"}

// GatewayOptions configures an HTTPGateway.
type GatewayOptions struct {
	// DevOrigin is an extra allowed browser origin, e.g. the Vite dev server
	// "http://localhost:1420". Empty in release builds.
	DevOrigin string
	// Logger defaults to slog.Default().
	Logger *slog.Logger
	// Now is the clock, for tests. Defaults to time.Now.
	Now func() time.Time
}

// HTTPGateway is the media gateway on 127.0.0.1. It implements Gateway.
type HTTPGateway struct {
	up      Upstream
	log     *slog.Logger
	now     func() time.Time
	origins map[string]bool
	ln      net.Listener
	srv     *http.Server
	relay   *relay
	tr      *http.Transport

	mu     sync.Mutex
	tracks map[string]*track
	files  map[string]fileTicket // token -> file, for ServeFile
}

var _ Gateway = (*HTTPGateway)(nil)

type track struct {
	id      string
	stream  string
	token   string
	expires time.Time
	used    bool
	ctx     context.Context // cancelled by Close: ends a proxied WebSocket
	cancel  context.CancelFunc
	src     MSEOpener // set for a track served from elsewhere (remote access)
}

// MSEOpener opens a stream for the codecs the player offers.
type MSEOpener func(ctx context.Context, codecs string) (MSEStream, error)

// SourceGateway serves tracks that do not come from go2rtc: the webview
// plays them with the same MSE WebSocket protocol. *HTTPGateway implements it.
type SourceGateway interface {
	Gateway
	IssueSource(open MSEOpener, ttl time.Duration) (Ticket, error)
}

var _ SourceGateway = (*HTTPGateway)(nil)

// IssueSource is Issue for a track whose stream open provides. The ticket
// has no WebRTC URL.
func (g *HTTPGateway) IssueSource(open MSEOpener, ttl time.Duration) (Ticket, error) {
	t, err := g.Issue("remote", ttl)
	if err != nil {
		return t, err
	}
	g.mu.Lock()
	if tr := g.tracks[t.TrackID]; tr != nil {
		tr.src = open
	}
	g.mu.Unlock()
	t.WebRTCURL = ""
	return t, nil
}

// NewGateway listens on 127.0.0.1 with a random port and starts serving.
func NewGateway(up Upstream, opts GatewayOptions) (*HTTPGateway, error) {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	origins := map[string]bool{}
	for _, o := range tauriOrigins {
		origins[o] = true
	}
	if opts.DevOrigin != "" {
		origins[strings.TrimRight(opts.DevOrigin, "/")] = true
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	g := &HTTPGateway{
		up:      up,
		log:     opts.Logger.With("component", "gateway"),
		now:     opts.Now,
		origins: origins,
		ln:      ln,
		tr:      loopbackTransport(),
		tracks:  map[string]*track{},
		files:   map[string]fileTicket{},
	}
	g.relay, err = newRelay(func() (string, error) {
		ep, err := up.Endpoint()
		return ep.WebRTCAddr, err
	}, g.log)
	if err != nil {
		ln.Close()
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/webrtc/{track}", g.handleWebRTC)
	mux.HandleFunc("/mse/{track}", g.handleMSE)
	mux.HandleFunc("/file/{token}", g.handleFile)
	g.srv = &http.Server{
		Handler:           g.guard(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ErrorLog:          nil,
	}
	go func() { _ = g.srv.Serve(ln) }()
	return g, nil
}

// Addr is the 127.0.0.1:port the gateway listens on.
func (g *HTTPGateway) Addr() string { return g.ln.Addr().String() }

// Shutdown stops serving and ends every session.
func (g *HTTPGateway) Shutdown(ctx context.Context) error {
	g.mu.Lock()
	for id, t := range g.tracks {
		t.cancel()
		delete(g.tracks, id)
	}
	g.mu.Unlock()
	g.relay.close()
	err := g.srv.Shutdown(ctx)
	if err != nil {
		_ = g.srv.Close()
	}
	return err
}

// Issue creates a single-use ticket bound to one stream. ttl <= 0 means
// DefaultTicketTTL.
func (g *HTTPGateway) Issue(streamName string, ttl time.Duration) (Ticket, error) {
	if err := validName(streamName); err != nil {
		return Ticket{}, err
	}
	if ttl <= 0 {
		ttl = DefaultTicketTTL
	}
	now := g.now()
	t := &track{
		id:      randomHex(12),
		stream:  streamName,
		token:   randomToken(),
		expires: now.Add(ttl),
	}
	t.ctx, t.cancel = context.WithCancel(context.Background())

	g.mu.Lock()
	// Forget tickets that were never used and have expired.
	for id, old := range g.tracks {
		if !old.used && now.After(old.expires) {
			old.cancel()
			delete(g.tracks, id)
		}
	}
	g.tracks[t.id] = t
	g.mu.Unlock()

	base := g.Addr()
	return Ticket{
		TrackID:   t.id,
		WebRTCURL: "http://" + base + "/webrtc/" + t.id,
		MSEURL:    "ws://" + base + "/mse/" + t.id,
		Token:     t.token,
		ExpiresAt: t.expires,
	}, nil
}

// Close ends the playback session of a track and invalidates its token.
func (g *HTTPGateway) Close(trackID string) {
	g.mu.Lock()
	t := g.tracks[trackID]
	delete(g.tracks, trackID)
	g.mu.Unlock()
	if t != nil {
		t.cancel()
	}
	g.relay.drop(trackID)
}

func randomToken() string {
	b := make([]byte, 32)
	if _, err := randRead(b); err != nil {
		panic("stream: crypto/rand failed: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

var errTicket = errors.New("invalid or expired token")

// redeem checks a token for a track and marks it used. Every failure looks
// the same to the caller.
func (g *HTTPGateway) redeem(trackID, token string) (*track, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	t := g.tracks[trackID]
	if t == nil || token == "" {
		return nil, errTicket
	}
	if subtle.ConstantTimeCompare([]byte(t.token), []byte(token)) != 1 {
		return nil, errTicket
	}
	if t.used || g.now().After(t.expires) {
		return nil, errTicket
	}
	t.used = true
	return t, nil
}

func (g *HTTPGateway) live(t *track) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.tracks[t.id] == t
}

// guard enforces the Host header (DNS rebinding) and the origin allow-list,
// and answers CORS preflights.
func (g *HTTPGateway) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != g.Addr() {
			g.refused(r, "host")
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		origin := r.Header.Get("Origin")
		if origin != "" {
			if !g.origins[origin] {
				g.refused(r, "origin")
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Add("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			if origin == "" || !strings.HasPrefix(r.URL.Path, "/webrtc/") {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			h := w.Header()
			h.Set("Access-Control-Allow-Methods", "POST")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			h.Set("Access-Control-Max-Age", "600")
			if r.Header.Get("Access-Control-Request-Private-Network") == "true" {
				h.Set("Access-Control-Allow-Private-Network", "true")
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// refused logs a request the guard turned away: a user's video that never
// shows is otherwise silent here. Only the first part of the path: the rest of
// a file URL is its token.
func (g *HTTPGateway) refused(r *http.Request, why string) {
	kind, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	g.log.Warn("gateway refused a request", "why", why, "kind", kind, "origin", r.Header.Get("Origin"), "host", r.Host)
}

const maxSDP = 64 << 10

// handleWebRTC takes an SDP offer (WHEP-like) and returns go2rtc's answer
// with the relay as the only ICE candidate.
func (g *HTTPGateway) handleWebRTC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST, OPTIONS")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		http.Error(w, errTicket.Error(), http.StatusUnauthorized)
		return
	}
	t, err := g.redeem(r.PathValue("track"), strings.TrimSpace(token))
	if err != nil || t.src != nil {
		http.Error(w, errTicket.Error(), http.StatusUnauthorized)
		return
	}
	offer, err := io.ReadAll(io.LimitReader(r.Body, maxSDP+1))
	if err != nil || len(offer) == 0 || len(offer) > maxSDP {
		http.Error(w, "bad offer", http.StatusBadRequest)
		return
	}
	ep, err := g.up.Endpoint()
	if err != nil {
		http.Error(w, "media server not running", http.StatusServiceUnavailable)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	u := ep.APIURL + "/api/webrtc?" + url.Values{"src": {t.stream}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader(stripCandidates(string(offer))))
	if err != nil {
		http.Error(w, "bad offer", http.StatusBadRequest)
		return
	}
	req.Header.Set("Content-Type", "application/sdp")
	req.SetBasicAuth(ep.Username, ep.Password)
	resp, err := (&http.Client{Transport: g.tr}).Do(req)
	if err != nil {
		g.log.Warn("webrtc upstream failed", "track", t.id)
		http.Error(w, "media server error", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxSDP))
	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated:
	case http.StatusNotFound:
		http.Error(w, "stream not found", http.StatusNotFound)
		return
	default:
		g.log.Warn("webrtc upstream refused", "track", t.id, "status", resp.StatusCode, "err", firstLine(body))
		http.Error(w, "media server error", http.StatusBadGateway)
		return
	}
	answer, ufrags, err := rewriteAnswer(string(body), g.relay.port())
	if err != nil {
		http.Error(w, "media server error", http.StatusBadGateway)
		return
	}
	if !g.live(t) {
		// Closed while negotiating.
		http.Error(w, errTicket.Error(), http.StatusUnauthorized)
		return
	}
	g.relay.allow(t.id, ufrags)
	if !g.live(t) {
		g.relay.drop(t.id)
		http.Error(w, errTicket.Error(), http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/sdp")
	w.WriteHeader(http.StatusCreated)
	_, _ = io.WriteString(w, answer)
}

// handleMSE proxies a WebSocket to go2rtc's /api/ws for the ticket's stream.
// The webview then speaks go2rtc's MSE protocol over it.
func (g *HTTPGateway) handleMSE(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		http.Error(w, "websocket required", http.StatusBadRequest)
		return
	}
	t, err := g.redeem(r.PathValue("track"), r.URL.Query().Get("token"))
	if err != nil {
		g.log.Warn("player refused: invalid or expired ticket", "track", r.PathValue("track"))
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}
	g.log.Info("player connected", "track", t.id)
	if t.src != nil {
		g.serveSource(w, r, t)
		return
	}
	ep, err := g.up.Endpoint()
	if err != nil {
		http.Error(w, "media server not running", http.StatusServiceUnavailable)
		return
	}
	target, err := url.Parse(ep.APIURL)
	if err != nil {
		http.Error(w, "media server error", http.StatusBadGateway)
		return
	}
	rp := &httputil.ReverseProxy{
		Transport: g.tr,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = target.Scheme
			pr.Out.URL.Host = target.Host
			pr.Out.URL.Path = "/api/ws"
			pr.Out.URL.RawPath = ""
			pr.Out.URL.RawQuery = url.Values{"src": {t.stream}}.Encode()
			pr.Out.Host = target.Host
			// Nothing from the webview reaches go2rtc but the WebSocket
			// handshake itself.
			for _, h := range []string{"Origin", "Cookie", "Authorization", "Referer"} {
				pr.Out.Header.Del(h)
			}
			pr.Out.SetBasicAuth(ep.Username, ep.Password)
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			g.log.Warn("video engine did not take the player", "track", t.id)
			http.Error(w, "media server error", http.StatusBadGateway)
		},
		ErrorLog: nil,
	}
	// Close(trackID) cancels t.ctx; ReverseProxy then closes the upgraded
	// connection to go2rtc, which ends the copy to the webview.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(t.ctx, cancel)
	defer stop()
	if !g.live(t) {
		http.Error(w, errTicket.Error(), http.StatusUnauthorized)
		return
	}
	rp.ServeHTTP(w, r.WithContext(ctx))
}

type fileTicket struct {
	path    string
	expires time.Time
}

// ServeFile implements FileServer.
func (g *HTTPGateway) ServeFile(path string, ttl time.Duration) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("stream: file path must be absolute")
	}
	if ttl <= 0 {
		ttl = time.Hour
	}
	now := g.now()
	tok := randomToken()
	g.mu.Lock()
	for k, f := range g.files {
		if now.After(f.expires) {
			delete(g.files, k)
		}
	}
	g.files[tok] = fileTicket{path: path, expires: now.Add(ttl)}
	g.mu.Unlock()
	return "http://" + g.Addr() + "/file/" + tok, nil
}

func (g *HTTPGateway) handleFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tok := r.PathValue("token")
	g.mu.Lock()
	var ft fileTicket
	ok := false
	for k, f := range g.files {
		if subtle.ConstantTimeCompare([]byte(k), []byte(tok)) == 1 {
			ft, ok = f, true
			break
		}
	}
	g.mu.Unlock()
	if !ok || g.now().After(ft.expires) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	f, err := os.Open(ft.path)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", fi.ModTime(), f)
}
