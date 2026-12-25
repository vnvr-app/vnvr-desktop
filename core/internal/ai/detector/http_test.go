package detector

import (
	"context"
	"errors"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/pipeline"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

func plugin(t *testing.T, url string, classes map[string]string) *Plugin {
	t.Helper()
	cfg := &HTTPConfig{Name: "test", URL: url, Classes: classes, TimeoutMs: 500}
	if err := cfg.Validate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return NewPlugin(cfg)
}

func TestPluginDetect(t *testing.T) {
	var gotW, gotH int
	var gotConf string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, _, err := r.FormFile("image")
		if err != nil {
			http.Error(w, "no image", 400)
			return
		}
		cfg, err := jpeg.DecodeConfig(f)
		if err != nil {
			http.Error(w, "bad jpeg", 400)
			return
		}
		gotW, gotH, gotConf = cfg.Width, cfg.Height, r.FormValue("min_confidence")
		_, _ = io.WriteString(w, `{"success":true,"predictions":[
			{"label":"person","confidence":0.91,"x_min":10,"y_min":20,"x_max":110,"y_max":220},
			{"label":"fire","confidence":0.8,"x_min":0,"y_min":0,"x_max":50,"y_max":50},
			{"label":"dog","confidence":0.9,"x_min":0,"y_min":0,"x_max":50,"y_max":50},
			{"label":"person","confidence":0.2,"x_min":300,"y_min":0,"x_max":350,"y_max":50}]}`)
	}))
	defer srv.Close()
	p := plugin(t, srv.URL+"/v1/vision/detection", map[string]string{"person": "person", "fire": "fire"})
	if got := strings.Join(p.cfg.ClassNames(), ","); got != "fire,person" {
		t.Fatalf("classes %s", got)
	}
	// 2560x1440: sent at 1280x720, so boxes come back doubled.
	dets, err := p.NewDetector().Detect(vision.NewRGB(2560, 1440))
	if err != nil {
		t.Fatal(err)
	}
	if gotW != 1280 || gotH != 720 || gotConf != "0.4" {
		t.Fatalf("sent %dx%d conf %q", gotW, gotH, gotConf)
	}
	if len(dets) != 2 || dets[0].Class != vision.Person || dets[1].Class.String() != "fire" {
		t.Fatalf("dets %+v", dets)
	}
	near(t, dets[0].Box, vision.Box{X1: 20, Y1: 40, X2: 220, Y2: 440})
}

func TestPluginDefaultClasses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"success":true,"predictions":[{"label":"motorbike","confidence":0.9,"x_min":1,"y_min":1,"x_max":60,"y_max":60},
			{"label":"dog","confidence":0.9,"x_min":100,"y_min":1,"x_max":160,"y_max":60}]}`)
	}))
	defer srv.Close()
	dets, err := plugin(t, srv.URL, nil).Detect(context.Background(), vision.NewRGB(320, 240))
	if err != nil || len(dets) != 1 || dets[0].Class != vision.Motorcycle {
		t.Fatalf("dets %+v %v", dets, err)
	}
}

func TestPluginErrors(t *testing.T) {
	big := `{"success":true,"predictions":[],"pad":"` + strings.Repeat("x", MaxResponseBytes) + `"}`
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("redirect followed")
	}))
	defer target.Close()
	for name, tc := range map[string]struct {
		h    http.HandlerFunc
		want string
	}{
		"status": {func(w http.ResponseWriter, r *http.Request) { http.Error(w, "nope", 500) }, "HTTP 500"},
		"failure": {func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"success":false,"error":"out of memory"}`)
		}, "plugin failed: out of memory"},
		"bad json": {func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, `{"success":tru`) }, "not valid JSON"},
		"no flag":  {func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, `{"predictions":[]}`) }, "not valid JSON"},
		"oversize": {func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, big) }, "larger than 1 MB"},
		"redirect": {func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) }, "redirect"},
		"timeout": {func(w http.ResponseWriter, r *http.Request) {
			// Read the request so the server notices the client hanging up.
			_, _ = io.Copy(io.Discard, r.Body)
			select {
			case <-r.Context().Done():
			case <-t.Context().Done():
			}
		}, "in time"},
	} {
		srv := httptest.NewServer(tc.h)
		p := plugin(t, srv.URL, nil)
		p.cfg.TimeoutMs = 200
		_, err := p.Detect(context.Background(), vision.NewRGB(64, 48))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err %v, want %q", name, err, tc.want)
		}
		if err != nil && strings.Contains(err.Error(), "127.0.0.1") {
			t.Errorf("%s: error shows the address: %v", name, err)
		}
		srv.Close()
	}
}

func TestPluginDetectorSkipsThenFails(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		http.Error(w, "busy", 503)
	}))
	defer srv.Close()
	d := plugin(t, srv.URL, nil).NewDetector()
	for i := 1; i < MaxFailures; i++ {
		if _, err := d.Detect(vision.NewRGB(32, 32)); !errors.Is(err, pipeline.ErrSkipFrame) {
			t.Fatalf("failure %d: %v", i, err)
		}
	}
	_, err := d.Detect(vision.NewRGB(32, 32))
	if err == nil || errors.Is(err, pipeline.ErrSkipFrame) {
		t.Fatalf("failure %d: %v", MaxFailures, err)
	}
	if n.Load() != MaxFailures {
		t.Fatalf("requests %d", n.Load())
	}
}

func TestPluginURLRules(t *testing.T) {
	old := lookupIP
	defer func() { lookupIP = old }()
	lookupIP = func(_ context.Context, host string) ([]netip.Addr, error) {
		switch host {
		case "nas.lan":
			return []netip.Addr{netip.MustParseAddr("192.168.1.9")}, nil
		case "mixed.lan":
			return []netip.Addr{netip.MustParseAddr("10.0.0.2"), netip.MustParseAddr("93.184.216.34")}, nil
		case "example.com":
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		}
		return nil, errors.New("no such host")
	}
	ok := []string{
		"http://127.0.0.1:32168/v1/vision/detection", "https://[::1]/x", "http://10.1.2.3/", "http://172.16.0.1/",
		"http://172.31.255.255/", "http://192.168.1.50:5000/v1/vision/detection", "http://[fd00::1]/", "http://gpu-box.local:32168/",
		"http://nas.lan/", "http://user:secret@192.168.1.5/",
	}
	bad := []string{
		"ftp://192.168.1.5/", "file:///etc/passwd", "http://8.8.8.8/", "http://172.32.0.1/", "http://169.254.1.1/",
		"http://0.0.0.0/", "http://[2001:db8::1]/", "http://example.com/", "http://mixed.lan/", "http://unknown.lan/",
		"http:///nohost", "192.168.1.5:80", "http://[::ffff:8.8.8.8]/",
	}
	for _, u := range ok {
		if err := checkURL(context.Background(), u); err != nil {
			t.Errorf("%s refused: %v", u, err)
		}
	}
	for _, u := range bad {
		if err := checkURL(context.Background(), u); err == nil {
			t.Errorf("%s accepted", u)
		}
	}
}

func TestHTTPConfigRanges(t *testing.T) {
	for name, c := range map[string]HTTPConfig{
		"timeout low":  {URL: "http://127.0.0.1/", TimeoutMs: 100},
		"timeout high": {URL: "http://127.0.0.1/", TimeoutMs: 20000},
		"conf":         {URL: "http://127.0.0.1/", MinConfidence: 1.5},
		"class":        {URL: "http://127.0.0.1/", Classes: map[string]string{"Fire": "FIRE"}},
		"empty":        {URL: "http://127.0.0.1/", Classes: map[string]string{}},
		"id":           {URL: "http://127.0.0.1/", ID: "builtin"},
	} {
		if err := c.Validate(context.Background()); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	c := HTTPConfig{URL: "http://127.0.0.1/"}
	if err := c.Validate(context.Background()); err != nil || c.TimeoutMs != 2000 || c.MinConfidence != 0.4 || c.Name == "" {
		t.Fatalf("defaults %+v %v", c, err)
	}
}
