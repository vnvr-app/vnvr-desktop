// Package web is the web interface of a vnvr-core that runs without a desktop
// app (`--web`): the interface's files, sign-in, the local JSON-RPC API over a
// WebSocket, and the media gateway and saved files behind the same sign-in.
// See docs/reference/server.md.
package web

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/net/netutil"

	"github.com/vnvr-app/vnvr-desktop/core/internal/audit"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// bodyTimeout is how long a request body may take; tests shorten it.
var bodyTimeout = 10 * time.Second

const (
	cookieName = "vnvr_session"
	maxBody    = 4 << 10
	maxConns   = 512
	// maxPerAddress leaves room for a wall of players from one browser and
	// keeps one machine from taking every connection.
	maxPerAddress = 128
	// mediaCheck is how often an open player's session is looked at again.
	mediaCheck = 5 * time.Second
	// downloadMethod names the confirmation asked for before a file that holds
	// secrets is downloaded.
	downloadMethod = "file.download"
)

// Options configures the web interface.
type Options struct {
	Addr    string // listen address, e.g. ":8480"
	DataDir string
	Version string
	Logger  *slog.Logger
	// CertFile and KeyFile replace the self-signed certificate.
	CertFile, KeyFile string
	// PlainHTTP serves without TLS, for a reverse proxy: only this computer
	// and TrustedProxies may connect.
	PlainHTTP      bool
	TrustedProxies []netip.Prefix
	// Hosts are more names this server is reached by (the Host header).
	Hosts []string
	// Allow are more client networks besides the private ones.
	Allow []netip.Prefix
	// RPC serves the API; MediaAddr is the media gateway on 127.0.0.1 ("" when
	// there is none).
	RPC       *rpc.Server
	MediaAddr string
	// Roots are the folders a browser may name (recordings, backups) and
	// download from. None may hold the data directory.
	Roots  []string
	Assets fs.FS // the built interface; nil: none
	Audit  func(ctx context.Context, actor rpc.Actor, kind, target string, detail map[string]any)
	Now    func() time.Time
}

// Server is a running web interface.
type Server struct {
	uploading  sync.Mutex // one upload at a time
	o          Options
	log        *slog.Logger
	auth       *auth
	cert       tls.Certificate
	ln         net.Listener
	http       *http.Server
	hosts      map[string]bool
	mediaTr    *http.Transport
	mediaBufs  httputil.BufferPool
}

// [VERIFIED-GOLDEN: vnvr-vm-media-proxy | 2026-12-31 | DO NOT MODIFY UNLESS TARGETED]
type mediaBufferPool struct {
	pool sync.Pool
}

func (p *mediaBufferPool) Get() []byte {
	if b, ok := p.pool.Get().(*[]byte); ok {
		return *b
	}
	b := make([]byte, 64<<10)
	return b
}

func (p *mediaBufferPool) Put(b []byte) {
	if cap(b) >= 64<<10 {
		b = b[:64<<10]
		p.pool.Put(&b)
	}
}

func newLoopbackMediaTransport() *http.Transport {
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	return &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := dialer.DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			if tc, ok := conn.(*net.TCPConn); ok {
				_ = tc.SetNoDelay(true)
			}
			return conn, nil
		},
		MaxIdleConns:        128,
		MaxIdleConnsPerHost: 64,
		IdleConnTimeout:     90 * time.Second,
		ReadBufferSize:      64 << 10,
		WriteBufferSize:     64 << 10,
	}
}
// [/VERIFIED-GOLDEN]

// New listens and serves until Close.
func New(o Options) (*Server, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Audit == nil {
		o.Audit = func(context.Context, rpc.Actor, string, string, map[string]any) {}
	}
	for _, r := range o.Roots {
		if within([]string{r}, o.DataDir) {
			return nil, fmt.Errorf("web: the folder %s holds the data directory", r)
		}
	}
	a, err := newAuth(o.DataDir, o.Now)
	if err != nil {
		return nil, err
	}
	s := &Server{o: o, log: o.Logger.With("component", "web"), auth: a, hosts: map[string]bool{"localhost": true},
		mediaTr: newLoopbackMediaTransport(), mediaBufs: &mediaBufferPool{}}
	if h, err := os.Hostname(); err == nil && h != "" {
		h = strings.ToLower(h)
		for _, suffix := range []string{"", ".local", ".lan", ".home.arpa"} {
			s.hosts[h+suffix] = true
		}
	}
	for _, h := range o.Hosts {
		s.hosts[strings.ToLower(strings.TrimSuffix(h, "."))] = true
	}
	if !o.PlainHTTP {
		if s.cert, err = certificate(a.dir, o.CertFile, o.KeyFile, o.Now()); err != nil {
			return nil, fmt.Errorf("web: certificate: %w", err)
		}
	}
	ln, err := net.Listen("tcp", o.Addr)
	if err != nil {
		return nil, fmt.Errorf("web: listen: %w", err)
	}
	s.ln = &perAddress{Listener: netutil.LimitListener(ln, maxConns), max: maxPerAddress,
		exempt: o.TrustedProxies, open: map[netip.Addr]int{}}
	s.http = &http.Server{
		Handler:           s.handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		// TLS handshake noise from scanners would fill the log.
		ErrorLog: log.New(io.Discard, "", 0),
	}
	serve := s.http.Serve
	if !o.PlainHTTP {
		s.http.TLSConfig = &tls.Config{Certificates: []tls.Certificate{s.cert}, MinVersion: tls.VersionTLS12}
		serve = func(l net.Listener) error { return s.http.ServeTLS(l, "", "") }
	}
	go func() {
		if err := serve(s.ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.log.Error("web interface stopped", "err", err)
		}
	}()
	scheme := "https"
	if o.PlainHTTP {
		scheme = "http"
	}
	s.log.Info("web interface listening", "addr", scheme+"://"+ln.Addr().String())
	if !o.PlainHTTP && o.CertFile == "" {
		s.log.Info("web interface certificate is self-signed", "sha256", fingerprint(s.cert))
	}
	if a.needsSetup() {
		code, err := a.setupCode()
		if err != nil {
			s.Close()
			return nil, err
		}
		s.log.Info("open the web interface and enter this code to set the password", "code", code)
	}
	return s, nil
}

// Addr is the address listened on.
func (s *Server) Addr() string { return s.ln.Addr().String() }

// Close stops the web interface. The RPC server closes its own connections.
func (s *Server) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if s.http.Shutdown(ctx) != nil {
		_ = s.http.Close()
	}
	if s.mediaTr != nil {
		s.mediaTr.CloseIdleConnections()
	}
}

func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok\n") })
	mux.HandleFunc("GET /api/status", s.status)
	mux.HandleFunc("POST /api/setup", s.setup)
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/logout", s.logout)
	mux.HandleFunc("POST /api/confirm", s.signedIn(s.confirmCall))
	mux.HandleFunc("POST /api/password", s.signedIn(s.changePassword))
	mux.HandleFunc("POST "+uploadPath, s.signedIn(s.upload))
	mux.HandleFunc("GET /rpc", s.signedIn(s.rpcSocket))
	mux.HandleFunc("GET /media/{kind}/{id}", s.signedIn(s.media))
	mux.HandleFunc("HEAD /media/{kind}/{id}", s.signedIn(s.media))
	mux.HandleFunc("GET /files", s.signedIn(s.download))
	mux.Handle("GET /", s.assets())
	return s.guard(mux)
}

// clientAddr is the browser's address: the proxy's word for it only when the
// connection comes from a trusted proxy.
func (s *Server) clientAddr(r *http.Request) (peer, client netip.Addr, proxied bool) {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return
	}
	peer = ap.Addr().Unmap().WithZone("")
	client = peer
	if inAny(s.o.TrustedProxies, peer) {
		proxied = true
		hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		// From the right: each trusted proxy appended the address it saw.
		for i := len(hops) - 1; i >= 0; i-- {
			a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
			if err != nil {
				break
			}
			client = a.Unmap().WithZone("")
			if !inAny(s.o.TrustedProxies, client) {
				break
			}
		}
	}
	return
}

func inAny(list []netip.Prefix, a netip.Addr) bool {
	return slices.ContainsFunc(list, func(p netip.Prefix) bool { return p.Contains(a) })
}

func (s *Server) allowedClient(a netip.Addr) bool {
	return a.IsValid() && (a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || inAny(s.o.Allow, a))
}

// allowedHost refuses a name this server is not known by, so a web page cannot
// point its own name at this server (DNS rebinding). An IP address cannot be
// pointed elsewhere and always passes.
func (s *Server) allowedHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	return s.hosts[host]
}

// sameOrigin: the request was made by a page of this server.
func sameOrigin(r *http.Request) bool {
	u, err := url.Parse(r.Header.Get("Origin"))
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && strings.EqualFold(u.Host, r.Host)
}

func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, client, proxied := s.clientAddr(r)
		if s.o.PlainHTTP && !peer.IsLoopback() && !proxied {
			http.Error(w, "Plain HTTP is served only to a trusted reverse proxy.", http.StatusForbidden)
			return
		}
		if !s.allowedClient(client) {
			http.Error(w, "VNVR answers only on the local network.", http.StatusForbidden)
			return
		}
		if !s.allowedHost(r.Host) {
			http.Error(w, "Unknown server name. Open VNVR by its IP address, or add this name with --web-host.", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; "+
			"media-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; worker-src 'self' blob:; object-src 'none'; "+
			"frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(self), microphone=(self), geolocation=()")
		// A body that never ends must not hold its connection, whether or not
		// the handler reads it. Requests without one (players, sockets) have
		// no deadline.
		if r.ContentLength != 0 {
			_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(bodyTimeout))
		}
		if r.Method == http.MethodPost {
			want := "application/json"
			if r.URL.Path == uploadPath {
				want = uploadType
			}
			// Neither type is one a form of another site can send.
			if !sameOrigin(r) || !strings.HasPrefix(r.Header.Get("Content-Type"), want) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func token(r *http.Request) string {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

func (s *Server) signedIn(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.auth.valid(token(r)) {
			writeError(w, http.StatusUnauthorized, "Sign in again")
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, message string) {
	writeJSON(w, code, map[string]string{"error": message})
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	switch err {
	case errWrongPassword, errWrongCode:
		writeError(w, http.StatusForbidden, err.Error())
	case errWeakPassword:
		writeError(w, http.StatusBadRequest, err.Error())
	case errLocked:
		writeError(w, http.StatusTooManyRequests, err.Error())
	case errSetupDone, errNoSetup:
		writeError(w, http.StatusConflict, err.Error())
	default:
		s.log.Error("web: sign-in failed", "err", err)
		writeError(w, http.StatusInternalServerError, "Internal error")
	}
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v) != nil {
		writeError(w, http.StatusBadRequest, "Invalid parameters")
		return false
	}
	return true
}

func (s *Server) actor(r *http.Request) rpc.Actor {
	_, client, _ := s.clientAddr(r)
	return rpc.Actor{Kind: rpc.ActorWeb, ID: client.String(), Name: client.String()}
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, rec *passwordRecord) {
	t, err := s.auth.signIn(rec)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.setCookie(w, r, t, int(sessionMax/time.Second))
	writeJSON(w, http.StatusOK, map[string]bool{"signedIn": true})
}

func (s *Server) setCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	_, _, proxied := s.clientAddr(r)
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		// Without TLS here or at the proxy the browser would drop a Secure
		// cookie; plain HTTP is served to this computer and proxies only.
		Secure: !s.o.PlainHTTP || (proxied && r.Header.Get("X-Forwarded-Proto") == "https")})
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"setup": s.auth.needsSetup(), "signedIn": s.auth.valid(token(r)),
		"version": s.o.Version, "minPassword": MinPassword}
	if out["signedIn"] == true {
		out["roots"] = s.o.Roots
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Code     string `json:"code"`
		Password string `json:"password"`
	}
	if !decodeBody(w, r, &p) {
		return
	}
	who := s.actor(r)
	rec, err := s.auth.setup(who.ID, p.Code, p.Password)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.o.Audit(r.Context(), who, audit.KindWebSetup, who.ID, nil)
	s.startSession(w, r, rec)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Password string `json:"password"`
	}
	if !decodeBody(w, r, &p) {
		return
	}
	who := s.actor(r)
	rec, err := s.auth.check(who.ID, p.Password)
	if err != nil {
		if err == errWrongPassword {
			s.log.Warn("web: wrong password", "from", who.ID)
			s.o.Audit(r.Context(), who, audit.KindWebLoginFailed, who.ID, nil)
		}
		s.fail(w, err)
		return
	}
	s.o.Audit(r.Context(), who, audit.KindWebLogin, who.ID, nil)
	s.startSession(w, r, rec)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	s.auth.signOut(token(r))
	s.setCookie(w, r, "", -1)
	writeJSON(w, http.StatusOK, map[string]bool{"signedIn": false})
}

func (s *Server) confirmCall(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Password string `json:"password"`
		Method   string `json:"method"`
	}
	if !decodeBody(w, r, &p) {
		return
	}
	if !confirmable(p.Method) && p.Method != downloadMethod {
		writeError(w, http.StatusBadRequest, "Invalid parameters")
		return
	}
	if _, err := s.auth.check(s.actor(r).ID, p.Password); err != nil {
		s.fail(w, err)
		return
	}
	s.auth.confirm(token(r), p.Method)
	writeJSON(w, http.StatusOK, map[string]bool{"confirmed": true})
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if !decodeBody(w, r, &p) {
		return
	}
	who := s.actor(r)
	if _, err := s.auth.check(who.ID, p.Old); err != nil {
		s.fail(w, err)
		return
	}
	rec, err := s.auth.save(p.New)
	if err != nil {
		s.fail(w, err)
		return
	}
	// Every other browser is signed out; this one gets a new session.
	s.o.Audit(r.Context(), who, audit.KindWebPassword, who.ID, nil)
	s.startSession(w, r, rec)
}

var errConfirm = rpc.NewError(rpc.CodeConfirm, "Type the administrator password to continue")

// check is the guard of one session's calls.
func (s *Server) check(tok, method string, params json.RawMessage) error {
	if !s.auth.valid(tok) {
		return rpc.NewError(rpc.CodeUnauthorized, "Sign in again")
	}
	a := policy[method]
	if a == deny {
		return rpc.NewError(rpc.CodeForbidden, "Not available in the web interface")
	}
	if method == "settings.set" && !webSetting(params) {
		return rpc.NewError(rpc.CodeForbidden, "Not available in the web interface")
	}
	if err := checkPaths(s.o.Roots, method, params); err != nil {
		return err
	}
	if needsConfirm(method, params) {
		a = confirm
	}
	if a == confirm && !s.auth.use(tok, method) {
		return errConfirm
	}
	return nil
}

var webrtcURL = regexp.MustCompile(`"webrtcUrl":"[^"]*"`)

// rewrite points the media addresses of a result at this server. WebRTC is
// left out: its media goes to a relay on 127.0.0.1, which a browser elsewhere
// cannot reach, so browsers play over the WebSocket (MSE).
func (s *Server) rewrite(result any) any {
	if s.o.MediaAddr == "" {
		return result
	}
	b, err := json.Marshal(result)
	if err != nil || !bytes.Contains(b, []byte("//"+s.o.MediaAddr+"/")) {
		return result
	}
	b = webrtcURL.ReplaceAll(b, []byte(`"webrtcUrl":""`))
	b = bytes.ReplaceAll(b, []byte(`"ws://`+s.o.MediaAddr+`/`), []byte(`"/media/`))
	b = bytes.ReplaceAll(b, []byte(`"http://`+s.o.MediaAddr+`/`), []byte(`"/media/`))
	return json.RawMessage(b)
}

func (s *Server) rpcSocket(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	// The origin was checked just above.
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	c.SetReadLimit(rpc.MaxMessageSize + 1)
	tok := token(r)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Signed out, expired or password changed: the connection ends even when
	// it only listens.
	go func() {
		t := time.NewTicker(20 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			pctx, done := context.WithTimeout(ctx, 10*time.Second)
			err := c.Ping(pctx)
			done()
			if err != nil || !s.auth.valid(tok) {
				_ = c.Close(websocket.StatusPolicyViolation, "signed out")
				return
			}
		}
	}()
	s.o.RPC.ServeWeb(websocket.NetConn(ctx, c, websocket.MessageText), rpc.WebOptions{
		Actor: s.actor(r),
		Guard: func(method string, params json.RawMessage) error { return s.check(tok, method, params) },
		Confirm: func(method string) error {
			if !s.auth.use(tok, method) {
				return errConfirm
			}
			return nil
		},
		Rewrite: s.rewrite,
	})
}

// media passes a player's request to the media gateway, which checks the
// track's own token.
func (s *Server) media(w http.ResponseWriter, r *http.Request) {
	kind, id := r.PathValue("kind"), r.PathValue("id")
	if s.o.MediaAddr == "" || (kind != "mse" && kind != "file") || id == "" || strings.ContainsAny(id, "/\\.%?#") {
		http.NotFound(w, r)
		return
	}
	if r.Header.Get("Upgrade") != "" && !sameOrigin(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	rp := &httputil.ReverseProxy{
		Transport:     s.mediaTr,
		BufferPool:    s.mediaBufs,
		FlushInterval: -1,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme, pr.Out.URL.Host = "http", s.o.MediaAddr
			pr.Out.URL.Path, pr.Out.URL.RawPath = "/"+kind+"/"+id, ""
			pr.Out.Host = s.o.MediaAddr
			for _, h := range []string{"Origin", "Cookie", "Authorization", "Referer"} {
				pr.Out.Header.Del(h)
			}
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "media server error", http.StatusBadGateway)
		},
		ErrorLog: log.New(io.Discard, "", 0),
	}
	// Signed out, expired or password changed: the player ends too.
	tok := token(r)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		t := time.NewTicker(mediaCheck)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if !s.auth.valid(tok) {
					cancel()
					return
				}
			}
		}
	}()
	rp.ServeHTTP(w, r.WithContext(ctx))
}

// secretFile: the file carries passwords (encrypted), so downloading it asks
// for the administrator password.
func secretFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".vnvrbak", ".vnvrh":
		return true
	}
	return false
}

// download sends a file the core saved (a clip, a picture, an export).
func (s *Server) download(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" || !within(s.o.Roots, path) {
		writeError(w, http.StatusForbidden, "This folder is outside the folders of this server")
		return
	}
	f, err := os.Open(path)
	if err != nil {
		writeError(w, http.StatusNotFound, "File not found")
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		writeError(w, http.StatusNotFound, "File not found")
		return
	}
	if secretFile(path) && !s.auth.use(token(r), downloadMethod) {
		writeError(w, http.StatusForbidden, errConfirm.Message)
		return
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(path)}))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, filepath.Base(path), fi.ModTime(), f)
}

// assets serves the built interface.
func (s *Server) assets() http.Handler {
	if s.o.Assets == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "This build of vnvr-core has no web interface; start it with --web-dir.", http.StatusNotFound)
		})
	}
	files := http.FileServerFS(s.o.Assets)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Built files under assets/ have their hash in the name.
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			if strings.HasSuffix(r.URL.Path, "/") {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}
