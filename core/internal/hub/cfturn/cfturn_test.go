package cfturn

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	testKey   = "0123456789abcdef0123456789abcdef"
	testToken = "made-up-token"
)

func TestGenerate(t *testing.T) {
	status, answer := 201, `{"iceServers":[{"urls":["stun:s:3478","stun:s:53"]},{"urls":["turn:s:3478?transport=udp","turn:s:53?transport=udp","turn:s:3478?transport=tcp","turns:s:5349?transport=tcp","turns:s:443?transport=tcp"],"username":"u","credential":"c"}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/"+testKey+"/credentials/generate-ice-servers" || r.Header.Get("Authorization") != "Bearer "+testToken || string(b) != `{"ttl":86400}` {
			t.Errorf("request %s %s", r.URL.Path, b)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()
	c := &Client{API: srv.URL}
	ice, err := c.Generate(context.Background(), testKey, testToken)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"turn:s:3478?transport=udp", "turn:s:3478?transport=tcp", "turns:s:443?transport=tcp"}
	if len(ice) != 2 || !reflect.DeepEqual(ice[0].URLs, []string{"stun:s:3478"}) || !reflect.DeepEqual(ice[1].URLs, want) || ice[1].Username != "u" || ice[1].Credential != "c" {
		t.Fatalf("%+v", ice)
	}
	for _, x := range []struct {
		status int
		answer string
		err    error
	}{{401, "", ErrRefused}, {404, "", ErrRefused}, {302, "", ErrUnreachable}, {500, "", ErrUnreachable},
		{201, "x", ErrUnreachable}, {201, `{"iceServers":[{"urls":["stun:s:3478"]}]}`, ErrUnreachable}} {
		status, answer = x.status, x.answer
		_, err := c.Generate(context.Background(), testKey, testToken)
		if !errors.Is(err, x.err) || strings.Contains(err.Error(), testToken) {
			t.Errorf("%d %q: %v", x.status, x.answer, err)
		}
	}
}

func TestGenerateTimeout(t *testing.T) {
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-stop }))
	defer srv.Close()
	defer close(stop)
	c := &Client{API: srv.URL, Timeout: 50 * time.Millisecond}
	if _, err := c.Generate(context.Background(), testKey, testToken); !errors.Is(err, ErrUnreachable) {
		t.Fatal(err)
	}
}
