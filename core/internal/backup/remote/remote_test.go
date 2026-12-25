package remote

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// roundTrip uploads, lists, downloads and deletes through any target.
func roundTrip(t *testing.T, tg Target) {
	t.Helper()
	ctx := context.Background()
	const name = "vnvr-backup-pc-20261225-020000.vnvrbak"
	data := bytes.Repeat([]byte("0123456789abcdef"), 100) // 1600 bytes
	if err := tg.Upload(ctx, name, bytes.NewReader(data), int64(len(data))); err != nil {
		t.Fatal("upload:", err)
	}
	files, err := tg.List(ctx)
	if err != nil || len(files) != 1 || files[0].Name != name || files[0].Size != int64(len(data)) {
		t.Fatalf("list: %v %+v", err, files)
	}
	var got bytes.Buffer
	if err := tg.Download(ctx, files[0], &got); err != nil || !bytes.Equal(got.Bytes(), data) {
		t.Fatalf("download: %v, %d bytes", err, got.Len())
	}
	if err := tg.Delete(ctx, files[0]); err != nil {
		t.Fatal("delete:", err)
	}
	if files, err = tg.List(ctx); err != nil || len(files) != 0 {
		t.Fatalf("after delete: %v %+v", err, files)
	}
}

func smallChunks(t *testing.T) {
	old := chunk
	chunk = 512
	t.Cleanup(func() { chunk = old })
}

// store is the files of a fake service.
type memFiles struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (f *memFiles) put(k string, v []byte) { f.mu.Lock(); f.m[k] = v; f.mu.Unlock() }
func (f *memFiles) get(k string) ([]byte, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.m[k]
	return v, ok
}
func (f *memFiles) del(k string) { f.mu.Lock(); delete(f.m, k); f.mu.Unlock() }
func (f *memFiles) names() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for k := range f.m {
		out = append(out, k)
	}
	return out
}

func tokenServer(t *testing.T, answer map[string]any, seen *url.Values) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if seen != nil {
			*seen = r.PostForm
		}
		json.NewEncoder(w).Encode(answer)
	}))
	t.Cleanup(s.Close)
	return s
}

func testTokens(t *testing.T) *tokens {
	s := tokenServer(t, map[string]any{"access_token": "AT", "expires_in": 3600}, nil)
	return &tokens{p: OAuth{ClientID: "id", TokenURL: s.URL}, saved: Saved{RefreshToken: "RT"}}
}

func TestWebDAV(t *testing.T) {
	files := &memFiles{m: map[string][]byte{}}
	made := false
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "an" || p != "pw" {
			w.WriteHeader(401)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/dav/VNVR Backups/")
		switch r.Method {
		case "MKCOL":
			made = true
			w.WriteHeader(201)
		case "PROPFIND":
			if !made {
				w.WriteHeader(404)
				return
			}
			w.WriteHeader(207)
			fmt.Fprint(w, `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:"><d:response><d:href>/dav/VNVR%20Backups/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop></d:propstat></d:response>`)
			for _, n := range files.names() {
				b, _ := files.get(n)
				fmt.Fprintf(w, `<d:response><d:href>/dav/VNVR%%20Backups/%s</d:href><d:propstat><d:prop><d:getcontentlength>%d</d:getcontentlength><d:getlastmodified>Fri, 25 Dec 2026 02:00:00 GMT</d:getlastmodified><d:resourcetype/></d:prop></d:propstat></d:response>`, n, len(b))
			}
			fmt.Fprint(w, `</d:multistatus>`)
		case "PUT":
			b, _ := io.ReadAll(r.Body)
			files.put(name, b)
			w.WriteHeader(201)
		case "MOVE":
			to, _ := url.Parse(r.Header.Get("Destination"))
			b, _ := files.get(name)
			files.put(strings.TrimPrefix(to.Path, "/dav/VNVR Backups/"), b)
			files.del(name)
			w.WriteHeader(201)
		case "GET":
			b, _ := files.get(name)
			w.Write(b)
		case "DELETE":
			files.del(name)
			w.WriteHeader(204)
		}
	}))
	defer s.Close()
	tg, err := Open(WebDAV, Saved{Params: Params{URL: s.URL + "/dav/VNVR%20Backups", User: "an", Password: "pw"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tg.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	roundTrip(t, tg)
	bad, _ := Open(WebDAV, Saved{Params: Params{URL: s.URL + "/dav/x", User: "an", Password: "sai"}}, nil)
	if _, err := bad.List(context.Background()); !errors.Is(err, ErrLogin) {
		t.Fatal("wrong password:", err)
	}
}

func TestAddresses(t *testing.T) {
	for _, ok := range []string{"https://dav.example.com/x", "http://192.168.1.5:5005/b", "http://nas/b", "http://nas.local/b", "http://127.0.0.1:1/"} {
		if _, err := checkURL(ok); err != nil {
			t.Error("refused", ok)
		}
	}
	for _, bad := range []string{"", "ftp://x", "http://example.com/", "http://8.8.8.8/", "https://u:p@example.com/", "https://example.com/?a=1", "file:///etc"} {
		if _, err := checkURL(bad); err == nil {
			t.Error("accepted", bad)
		}
	}
}

func TestS3(t *testing.T) {
	files := &memFiles{m: map[string][]byte{}}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=AK/") || r.Header.Get("x-amz-content-sha256") != unsigned {
			w.WriteHeader(403)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, "/bk/")
		switch {
		case r.Method == "GET" && r.URL.Query().Get("list-type") == "2":
			fmt.Fprint(w, `<ListBucketResult><IsTruncated>false</IsTruncated>`)
			for _, n := range files.names() {
				b, _ := files.get(n)
				fmt.Fprintf(w, `<Contents><Key>%s</Key><Size>%d</Size><LastModified>2026-12-25T02:00:00.000Z</LastModified></Contents>`, n, len(b))
			}
			fmt.Fprint(w, `</ListBucketResult>`)
		case r.Method == "PUT":
			b, _ := io.ReadAll(r.Body)
			files.put(key, b)
		case r.Method == "GET":
			b, _ := files.get(key)
			w.Write(b)
		case r.Method == "DELETE":
			files.del(key)
			w.WriteHeader(204)
		}
	}))
	defer s.Close()
	tg, err := Open(S3, Saved{Params: Params{URL: s.URL, Bucket: "bk", User: "AK", Password: "SK"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	roundTrip(t, tg)
}

func TestGoogleDrive(t *testing.T) {
	smallChunks(t)
	files := &memFiles{m: map[string][]byte{}}
	var part []byte
	var target string
	folder := false
	var s *httptest.Server
	s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/session" && r.Header.Get("Authorization") != "Bearer AT" {
			w.WriteHeader(401)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/files/")
		switch {
		case r.URL.Path == "/files" && r.Method == "GET":
			type f struct {
				ID, Name, Size string
			}
			out := []f{}
			q := r.URL.Query().Get("q")
			if strings.Contains(q, "mimeType") {
				if folder {
					out = append(out, f{ID: "dir"})
				}
			} else {
				for _, n := range files.names() {
					b, _ := files.get(n)
					out = append(out, f{ID: n, Name: n, Size: strconv.Itoa(len(b))})
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"files": out})
		case r.URL.Path == "/files" && r.Method == "POST" && !r.URL.Query().Has("uploadType"):
			folder = true
			json.NewEncoder(w).Encode(map[string]any{"id": "dir"})
		case r.URL.Query().Get("uploadType") == "resumable":
			var m struct{ Name string }
			json.NewDecoder(r.Body).Decode(&m)
			target, part = m.Name, nil
			w.Header().Set("Location", s.URL+"/session")
		case r.URL.Path == "/session":
			b, _ := io.ReadAll(r.Body)
			part = append(part, b...)
			var from, to, total int
			fmt.Sscanf(r.Header.Get("Content-Range"), "bytes %d-%d/%d", &from, &to, &total)
			if to+1 < total {
				w.Header().Set("Range", fmt.Sprintf("bytes=0-%d", to))
				w.WriteHeader(308)
				return
			}
			files.put(target, part)
		case r.Method == "GET":
			b, _ := files.get(id)
			w.Write(b)
		case r.Method == "PATCH":
			files.del(id)
		}
	}))
	defer s.Close()
	a, u := gdriveAPI, gdriveUpload
	gdriveAPI, gdriveUpload = s.URL, s.URL
	defer func() { gdriveAPI, gdriveUpload = a, u }()
	roundTrip(t, &gdrive{api: api{tok: testTokens(t)}})
}

func TestOneDrive(t *testing.T) {
	smallChunks(t)
	files := &memFiles{m: map[string][]byte{}}
	var part []byte
	var target string
	var s *httptest.Server
	s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/session" {
			if r.Header.Get("Authorization") != "" {
				w.WriteHeader(401)
				return
			}
			b, _ := io.ReadAll(r.Body)
			part = append(part, b...)
			var from, to, total int
			fmt.Sscanf(r.Header.Get("Content-Range"), "bytes %d-%d/%d", &from, &to, &total)
			if to+1 < total {
				w.WriteHeader(202)
				fmt.Fprintf(w, `{"nextExpectedRanges":["%d-"]}`, to+1)
				return
			}
			files.put(target, part)
			w.WriteHeader(201)
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/createUploadSession"):
			target = strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/me/drive/special/approot:/"), ":/createUploadSession")
			part = nil
			fmt.Fprintf(w, `{"uploadUrl":"%s/session"}`, s.URL)
		case r.URL.Path == "/me/drive/special/approot/children":
			out := []map[string]any{}
			for _, n := range files.names() {
				b, _ := files.get(n)
				out = append(out, map[string]any{"id": n, "name": n, "size": len(b), "file": map[string]any{}})
			}
			json.NewEncoder(w).Encode(map[string]any{"value": out})
		case strings.HasSuffix(r.URL.Path, "/content"):
			b, _ := files.get(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/me/drive/items/"), "/content"))
			w.Write(b)
		case r.Method == "DELETE":
			files.del(strings.TrimPrefix(r.URL.Path, "/me/drive/items/"))
			w.WriteHeader(204)
		}
	}))
	defer s.Close()
	old := graphAPI
	graphAPI = s.URL
	defer func() { graphAPI = old }()
	roundTrip(t, &onedrive{api: api{tok: testTokens(t)}})
}

func TestDropbox(t *testing.T) {
	smallChunks(t)
	files := &memFiles{m: map[string][]byte{}}
	var part []byte
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var arg struct {
			Path   string
			Commit struct{ Path string }
		}
		body, _ := io.ReadAll(r.Body)
		if h := r.Header.Get("Dropbox-API-Arg"); h != "" {
			json.Unmarshal([]byte(h), &arg)
		} else {
			json.Unmarshal(body, &arg)
		}
		switch r.URL.Path {
		case "/files/upload_session/start":
			part = body
			fmt.Fprint(w, `{"session_id":"s"}`)
		case "/files/upload_session/append_v2":
			part = append(part, body...)
		case "/files/upload_session/finish":
			files.put(arg.Commit.Path, append(part, body...))
			fmt.Fprint(w, `{}`)
		case "/files/list_folder":
			out := []map[string]any{}
			for _, n := range files.names() {
				b, _ := files.get(n)
				out = append(out, map[string]any{".tag": "file", "name": n[1:], "path_lower": n, "size": len(b)})
			}
			json.NewEncoder(w).Encode(map[string]any{"entries": out, "has_more": false})
		case "/files/download":
			b, _ := files.get(arg.Path)
			w.Write(b)
		case "/files/delete_v2":
			files.del(arg.Path)
			fmt.Fprint(w, `{}`)
		}
	}))
	defer s.Close()
	a, c := dropboxRPC, dropboxContent
	dropboxRPC, dropboxContent = s.URL, s.URL
	defer func() { dropboxRPC, dropboxContent = a, c }()
	roundTrip(t, &dropbox{api: api{tok: testTokens(t)}})
}

func TestSignIn(t *testing.T) {
	var form url.Values
	ts := tokenServer(t, map[string]any{"access_token": "AT", "refresh_token": "RT"}, &form)
	in, err := Begin(OAuth{ClientID: "id", AuthURL: "https://sign.example/auth", TokenURL: ts.URL, Scope: "files", Host: "127.0.0.1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(in.URL)
	q := u.Query()
	redirect := q.Get("redirect_uri")
	// A wrong state is ignored and does not end the wait.
	res, err := http.Get(redirect + "?code=evil&state=wrong")
	if err != nil || res.StatusCode != 404 {
		t.Fatal("wrong state:", err, res.StatusCode)
	}
	res, err = http.Get(redirect + "?code=c1&state=" + q.Get("state"))
	if err != nil || res.StatusCode != 200 {
		t.Fatal(err)
	}
	saved, err := in.Wait()
	if err != nil || saved.RefreshToken != "RT" {
		t.Fatal(err, saved)
	}
	sum := sha256.Sum256([]byte(form.Get("code_verifier")))
	if form.Get("code") != "c1" || base64.RawURLEncoding.EncodeToString(sum[:]) != q.Get("code_challenge") || form.Has("client_secret") {
		t.Fatal("token request", form)
	}
}

func TestSignInDeniedAndRevoked(t *testing.T) {
	in, err := Begin(OAuth{ClientID: "id", AuthURL: "https://sign.example/auth", TokenURL: "http://127.0.0.1:1", Host: "127.0.0.1"}, false)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(in.URL)
	if _, err := http.Get(u.Query().Get("redirect_uri") + "?error=access_denied&state=" + u.Query().Get("state")); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Wait(); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":"invalid_grant"}`)
	}))
	defer s.Close()
	tk := &tokens{p: OAuth{ClientID: "id", TokenURL: s.URL}, saved: Saved{RefreshToken: "old"}}
	if _, err := tk.access(context.Background()); !errors.Is(err, ErrReconnect) {
		t.Fatal(err)
	}
}

func TestRotatedRefreshTokenIsSaved(t *testing.T) {
	ts := tokenServer(t, map[string]any{"access_token": "AT", "refresh_token": "new", "expires_in": 3600}, nil)
	var kept string
	tk := &tokens{p: OAuth{ClientID: "id", TokenURL: ts.URL}, saved: Saved{RefreshToken: "old"}, save: func(s Saved) error { kept = s.RefreshToken; return nil }}
	if _, err := tk.access(context.Background()); err != nil || kept != "new" {
		t.Fatal(err, kept)
	}
}

// The "list objects" example of AWS's Signature Version 4 documentation.
func TestS3Signature(t *testing.T) {
	s := &s3{region: "us-east-1", key: "AKIAIOSFODNN7EXAMPLE", secret: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		now: func() time.Time { return time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC) }}
	req, err := http.NewRequest("GET", "https://examplebucket.s3.amazonaws.com/?max-keys=2&prefix=J", nil)
	if err != nil {
		t.Fatal(err)
	}
	s.sign(req, "/", "max-keys=2&prefix=J", "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855")
	const want = "Signature=34b48302e7b5fa45bde8084f4b7868a86f0a534bc59db6670ed5711ef69dc6f7"
	if got := req.Header.Get("Authorization"); !strings.HasSuffix(got, want) {
		t.Fatal(got)
	}
}

// A redirected upload must fail, not turn into an empty success.
func TestRedirectedUploadFails(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			http.Redirect(w, r, "/login", http.StatusMovedPermanently)
		}
	}))
	defer s.Close()
	tg, _ := Open(WebDAV, Saved{Params: Params{URL: s.URL + "/d"}}, nil)
	if err := tg.Upload(context.Background(), "a.vnvrbak", strings.NewReader("abc"), 3); err == nil {
		t.Fatal("redirected upload reported as done")
	}
}

func TestNetworkErrorsHideTheAddress(t *testing.T) {
	req, _ := http.NewRequest("PUT", "http://127.0.0.1:1/upload/secret-session?token=abc", nil)
	_, err := send(req)
	if err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "abc") {
		t.Fatal(err)
	}
}
