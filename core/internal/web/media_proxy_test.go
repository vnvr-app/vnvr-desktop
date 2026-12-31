package web

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMediaBufferPoolAndTransport(t *testing.T) {
	p := &mediaBufferPool{}
	b := p.Get()
	if len(b) != 64<<10 {
		t.Fatalf("got buffer len %d, want %d", len(b), 64<<10)
	}
	p.Put(b)
	p.Put(make([]byte, 1024)) // undersized buffers are ignored
	b2 := p.Get()
	if len(b2) != 64<<10 {
		t.Fatalf("reused buffer len %d, want %d", len(b2), 64<<10)
	}

	tr := newLoopbackMediaTransport()
	defer tr.CloseIdleConnections()
	if tr.Proxy != nil {
		t.Fatal("loopback media transport must not inherit HTTP proxy")
	}
	if tr.MaxIdleConnsPerHost != 64 || tr.ReadBufferSize != 64<<10 || tr.WriteBufferSize != 64<<10 {
		t.Fatalf("unexpected transport settings: %+v", tr)
	}

	// Verify header stripping and immediate streaming through signedIn wrapper.
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/file/abc123" {
			t.Errorf("unexpected upstream path: %s", r.URL.Path)
		}
		for _, h := range []string{"Origin", "Cookie", "Authorization", "Referer"} {
			if r.Header.Get(h) != "" {
				t.Errorf("sensitive header %s leaked upstream", h)
			}
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("chunk1"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}))
	defer up.Close()

	a, err := newAuth(t.TempDir(), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{
		o:         Options{MediaAddr: strings.TrimPrefix(up.URL, "http://")},
		auth:      a,
		mediaTr:   tr,
		mediaBufs: p,
	}
	// Unauthenticated request must be rejected.
	unauthReq := httptest.NewRequest(http.MethodGet, "/media/file/abc123", nil)
	unauthReq.SetPathValue("kind", "file")
	unauthReq.SetPathValue("id", "abc123")
	unauthRec := httptest.NewRecorder()
	srv.signedIn(srv.media)(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated request got %d, want 401", unauthRec.Code)
	}

	// Authenticated request strips sensitive headers and proxies stream cleanly.
	code, err := a.setupCode()
	if err != nil {
		t.Fatal(err)
	}
	rec, err := a.setup("127.0.0.1", code, "correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	tok, err := a.signIn(rec)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/media/file/abc123", nil)
	req.SetPathValue("kind", "file")
	req.SetPathValue("id", "abc123")
	req.AddCookie(&http.Cookie{Name: cookieName, Value: tok})
	req.Header.Set("Origin", "https://example.test")
	req.Header.Set("Authorization", "Bearer leaked")
	req.Header.Set("Referer", "https://example.test/page")
	wrec := httptest.NewRecorder()
	srv.signedIn(srv.media)(wrec, req)
	if wrec.Code != http.StatusOK || !bytes.Equal(wrec.Body.Bytes(), []byte("chunk1")) {
		t.Fatalf("proxy returned code=%d body=%q", wrec.Code, wrec.Body.String())
	}

	// After signOut, the same cookie must be rejected.
	a.signOut(tok)
	afterRec := httptest.NewRecorder()
	srv.signedIn(srv.media)(afterRec, req)
	if afterRec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked session got %d, want 401", afterRec.Code)
	}
}
