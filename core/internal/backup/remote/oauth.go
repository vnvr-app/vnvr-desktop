package remote

// Sign-in on the service's own page: authorization code with PKCE, the
// answer coming back to a listener on this computer only (RFC 8252).

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// OAuth is how one service signs people in.
type OAuth struct {
	ClientID, ClientSecret string
	AuthURL, TokenURL      string
	Scope                  string
	Extra                  map[string]string // added to the sign-in page address
	// Host is the name of the redirect address; Ports the ports it may
	// use (none: any free port).
	Host  string
	Ports []int
}

// Endpoints, variables so that tests can point them at themselves.
var (
	googleAuth    = "https://accounts.google.com/o/oauth2/v2/auth"
	googleToken   = "https://oauth2.googleapis.com/token"
	msAuth        = "https://login.microsoftonline.com/common/oauth2/v2.0/authorize"
	msToken       = "https://login.microsoftonline.com/common/oauth2/v2.0/token"
	dropboxAuth   = "https://www.dropbox.com/oauth2/authorize"
	dropboxToken  = "https://api.dropboxapi.com/oauth2/token"
	dropboxPorts  = []int{53682, 53683, 53684}
	signInTimeout = 5 * time.Minute
)

// Provider returns the sign-in setup of a service.
func Provider(k Kind) (OAuth, bool) {
	switch k {
	case GoogleDrive:
		return OAuth{ClientID: GoogleClientID, ClientSecret: GoogleClientSecret, AuthURL: googleAuth, TokenURL: googleToken,
			Scope: "https://www.googleapis.com/auth/drive.file",
			Extra: map[string]string{"access_type": "offline", "prompt": "consent"}, Host: "127.0.0.1"}, true
	case OneDrive:
		return OAuth{ClientID: OneDriveClientID, AuthURL: msAuth, TokenURL: msToken,
			Scope: "Files.ReadWrite.AppFolder User.Read offline_access",
			Extra: map[string]string{"prompt": "select_account"}, Host: "localhost"}, true
	case Dropbox:
		return OAuth{ClientID: DropboxAppKey, AuthURL: dropboxAuth, TokenURL: dropboxToken,
			Extra: map[string]string{"token_access_type": "offline"}, Host: "localhost", Ports: dropboxPorts}, true
	}
	return OAuth{}, false
}

type tokenAnswer struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Expires int    `json:"expires_in"`
	Scope   string `json:"scope"`
}

func (p OAuth) token(ctx context.Context, form url.Values) (tokenAnswer, error) {
	form.Set("client_id", p.ClientID)
	if p.ClientSecret != "" {
		form.Set("client_secret", p.ClientSecret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return tokenAnswer{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := client.Do(req)
	if err != nil {
		return tokenAnswer{}, err
	}
	if res.StatusCode/100 != 2 {
		err := statusError(res)
		if res.StatusCode == http.StatusBadRequest && strings.Contains(err.Error(), "invalid_grant") || errors.Is(err, ErrLogin) {
			return tokenAnswer{}, ErrReconnect
		}
		return tokenAnswer{}, err
	}
	var a tokenAnswer
	if err := decode(res, &a); err != nil {
		return a, err
	}
	if a.Access == "" {
		return a, errors.New("no access token")
	}
	return a, nil
}

// tokens keeps an access token fresh.
type tokens struct {
	p     OAuth
	save  func(Saved) error
	mu    sync.Mutex
	saved Saved
	value string
	until time.Time
}

func (t *tokens) access(ctx context.Context) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.value != "" && time.Now().Before(t.until) {
		return t.value, nil
	}
	if t.saved.RefreshToken == "" {
		return "", ErrReconnect
	}
	a, err := t.p.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t.saved.RefreshToken}})
	if err != nil {
		return "", err
	}
	// Microsoft hands out a new refresh token each time.
	if a.Refresh != "" && a.Refresh != t.saved.RefreshToken {
		t.saved.RefreshToken = a.Refresh
		if t.save != nil {
			if err := t.save(t.saved); err != nil {
				return "", err
			}
		}
	}
	t.value = a.Access
	t.until = time.Now().Add(time.Duration(max(a.Expires-60, 30)) * time.Second)
	return t.value, nil
}

func (t *tokens) forget() {
	t.mu.Lock()
	t.value = ""
	t.mu.Unlock()
}

func random() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// SignIn is a sign-in waiting for the person to finish in the browser.
type SignIn struct {
	URL    string // the page to open
	cancel context.CancelFunc
	done   chan struct{}
	saved  Saved
	err    error
}

// Wait returns once the person has finished, given up or run out of time.
func (s *SignIn) Wait() (Saved, error) {
	<-s.done
	return s.saved, s.err
}

// Cancel stops waiting.
func (s *SignIn) Cancel() { s.cancel() }

// ErrDenied: the person did not allow the access.
var ErrDenied = errors.New("sign-in not finished")

const page = `<!doctype html><meta charset="utf-8"><title>VNVR</title>
<body style="font:16px system-ui;display:grid;place-items:center;height:90vh;margin:0;text-align:center">
<div><h2>%s</h2><p>%s</p></div>`

// Begin starts a sign-in. vietnamese picks the language of the page shown
// at the end.
func Begin(p OAuth, vietnamese bool) (*SignIn, error) {
	if p.ClientID == "" {
		return nil, ErrNotSetUp
	}
	ports := p.Ports
	if len(ports) == 0 {
		ports = []int{0, 0, 0}
	}
	// A browser may try ::1 first for "localhost": both must be ours, or
	// another program on that port would receive the answer.
	var ln, ln6 net.Listener
	err := errors.New("no free port")
	for _, port := range ports {
		if ln, err = net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port)); err != nil {
			continue
		}
		if p.Host != "localhost" {
			break
		}
		ln6, err = net.Listen("tcp", "[::1]:"+strconv.Itoa(ln.Addr().(*net.TCPAddr).Port))
		if err == nil || !errors.Is(err, syscall.EADDRINUSE) {
			err = nil // no IPv6 here is fine
			break
		}
		ln.Close()
	}
	if err != nil {
		return nil, err
	}
	state, err := random()
	if err != nil {
		ln.Close()
		return nil, err
	}
	verifier, err := random()
	if err != nil {
		ln.Close()
		return nil, err
	}
	sum := sha256.Sum256([]byte(verifier))
	redirect := fmt.Sprintf("http://%s:%d/", p.Host, ln.Addr().(*net.TCPAddr).Port)
	q := url.Values{"client_id": {p.ClientID}, "redirect_uri": {redirect}, "response_type": {"code"}, "state": {state},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}}
	if p.Scope != "" {
		q.Set("scope", p.Scope)
	}
	for k, v := range p.Extra {
		q.Set(k, v)
	}
	ctx, cancel := context.WithTimeout(context.Background(), signInTimeout)
	s := &SignIn{URL: p.AuthURL + "?" + q.Encode(), cancel: cancel, done: make(chan struct{})}

	codes := make(chan string, 1)
	var once sync.Once
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.URL.Query()
		// Anything else (a favicon, another program guessing) is ignored.
		if r.URL.Path != "/" || got.Get("state") != state {
			http.NotFound(w, r)
			return
		}
		ok := got.Get("code") != "" && got.Get("error") == ""
		head, text := "Signed in", "You can close this window and go back to VNVR."
		if !ok {
			head, text = "Not connected", "Go back to VNVR and try again."
		}
		if vietnamese {
			head, text = "Đã đăng nhập", "Bạn có thể đóng cửa sổ này và quay lại VNVR."
			if !ok {
				head, text = "Chưa kết nối", "Hãy quay lại VNVR và thử lại."
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Referrer-Policy", "no-referrer")
		_, _ = io.WriteString(w, fmt.Sprintf(page, head, text))
		once.Do(func() {
			if ok {
				codes <- got.Get("code")
			} else {
				codes <- ""
			}
		})
	})}
	go func() { _ = srv.Serve(ln) }()
	if ln6 != nil {
		go func() { _ = srv.Serve(ln6) }()
	}
	go func() {
		defer close(s.done)
		defer cancel()
		defer func() {
			sctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
			defer stop()
			_ = srv.Shutdown(sctx)
		}()
		var code string
		select {
		case <-ctx.Done():
			s.err = ErrDenied
			return
		case code = <-codes:
		}
		if code == "" {
			s.err = ErrDenied
			return
		}
		a, err := p.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}, "code_verifier": {verifier}})
		if err != nil {
			s.err = err
			return
		}
		if a.Refresh == "" {
			s.err = errors.New("no refresh token")
			return
		}
		// Google lets the person untick a permission.
		if a.Scope != "" && strings.Contains(p.Scope, "/drive.file") && !strings.Contains(a.Scope, "/drive.file") {
			s.err = ErrDenied
			return
		}
		s.saved = Saved{RefreshToken: a.Refresh}
	}()
	return s, nil
}

// api calls a service with a fresh access token.
type api struct{ tok *tokens }

// do builds the request with build, adds the token and retries once with a
// new token if the old one was refused.
func (a api) do(ctx context.Context, build func() (*http.Request, error), ok ...int) (*http.Response, error) {
	for again := false; ; again = true {
		token, err := a.tok.access(ctx)
		if err != nil {
			return nil, err
		}
		req, err := build()
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := send(req, ok...)
		if errors.Is(err, ErrLogin) {
			if again {
				return nil, ErrReconnect
			}
			a.tok.forget()
			continue
		}
		return res, err
	}
}
