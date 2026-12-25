package cloud

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func server(t *testing.T) (*httptest.Server, *[]map[string]any) {
	var got []map[string]any
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		m := map[string]any{}
		_ = json.Unmarshal(b, &m)
		m["path"] = r.URL.Path
		got = append(got, m)
		if r.URL.Path == "/v1/hubs/register" {
			_, _ = w.Write([]byte(`{"licence":"vnvr1.a.b"}`))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(s.Close)
	return s, &got
}

func verify(t *testing.T, pk, sig any, msg string) {
	t.Helper()
	p, _ := b64.DecodeString(pk.(string))
	s, _ := b64.DecodeString(sig.(string))
	if !ed25519.Verify(p, []byte(msg), s) {
		t.Fatalf("bad signature over %q", msg)
	}
}

func TestNothingBeforeConsent(t *testing.T) {
	s, got := server(t)
	dir := t.TempDir()
	now := time.Unix(1_800_000_000, 0)
	o := Options{DataDir: dir, Version: "1.0", APIURL: s.URL, Now: func() time.Time { return now }, Machine: func() string { return "raw-machine-id" }}
	c, err := Open(o)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, step := range []func() error{
		func() error { return c.Report(ctx) },
		func() error { return c.Uninstall(ctx) },
		func() error { return c.SetStats(false) },
		func() error { return c.Report(ctx) },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	if len(*got) != 0 {
		t.Fatalf("sent without consent: %v", *got)
	}

	_ = c.SetStats(true)
	_ = c.Report(ctx)
	_ = c.Report(ctx) // nothing due
	now = now.Add(pingEvery)
	c, _ = Open(o) // state survives a restart
	_ = c.Report(ctx)
	_ = c.Uninstall(ctx)
	var events []string
	for _, m := range *got {
		events = append(events, m["event"].(string))
		ts := strconv.FormatInt(int64(m["ts"].(float64)), 10)
		verify(t, m["pk"], m["sig"], strings.Join([]string{"vnvr-install-v1", m["event"].(string), ts, "1.0", runtime.GOOS, runtime.GOARCH, m["machine"].(string)}, "\n"))
		if m["pk"] != (*got)[0]["pk"] || m["machine"] == "" || strings.Contains(m["machine"].(string), "raw") {
			t.Fatalf("bad identity: %v", m)
		}
	}
	if strings.Join(events, ",") != "install,ping,uninstall" {
		t.Fatal(events)
	}
}

func TestFreeLicence(t *testing.T) {
	s, got := server(t)
	c, err := Open(Options{DataDir: t.TempDir(), APIURL: s.URL})
	if err != nil {
		t.Fatal(err)
	}
	_, hub, _ := ed25519.GenerateKey(nil)
	lic, _, err := c.FreeLicence(context.Background(), hub)
	if err != nil || lic != "vnvr1.a.b" {
		t.Fatal(lic, err)
	}
	m := (*got)[0]
	msg := strings.Join([]string{"vnvr-register-v1", m["pk"].(string), m["installPk"].(string), strconv.FormatInt(int64(m["ts"].(float64)), 10)}, "\n")
	verify(t, m["pk"], m["sig"], msg)
	verify(t, m["installPk"], m["installSig"], msg)
}

func TestSourceBuildSendsNothing(t *testing.T) {
	c, err := Open(Options{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if c.Available() {
		t.Fatal("a build from source has no API")
	}
}
