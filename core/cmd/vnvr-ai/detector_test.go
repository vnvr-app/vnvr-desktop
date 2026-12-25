package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeJSON(t *testing.T, v any) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "det.json")
	b, _ := json.Marshal(v)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCheckHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"success":true,"predictions":[]}`)
	}))
	defer srv.Close()
	r := checkHTTP(writeJSON(t, map[string]any{"name": "Box", "url": srv.URL + "/v1/vision/detection"}))
	if !r.OK || r.Name != "Box" || r.Ms == nil || r.Error != "" {
		t.Fatalf("result %+v", r)
	}
	b, _ := json.Marshal(r)
	if !strings.HasPrefix(string(b), `{"ok":true,"name":"Box","ms":`) {
		t.Fatalf("line %s", b)
	}

	r = checkHTTP(writeJSON(t, map[string]any{"type": "pack", "dir": "/x"}))
	if r.OK || r.Error == "" {
		t.Fatalf("pack file accepted: %+v", r)
	}
	r = checkHTTP(writeJSON(t, map[string]any{"url": "http://8.8.8.8/"}))
	if b, _ := json.Marshal(r); r.OK || string(b) != `{"ok":false,"error":"plugin address must be this computer or a private LAN address"}` {
		t.Fatalf("line %s", b)
	}
}

func TestCheckPackBadFolder(t *testing.T) {
	r := checkPack(t.TempDir(), "", false, 1)
	if r.OK || !strings.Contains(r.Error, "vnvr-model.json") {
		t.Fatalf("result %+v", r)
	}
}

func TestSetupDetectorHTTP(t *testing.T) {
	eng, info, cleanup, err := setupDetector(writeJSON(t, map[string]any{"type": "http", "name": "GPU box", "url": "http://127.0.0.1:9/"}), "", false, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if info.model != "GPU box" || info.provider != "http" || eng.NewDetector() == eng.NewDetector() {
		t.Fatalf("info %+v", info)
	}
}
