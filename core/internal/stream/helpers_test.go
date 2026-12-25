package stream

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestMain lets the test binary act as a fake go2rtc for the Sidecar tests.
func TestMain(m *testing.M) {
	if os.Getenv("STREAM_FAKE_GO2RTC") == "1" {
		fakeGo2rtcMain()
		return
	}
	os.Exit(m.Run())
}

// fakeGo2rtcMain parses "-config <json>" and serves a tiny go2rtc API.
func fakeGo2rtcMain() {
	var raw string
	for i, a := range os.Args {
		if a == "-config" && i+1 < len(os.Args) {
			raw = os.Args[i+1]
		}
	}
	var cfg struct {
		API struct {
			Listen, Username, Password string
		} `json:"api"`
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		fmt.Fprintln(os.Stderr, "bad config")
		os.Exit(2)
	}
	if os.Getenv("STREAM_FAKE_FAIL") == "1" {
		os.Exit(3)
	}
	f := newFakeAPI(cfg.API.Username, cfg.API.Password)
	fmt.Println("fake go2rtc password=" + cfg.API.Password + " src=rtsp://admin:secret@192.0.2.1/x")
	if err := http.ListenAndServe(cfg.API.Listen, f); err != nil {
		os.Exit(4)
	}
}

// fakeAPI is a go2rtc HTTP API stand-in.
type fakeAPI struct {
	user, pass string

	mu      sync.Mutex
	streams map[string]string
	offers  []string // SDP offers received on /api/webrtc
	wsQuery []url.Values
	wsHdr   []http.Header
	codec   string
}

func newFakeAPI(user, pass string) *fakeAPI {
	return &fakeAPI{user: user, pass: pass, streams: map[string]string{}, codec: "H264"}
}

const fakeUfrag = "fakeUfragABCDEFG"

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if u, p, ok := r.BasicAuth(); !ok || u != f.user || p != f.pass {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	q := r.URL.Query()
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.URL.Path {
	case "/api":
		w.Write([]byte(`{"version":"fake"}`))
	case "/api/streams":
		switch r.Method {
		case http.MethodPut:
			f.streams[q.Get("name")] = q.Get("src")
			http.Error(w, "config file disabled", http.StatusBadRequest)
		case http.MethodDelete:
			delete(f.streams, q.Get("src"))
			http.Error(w, "config file disabled", http.StatusBadRequest)
		case http.MethodGet:
			if src := q.Get("src"); src != "" {
				if _, ok := f.streams[src]; !ok {
					http.Error(w, "", http.StatusNotFound)
					return
				}
				fmt.Fprintf(w, `{"producers":[{"receivers":[{"codec":{"codec_name":%q,"codec_type":"video"}}]}]}`, f.codec)
				return
			}
			out := map[string]any{}
			for k := range f.streams {
				out[k] = map[string]any{"producers": []any{}}
			}
			json.NewEncoder(w).Encode(out)
		}
	case "/api/webrtc":
		if _, ok := f.streams[q.Get("src")]; !ok {
			http.Error(w, "stream not found", http.StatusNotFound)
			return
		}
		b, _ := io.ReadAll(r.Body)
		f.offers = append(f.offers, string(b))
		w.Header().Set("Content-Type", "application/sdp")
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, "v=0\r\no=- 1 1 IN IP4 0.0.0.0\r\ns=-\r\nt=0 0\r\na=group:BUNDLE 0\r\n"+
			"m=video 9 UDP/TLS/RTP/SAVPF 96\r\nc=IN IP4 0.0.0.0\r\na=mid:0\r\na=ice-ufrag:"+fakeUfrag+"\r\na=ice-pwd:x\r\n"+
			"a=candidate:1 1 udp 2130706431 127.0.0.1 8555 typ host\r\na=candidate:2 1 udp 2130706431 192.0.2.10 8555 typ host\r\na=end-of-candidates\r\n")
	case "/api/ws":
		f.wsQuery = append(f.wsQuery, q)
		f.wsHdr = append(f.wsHdr, r.Header.Clone())
		f.mu.Unlock()
		defer f.mu.Lock()
		hj, ok := w.(http.Hijacker)
		if !ok {
			return
		}
		conn, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " +
			wsAccept(r.Header.Get("Sec-WebSocket-Key")) + "\r\n\r\n")
		rw.Flush()
		// Echo raw bytes: the gateway proxy is byte-transparent.
		io.Copy(conn, rw)
	default:
		http.NotFound(w, r)
	}
}

type fakeUpstream struct {
	mu sync.Mutex
	ep Endpoint
}

func (u *fakeUpstream) Endpoint() (Endpoint, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.ep.APIURL == "" {
		return Endpoint{}, ErrNotRunning
	}
	return u.ep, nil
}

// --- minimal WebSocket client for tests ---

type wsConn struct {
	c  net.Conn
	br *bufio.Reader
}

// dialWS opens a WebSocket; it returns the HTTP status on a refused upgrade.
func dialWS(addr, path, origin string, headers ...string) (*wsConn, int, error) {
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		return nil, 0, err
	}
	key := make([]byte, 16)
	rand.Read(key)
	req := "GET " + path + " HTTP/1.1\r\nHost: " + addr + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: " + base64.StdEncoding.EncodeToString(key) + "\r\n"
	if origin != "" {
		req += "Origin: " + origin + "\r\n"
	}
	for _, h := range headers {
		req += h + "\r\n"
	}
	c.Write([]byte(req + "\r\n"))
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		c.Close()
		return nil, 0, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		c.Close()
		return nil, resp.StatusCode, nil
	}
	return &wsConn{c: c, br: br}, resp.StatusCode, nil
}

func (w *wsConn) writeText(s string) error {
	p := []byte(s)
	hdr := []byte{0x81}
	switch {
	case len(p) < 126:
		hdr = append(hdr, 0x80|byte(len(p)))
	default:
		hdr = append(hdr, 0x80|126, byte(len(p)>>8), byte(len(p)))
	}
	mask := []byte{1, 2, 3, 4}
	hdr = append(hdr, mask...)
	for i := range p {
		p[i] ^= mask[i%4]
	}
	_, err := w.c.Write(append(hdr, p...))
	return err
}

// readFrame reads one unmasked server frame.
func (w *wsConn) readFrame() (op byte, payload []byte, err error) {
	var h [2]byte
	if _, err = io.ReadFull(w.br, h[:]); err != nil {
		return
	}
	op = h[0] & 0x0F
	n := uint64(h[1] & 0x7F)
	switch n {
	case 126:
		var b [2]byte
		if _, err = io.ReadFull(w.br, b[:]); err != nil {
			return
		}
		n = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		if _, err = io.ReadFull(w.br, b[:]); err != nil {
			return
		}
		n = binary.BigEndian.Uint64(b[:])
	}
	if h[1]&0x80 != 0 {
		return 0, nil, errors.New("masked server frame")
	}
	if n > 16<<20 {
		return 0, nil, errors.New("frame too large")
	}
	payload = make([]byte, n)
	_, err = io.ReadFull(w.br, payload)
	return
}

func (w *wsConn) close() { w.c.Close() }

// stunBinding builds a STUN binding request with a USERNAME attribute.
func stunBinding(username string) []byte {
	u := []byte(username)
	pad := (4 - len(u)%4) % 4
	attr := make([]byte, 4+len(u)+pad)
	binary.BigEndian.PutUint16(attr[0:2], 0x0006)
	binary.BigEndian.PutUint16(attr[2:4], uint16(len(u)))
	copy(attr[4:], u)
	b := make([]byte, 20, 20+len(attr))
	binary.BigEndian.PutUint16(b[0:2], 0x0001)
	binary.BigEndian.PutUint16(b[2:4], uint16(len(attr)))
	binary.BigEndian.PutUint32(b[4:8], stunMagic)
	rand.Read(b[8:20])
	return append(b, attr...)
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }

func wsAccept(key string) string {
	h := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	return base64.StdEncoding.EncodeToString(h[:])
}
