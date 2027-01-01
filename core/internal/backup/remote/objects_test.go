package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// cutoff fails reads past a point, as a line that drops does.
type cutoff struct {
	r  io.ReaderAt
	at int64
}

var errCut = errors.New("line dropped")

func (c *cutoff) ReadAt(p []byte, off int64) (int, error) {
	if c.at >= 0 && off+int64(len(p)) > c.at {
		return 0, errCut
	}
	return c.r.ReadAt(p, off)
}

func video(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i * 7 >> 3)
	}
	return b
}

// objectsTrip runs a storage through everything the uploader does with it.
// resumes says whether an upload that stopped goes on; sent counts the bytes
// the service received.
func objectsTrip(t *testing.T, o Objects, resumes bool, sent func() int64) {
	t.Helper()
	ctx := context.Background()
	const p = "may-nha-1a2b3c4d/Cửa trước/2026-12-31/14-15-30 person 15s.mp4"
	data := video(5000)
	state := ""
	keep := func(s string) { state = s }

	// The line drops past the middle.
	if _, err := o.Put(ctx, p, &cutoff{bytes.NewReader(data), 3600}, 5000, "", keep); err == nil {
		t.Fatal("an upload cut short succeeded")
	}
	if sent == nil {
		// A real server may still be clearing away what was cut short.
		time.Sleep(300 * time.Millisecond)
	}
	if _, err := o.Stat(ctx, Object{ID: "none", Path: p}); !errors.Is(err, ErrMissing) {
		t.Fatal("half a file is visible:", err)
	}
	if resumes && state == "" {
		t.Fatal("nothing kept to go on with")
	}
	before := int64(0)
	if sent != nil {
		before = sent()
	}
	got, err := o.Put(ctx, p, bytes.NewReader(data), 5000, state, keep)
	if err != nil {
		t.Fatal("going on:", err)
	}
	if sent != nil && resumes && sent()-before > 3000 {
		t.Errorf("sent %d bytes again instead of going on", sent()-before)
	}
	// The answer was lost: the same call must not fail or make a second file.
	if resumes {
		if got, err = o.Put(ctx, p, bytes.NewReader(data), 5000, state, keep); err != nil {
			t.Fatal("after a lost answer:", err)
		}
	}
	if st, err := o.Stat(ctx, got); err != nil || st.Size != 5000 {
		t.Fatalf("stat: %v %+v", err, st)
	}
	small, err := o.Put(ctx, "khac/nho.txt", strings.NewReader("abc"), 3, "", func(string) {})
	if err != nil {
		t.Fatal("small:", err)
	}
	walk := func(dir string) (out []Object) {
		if err := o.Walk(ctx, dir, func(x Object) error { out = append(out, x); return nil }); err != nil {
			t.Fatal("walk:", err)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
		return out
	}
	if l := walk(""); len(l) != 2 || l[0].Path != "khac/nho.txt" || l[1].Path != p || l[1].Size != 5000 {
		t.Fatalf("walk: %+v", l)
	}
	if l := walk("khac"); len(l) != 1 || l[0].Path != "khac/nho.txt" {
		t.Fatalf("walk of a folder: %+v", l)
	}
	if l := walk("chua-co"); len(l) != 0 {
		t.Fatalf("walk of nothing: %+v", l)
	}
	for _, off := range []int64{0, 1234} {
		r, err := o.Read(ctx, walk("")[1], off)
		if err != nil {
			t.Fatal("read:", err)
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil || !bytes.Equal(b, data[off:]) {
			t.Fatalf("read from %d: %v, %d bytes", off, err, len(b))
		}
	}
	if err := o.Remove(ctx, small); err != nil {
		t.Fatal("remove:", err)
	}
	if _, err := o.Stat(ctx, small); !errors.Is(err, ErrMissing) {
		t.Fatal("after remove:", err)
	}
	if _, err := o.Put(ctx, "../x", strings.NewReader("a"), 1, "", keep); err == nil {
		t.Fatal("a path out of the folder was accepted")
	}
}

func TestObjectsS3(t *testing.T) {
	old := s3Part
	s3Part = 1000
	t.Cleanup(func() { s3Part = old })
	files := &memFiles{m: map[string][]byte{}}
	parts := map[string][]byte{}
	open, sent := "", int64(0)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/bk"), "/")
		q := r.URL.Query()
		id := q.Get("uploadId")
		if id != "" && id != open {
			w.WriteHeader(404)
			return
		}
		switch {
		case r.Method == "POST" && q.Has("uploads"):
			open = "up1"
			fmt.Fprint(w, `<InitiateMultipartUploadResult><UploadId>up1</UploadId></InitiateMultipartUploadResult>`)
		case r.Method == "PUT" && id != "":
			b, err := io.ReadAll(r.Body)
			if err != nil {
				return
			}
			sent += int64(len(b))
			parts[q.Get("partNumber")] = b
			w.Header().Set("ETag", `"e`+q.Get("partNumber")+`"`)
		case r.Method == "GET" && id != "":
			fmt.Fprint(w, `<ListPartsResult><IsTruncated>false</IsTruncated>`)
			for n, b := range parts {
				fmt.Fprintf(w, `<Part><PartNumber>%s</PartNumber><ETag>"e%s"</ETag><Size>%d</Size></Part>`, n, n, len(b))
			}
			fmt.Fprint(w, `</ListPartsResult>`)
		case r.Method == "POST" && id != "":
			var c struct {
				Part []struct {
					PartNumber string
					ETag       string
				}
			}
			_ = xml.NewDecoder(r.Body).Decode(&c)
			var whole []byte
			for _, p := range c.Part {
				whole = append(whole, parts[p.PartNumber]...)
			}
			files.put(key, whole)
			open = ""
			fmt.Fprint(w, `<CompleteMultipartUploadResult/>`)
		case r.Method == "GET" && q.Get("list-type") == "2":
			fmt.Fprint(w, `<ListBucketResult>`)
			for _, n := range files.names() {
				if b, _ := files.get(n); strings.HasPrefix(n, q.Get("prefix")) {
					fmt.Fprintf(w, `<Contents><Key>%s</Key><Size>%d</Size></Contents>`, n, len(b))
				}
			}
			fmt.Fprint(w, `</ListBucketResult>`)
		case r.Method == "PUT":
			b, _ := io.ReadAll(r.Body)
			files.put(key, b)
		case r.Method == "GET" || r.Method == "HEAD":
			b, ok := files.get(key)
			if !ok {
				w.WriteHeader(404)
				return
			}
			serveBytes(w, r, b)
		case r.Method == "DELETE":
			files.del(key)
			w.WriteHeader(204)
		}
	}))
	defer s.Close()
	o, err := OpenObjects(S3, Saved{Params: Params{URL: s.URL, Bucket: "bk", User: "AK", Password: "SK"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	objectsTrip(t, o, true, func() int64 { return sent })
}

// serveBytes answers GET and HEAD with ranges.
func serveBytes(w http.ResponseWriter, r *http.Request, b []byte) {
	off := 0
	if v := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Range"), "bytes="), "-"); v != "" {
		off, _ = strconv.Atoi(v)
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(b)-off))
	if off > 0 {
		w.WriteHeader(206)
	}
	if r.Method != "HEAD" {
		w.Write(b[off:])
	}
}

func TestObjectsWebDAV(t *testing.T) {
	files := &memFiles{m: map[string][]byte{}}
	dirs := map[string]bool{"/dav/": true}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		parent := path.Dir(strings.TrimSuffix(p, "/")) + "/"
		switch r.Method {
		case "MKCOL":
			if dirs[p] {
				w.WriteHeader(405)
			} else if !dirs[parent] {
				w.WriteHeader(409)
			} else {
				dirs[p] = true
				w.WriteHeader(201)
			}
		case "PUT":
			if !dirs[parent] {
				w.WriteHeader(409)
				return
			}
			if b, err := io.ReadAll(r.Body); err == nil {
				files.put(p, b)
				w.WriteHeader(201)
			}
		case "MOVE":
			to, _ := url.Parse(r.Header.Get("Destination"))
			b, _ := files.get(p)
			files.put(to.Path, b)
			files.del(p)
			w.WriteHeader(201)
		case "PROPFIND":
			body, _ := io.ReadAll(r.Body)
			if bytes.Contains(body, []byte("quota")) {
				w.WriteHeader(207)
				fmt.Fprint(w, `<d:multistatus xmlns:d="DAV:"><d:response><d:href>/dav/</d:href><d:propstat><d:prop><d:quota-available-bytes>70</d:quota-available-bytes><d:quota-used-bytes>30</d:quota-used-bytes></d:prop></d:propstat></d:response></d:multistatus>`)
				return
			}
			b, isFile := files.get(p)
			if !isFile && !dirs[p] {
				w.WriteHeader(404)
				return
			}
			w.WriteHeader(207)
			fmt.Fprint(w, `<d:multistatus xmlns:d="DAV:">`)
			item := func(p string, n int, dir bool) {
				kind := ""
				if dir {
					kind = "<d:collection/>"
				}
				fmt.Fprintf(w, `<d:response><d:href>%s</d:href><d:propstat><d:prop><d:getcontentlength>%d</d:getcontentlength><d:getlastmodified>Fri, 25 Dec 2026 02:00:00 GMT</d:getlastmodified><d:resourcetype>%s</d:resourcetype></d:prop></d:propstat></d:response>`, (&url.URL{Path: p}).EscapedPath(), n, kind)
			}
			item(p, len(b), !isFile)
			if r.Header.Get("Depth") == "1" {
				for d := range dirs {
					if d != p && path.Dir(strings.TrimSuffix(d, "/"))+"/" == p {
						item(d, 0, true)
					}
				}
				for _, n := range files.names() {
					if path.Dir(n)+"/" == p {
						x, _ := files.get(n)
						item(n, len(x), false)
					}
				}
			}
			fmt.Fprint(w, `</d:multistatus>`)
		case "GET":
			b, _ := files.get(p)
			w.Write(b) // ignores Range, as some servers do
		case "DELETE":
			files.del(p)
			w.WriteHeader(204)
		}
	}))
	defer s.Close()
	o, err := OpenObjects(WebDAV, Saved{Params: Params{URL: s.URL + "/dav"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	objectsTrip(t, o, false, nil)
	if sp, err := o.Space(context.Background()); err != nil || sp != (Space{Used: 30, Total: 100}) {
		t.Fatalf("space: %v %+v", err, sp)
	}
}

func TestObjectsGoogleDrive(t *testing.T) {
	smallChunks(t)
	type file struct {
		name, parent string
		folder       bool
		data         []byte
		size         int
		done         bool
	}
	all := map[string]*file{}
	n, sent := 0, int64(0)
	var base string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/up/") && r.Header.Get("Authorization") != "Bearer AT" {
			w.WriteHeader(401)
			return
		}
		show := func(id string) map[string]any {
			f := all[id]
			m := map[string]any{"id": id, "name": f.name, "size": strconv.Itoa(len(f.data)), "modifiedTime": "2026-12-25T02:00:00Z", "mimeType": "video/mp4", "trashed": false}
			if f.folder {
				m["mimeType"] = folderType
				delete(m, "size")
			}
			if f.parent != "" {
				m["parents"] = []string{f.parent}
			}
			return m
		}
		var meta struct {
			Name, MimeType string
			Parents        []string
		}
		id := path.Base(r.URL.Path)
		switch {
		case r.Method == "POST":
			_ = json.NewDecoder(r.Body).Decode(&meta)
			n++
			id = "f" + strconv.Itoa(n)
			all[id] = &file{name: meta.Name, folder: meta.MimeType == folderType, done: meta.MimeType == folderType}
			if len(meta.Parents) > 0 {
				all[id].parent = meta.Parents[0]
			}
			w.Header().Set("Location", base+"/up/"+id)
			json.NewEncoder(w).Encode(map[string]any{"id": id})
		case r.Method == "PUT":
			f := all[id]
			if f == nil {
				w.WriteHeader(404)
				return
			}
			b, err := io.ReadAll(r.Body)
			if err != nil {
				return
			}
			sent += int64(len(b))
			f.data = append(f.data, b...)
			_, total, _ := strings.Cut(r.Header.Get("Content-Range"), "/")
			if strconv.Itoa(len(f.data)) == total {
				f.done = true
				json.NewEncoder(w).Encode(show(id))
				return
			}
			if len(f.data) > 0 {
				w.Header().Set("Range", fmt.Sprintf("bytes=0-%d", len(f.data)-1))
			}
			w.WriteHeader(308)
		case r.Method == "GET" && id == "files":
			q := r.URL.Query().Get("q")
			var l []map[string]any
			for id, f := range all {
				if f.done && (!strings.Contains(q, "name=") || strings.Contains(q, "name='"+f.name+"'") && f.folder == strings.Contains(q, "mimeType=") && (f.parent == "" || strings.Contains(q, "'"+f.parent+"' in parents"))) {
					l = append(l, show(id))
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"files": l})
		case r.Method == "GET" && id == "about":
			fmt.Fprint(w, `{"storageQuota":{"limit":"100","usage":"40"}}`)
		case all[id] == nil || !all[id].done:
			w.WriteHeader(404)
		case r.Method == "GET" && r.URL.Query().Get("alt") == "media":
			serveBytes(w, r, all[id].data)
		case r.Method == "GET":
			json.NewEncoder(w).Encode(show(id))
		case r.Method == "DELETE":
			delete(all, id)
			w.WriteHeader(204)
		}
	}))
	defer s.Close()
	base = s.URL
	a, u := gdriveAPI, gdriveUpload
	gdriveAPI, gdriveUpload = s.URL, s.URL
	t.Cleanup(func() { gdriveAPI, gdriveUpload = a, u })
	o := &driveObjects{g: &gdrive{api: api{tok: testTokens(t)}}}
	objectsTrip(t, o, true, func() int64 { return sent })
	if sp, err := o.Space(context.Background()); err != nil || sp != (Space{Used: 40, Total: 100}) {
		t.Fatalf("space: %v %+v", err, sp)
	}
	folders := 0
	for _, f := range all {
		if f.folder {
			folders++
		}
	}
	if folders != 5 { // VNVR Recordings, computer, camera, day; khac
		t.Errorf("%d folders", folders)
	}
	// A file sent again is a second one of that name until the first is removed.
	ctx := context.Background()
	send := func(p, text string) Object {
		x, err := o.Put(ctx, p, strings.NewReader(text), int64(len(text)), "", func(string) {})
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	old, other := send("pc/key.age", "old"), send("pc2/key.age", "other")
	x := send("pc/key.age", "new")
	if err := KeepOne(ctx, o, x); err != nil {
		t.Fatal(err)
	}
	if all[old.ID] != nil || all[x.ID] == nil || all[other.ID] == nil {
		t.Errorf("kept the wrong one: old %v, new %v, other %v", all[old.ID], all[x.ID], all[other.ID])
	}
}

func TestOffline(t *testing.T) {
	_, local := os.ReadFile(filepath.Join(t.TempDir(), "none", "x"))
	for _, err := range []error{local, &fs.PathError{Op: "read", Path: "x", Err: syscall.EIO}, fmt.Errorf("x: %w", &fs.PathError{Op: "open", Path: "x", Err: syscall.EACCES}), ErrFull} {
		if Offline(err) {
			t.Errorf("%v is not the line", err)
		}
	}
	for _, err := range []error{&net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}, &net.DNSError{}, io.ErrUnexpectedEOF} {
		if !Offline(err) {
			t.Errorf("%v is the line", err)
		}
	}
}

func TestObjectsOneDrive(t *testing.T) {
	smallChunks(t)
	files := &memFiles{m: map[string][]byte{}}
	dirs := map[string]bool{"": true}
	pending := map[string][]byte{}
	sent := int64(0)
	var base string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const root = "/me/drive/special/approot"
		if p, ok := strings.CutPrefix(r.URL.Path, "/up/"); ok {
			if r.Header.Get("Authorization") != "" {
				t.Error("token sent to an upload address")
			}
			got, known := pending[p]
			if !known {
				w.WriteHeader(404)
				return
			}
			if r.Method == "PUT" {
				b, err := io.ReadAll(r.Body)
				if err != nil {
					return
				}
				sent += int64(len(b))
				got = append(got, b...)
				pending[p] = got
				if _, total, _ := strings.Cut(r.Header.Get("Content-Range"), "/"); strconv.Itoa(len(got)) == total {
					files.put(p, got)
					delete(pending, p)
					w.WriteHeader(201)
					json.NewEncoder(w).Encode(map[string]any{"id": p, "name": path.Base(p), "size": len(got)})
					return
				}
				w.WriteHeader(202)
			}
			fmt.Fprintf(w, `{"nextExpectedRanges":["%d-"]}`, len(got))
			return
		}
		if id, ok := strings.CutPrefix(r.URL.Path, "/me/drive/items/"); ok {
			switch {
			case strings.HasSuffix(id, "/permanentDelete"):
				w.WriteHeader(400) // not offered here: the recycle bin is used
			case r.Method == "DELETE":
				files.del(id)
				w.WriteHeader(204)
			default:
				b, _ := files.get(strings.TrimSuffix(id, "/content"))
				serveBytes(w, r, b)
			}
			return
		}
		if r.URL.Path == "/me/drive" {
			fmt.Fprint(w, `{"quota":{"total":100,"used":25}}`)
			return
		}
		p := strings.TrimPrefix(r.URL.Path, root)
		p, op, _ := strings.Cut(strings.TrimPrefix(p, ":/"), ":")
		if p == "/children" {
			p, op = "", "/children"
		}
		switch {
		case r.Method == "POST" && op == "/children":
			var m struct{ Name string }
			_ = json.NewDecoder(r.Body).Decode(&m)
			at := path.Join(p, m.Name)
			if !dirs[p] {
				w.WriteHeader(404)
			} else if dirs[at] {
				w.WriteHeader(409)
			} else {
				dirs[at] = true
				w.WriteHeader(201)
			}
		case r.Method == "POST" && op == "/createUploadSession":
			if !dirs[path.Dir(p)] {
				w.WriteHeader(404)
				return
			}
			pending[p] = []byte{}
			json.NewEncoder(w).Encode(map[string]any{"uploadUrl": base + "/up/" + (&url.URL{Path: p}).EscapedPath()})
		case r.Method == "GET" && op == "/children":
			if !dirs[p] {
				w.WriteHeader(404)
				return
			}
			var l []map[string]any
			for d := range dirs {
				if d != "" && d != p && path.Dir(d) == p {
					l = append(l, map[string]any{"id": d, "name": path.Base(d), "folder": map[string]any{}})
				}
			}
			for _, f := range files.names() {
				if path.Dir(f) == p {
					b, _ := files.get(f)
					l = append(l, map[string]any{"id": f, "name": path.Base(f), "size": len(b), "file": map[string]any{}})
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"value": l})
		default:
			b, ok := files.get(p)
			if !ok {
				w.WriteHeader(404)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"id": p, "name": path.Base(p), "size": len(b)})
		}
	}))
	defer s.Close()
	base = s.URL
	old := graphAPI
	graphAPI = s.URL
	t.Cleanup(func() { graphAPI = old })
	o := &oneObjects{o: &onedrive{api: api{tok: testTokens(t)}}}
	objectsTrip(t, o, true, func() int64 { return sent })
	if sp, err := o.Space(context.Background()); err != nil || sp != (Space{Used: 25, Total: 100}) {
		t.Fatalf("space: %v %+v", err, sp)
	}
}

func TestObjectsDropbox(t *testing.T) {
	old := dropChunk
	dropChunk = 1000
	t.Cleanup(func() { dropChunk = old })
	files := &memFiles{m: map[string][]byte{}}
	sessions := map[string][]byte{}
	sent, full := int64(0), false
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var arg struct {
			Path   string
			Cursor json.RawMessage
			Commit struct{ Path string }
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		if h := r.Header.Get("Dropbox-API-Arg"); h != "" {
			_ = json.Unmarshal([]byte(h), &arg)
		} else {
			_ = json.Unmarshal(body, &arg)
		}
		var cur struct {
			SessionID string `json:"session_id"`
			Offset    int
		}
		_ = json.Unmarshal(arg.Cursor, &cur)
		show := func(p string) map[string]any {
			b, _ := files.get(p)
			return map[string]any{".tag": "file", "id": "id:" + p, "name": path.Base(p), "path_display": p, "size": len(b), "server_modified": "2026-12-25T02:00:00Z"}
		}
		conflict := func(s string) { w.WriteHeader(409); fmt.Fprint(w, s) }
		_, exists := files.get(arg.Path)
		switch strings.TrimPrefix(r.URL.Path, "/files/") {
		case "upload_session/start":
			id := "s" + strconv.Itoa(len(sessions)+1)
			sessions[id] = []byte{}
			json.NewEncoder(w).Encode(map[string]any{"session_id": id})
		case "upload_session/append_v2":
			b, ok := sessions[cur.SessionID]
			if !ok {
				conflict(`{"error":{".tag":"not_found"}}`)
			} else if cur.Offset != len(b) {
				conflict(fmt.Sprintf(`{"error":{".tag":"incorrect_offset","correct_offset":%d}}`, len(b)))
			} else {
				sent += int64(len(body))
				sessions[cur.SessionID] = append(b, body...)
				fmt.Fprint(w, "null")
			}
		case "upload_session/finish":
			b, ok := sessions[cur.SessionID]
			if !ok {
				conflict(`{"error":{".tag":"lookup_failed","lookup_failed":{".tag":"not_found"}}}`)
			} else if full {
				conflict(`{"error_summary":"path/insufficient_space/..","error":{".tag":"path"}}`)
			} else {
				files.put(arg.Commit.Path, b)
				delete(sessions, cur.SessionID)
				json.NewEncoder(w).Encode(show(arg.Commit.Path))
			}
		case "get_metadata", "delete_v2", "download":
			if !exists {
				conflict(`{"error_summary":"path/not_found/.."}`)
			} else if strings.HasSuffix(r.URL.Path, "delete_v2") {
				files.del(arg.Path)
				fmt.Fprint(w, "{}")
			} else if strings.HasSuffix(r.URL.Path, "download") {
				b, _ := files.get(arg.Path)
				serveBytes(w, r, b)
			} else {
				json.NewEncoder(w).Encode(show(arg.Path))
			}
		case "list_folder":
			var l []map[string]any
			for _, n := range files.names() {
				if strings.HasPrefix(n, arg.Path+"/") {
					l = append(l, show(n))
				}
			}
			if l == nil {
				conflict(`{"error_summary":"path/not_found/"}`)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"entries": l})
		case "/users/get_space_usage":
			fmt.Fprint(w, `{"used":10,"allocation":{"allocated":100}}`)
		}
	}))
	defer s.Close()
	a, c := dropboxRPC, dropboxContent
	dropboxRPC, dropboxContent = s.URL, s.URL+"/"
	dropboxContent = s.URL
	t.Cleanup(func() { dropboxRPC, dropboxContent = a, c })
	// The two hosts differ in reality; here a path tells them apart.
	dropboxContent = strings.Replace(s.URL, "127.0.0.1", "localhost", 1)
	o := dropObjects{&dropbox{api: api{tok: testTokens(t)}}}
	objectsTrip(t, o, true, func() int64 { return sent })
	if sp, err := o.Space(context.Background()); err != nil || sp != (Space{Used: 10, Total: 100}) {
		t.Fatalf("space: %v %+v", err, sp)
	}
	full = true
	if _, err := o.Put(context.Background(), "a/b.mp4", bytes.NewReader(video(10)), 10, "", func(string) {}); !errors.Is(err, ErrFull) {
		t.Fatal("full:", err)
	}
}

func TestStorageAnswers(t *testing.T) {
	status, body, after := 0, "", ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", after)
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	defer s.Close()
	o, _ := OpenObjects(S3, Saved{Params: Params{URL: s.URL, Bucket: "bk", User: "AK", Password: "SK"}}, nil)
	put := func() error {
		_, err := o.Put(context.Background(), "a.mp4", strings.NewReader("abc"), 3, "", func(string) {})
		return err
	}
	status, after = 503, "120"
	var busy *BusyError
	if err := put(); !errors.Is(err, ErrBusy) || !errors.As(err, &busy) || busy.After.Seconds() != 120 {
		t.Errorf("503: %v", err)
	}
	status = 507
	if err := put(); !errors.Is(err, ErrFull) {
		t.Errorf("507: %v", err)
	}
	status, body = 403, "<Error><Code>AccessDenied</Code><Message>Cannot upload files, storage cap exceeded.</Message></Error>"
	if err := put(); !errors.Is(err, ErrFull) {
		t.Errorf("cap: %v", err)
	}
	body = "<Error><Code>InvalidAccessKeyId</Code></Error>"
	if err := put(); !errors.Is(err, ErrLogin) {
		t.Errorf("key: %v", err)
	}
}

// TestObjectsReal runs against a server started by hand, for example MinIO
// or `rclone serve`: VNVR_TEST_S3 or VNVR_TEST_WEBDAV hold
// "address,user,password[,bucket]".
func TestObjectsReal(t *testing.T) {
	for env, k := range map[string]Kind{"VNVR_TEST_S3": S3, "VNVR_TEST_WEBDAV": WebDAV} {
		v := strings.Split(os.Getenv(env), ",")
		if len(v) < 3 {
			continue
		}
		t.Run(string(k), func(t *testing.T) {
			p := Params{URL: v[0], User: v[1], Password: v[2]}
			if len(v) > 3 {
				p.Bucket = v[3]
			}
			o, err := OpenObjects(k, Saved{Params: p}, nil)
			if err != nil {
				t.Fatal(err)
			}
			objectsTrip(t, o, false, nil)
			if k != S3 {
				return
			}
			// Three real parts, the line dropping in the last.
			ctx, data, state := context.Background(), video(40<<20), ""
			keep := func(s string) { state = s }
			if _, err := o.Put(ctx, "lon/a b.mp4", &cutoff{bytes.NewReader(data), 35 << 20}, int64(len(data)), "", keep); err == nil || state == "" {
				t.Fatal("cut:", err)
			}
			x, err := o.Put(ctx, "lon/a b.mp4", bytes.NewReader(data), int64(len(data)), state, keep)
			if err != nil {
				t.Fatal(err)
			}
			if x, err = o.Put(ctx, "lon/a b.mp4", bytes.NewReader(data), int64(len(data)), state, keep); err != nil || x.Size != int64(len(data)) {
				t.Fatal("lost answer:", err)
			}
			r, err := o.Read(ctx, x, 20<<20)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			if b, err := io.ReadAll(r); err != nil || !bytes.Equal(b, data[20<<20:]) {
				t.Fatal("read back:", err)
			}
		})
	}
}
