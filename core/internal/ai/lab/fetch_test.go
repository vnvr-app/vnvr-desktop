package lab

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestParsePlaylist(t *testing.T) {
	master := parsePlaylist([]byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=12000000,RESOLUTION=3840x2160\n4k.m3u8\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=5000000,CODECS=\"avc1.640028,mp4a.40.2\",RESOLUTION=1920x1080\nhd.m3u8\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=800000\nsd.m3u8\n"))
	if len(master.variants) != 3 || pickVariant(master.variants).uri != "hd.m3u8" {
		t.Fatalf("variants %+v", master.variants)
	}
	if v := pickVariant([]variant{{"a", 9e6}, {"b", 10e6}}); v.uri != "a" {
		t.Fatalf("all too big: the smallest, got %s", v.uri)
	}
	media := parsePlaylist([]byte("#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXT-X-MEDIA-SEQUENCE:7\n#EXT-X-MAP:URI=\"init.mp4\"\n#EXTINF:4.0,\ns7.m4s\n#EXTINF:3.5,\ns8.m4s\n#EXT-X-ENDLIST\n"))
	if media.seq != 7 || media.target != 4 || !media.ended || media.init != "init.mp4" || len(media.segments) != 2 || media.segments[1].dur != 3.5 {
		t.Fatalf("media %+v", media)
	}
	if !parsePlaylist([]byte("#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"k\"\n#EXTINF:2,\na.ts\n")).key {
		t.Fatal("encryption not seen")
	}
	if parsePlaylist([]byte("#EXTM3U\n#EXT-X-KEY:METHOD=NONE\n")).key {
		t.Fatal("METHOD=NONE is not encrypted")
	}
}

// A live HLS stream: the playlist grows; the lab starts near its end and
// stops after the length asked.
func TestFetchLiveHLS(t *testing.T) {
	var reloads atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/live/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		n := int(reloads.Add(1))
		fmt.Fprintf(w, "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:%d\n", n)
		for i := n; i < n+5; i++ {
			fmt.Fprintf(w, "#EXTINF:1.0,\nseg%d.ts\n", i)
		}
	})
	mux.HandleFunc("/live/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "[%s]", strings.TrimPrefix(r.URL.Path, "/live/"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	u, _ := url.Parse(srv.URL + "/live/index.m3u8")
	dst := filepath.Join(t.TempDir(), "video")
	var last float64
	p, err := fetchHTTP(context.Background(), srv.Client(), u, 4, dst, func(f float64) { last = f })
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	// Starts 3 segments from the end (seg3..seg5), then follows the playlist.
	if !strings.HasPrefix(string(b), "[seg3.ts][seg4.ts][seg5.ts]") || strings.Count(string(b), "[") != 4 || last != 1 {
		t.Fatalf("got %q, progress %v", b, last)
	}
}

func TestFetchVODWithMaster(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/m.m3u8", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=2000000\nv/hd.m3u8\n")
	})
	mux.HandleFunc("/v/hd.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-MAP:URI=\"init.mp4\"\n#EXTINF:2,\na.m4s\n#EXTINF:2,\nb.m4s\n#EXT-X-ENDLIST\n")
	})
	mux.HandleFunc("/v/", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, r.URL.Path) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	u, _ := url.Parse(srv.URL + "/m.m3u8")
	p, err := fetchHTTP(context.Background(), srv.Client(), u, 60, filepath.Join(t.TempDir(), "video"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "/v/init.mp4/v/a.m4s/v/b.m4s" {
		t.Fatalf("got %q", b)
	}
}

func TestFetchRefuses(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/enc.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"k\"\n#EXTINF:2,\na.ts\n")
	})
	mux.HandleFunc("/file.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXTINF:2,\nfile:///etc/passwd\n#EXT-X-ENDLIST\n")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	dir := t.TempDir()
	u, _ := url.Parse(srv.URL + "/enc.m3u8")
	if _, err := fetchHTTP(context.Background(), srv.Client(), u, 10, filepath.Join(dir, "a"), nil); !errors.Is(err, errEncrypted) {
		t.Fatalf("encrypted: %v", err)
	}
	u, _ = url.Parse(srv.URL + "/file.m3u8")
	if _, err := fetchHTTP(context.Background(), srv.Client(), u, 10, filepath.Join(dir, "b"), nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a playlist pointing at a local file: %v", err)
	}
	u, _ = url.Parse(srv.URL + "/missing.mp4")
	if _, err := fetchHTTP(context.Background(), srv.Client(), u, 10, filepath.Join(dir, "c"), nil); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("404: %v", err)
	}
}

func TestFetchFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "6")
		fmt.Fprint(w, "\x00\x00\x00\x18ft")
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL + "/clip.mp4")
	var last float64
	p, err := fetchHTTP(context.Background(), srv.Client(), u, 60, filepath.Join(t.TempDir(), "video"), func(f float64) { last = f })
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); len(b) != 6 || last != 1 {
		t.Fatalf("%q %v", b, last)
	}
}
