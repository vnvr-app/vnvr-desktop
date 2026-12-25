package rpc

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"
)

func TestRedact(t *testing.T) {
	cases := map[string]string{
		"dial rtsp://admin:pw@10.0.0.1:554/x failed": "dial rtsp://***@10.0.0.1:554/x failed",
		"http://u@h/p":        "http://***@h/p",
		"no url here":         "no url here",
		"rtsp://10.0.0.1/a@b": "rtsp://10.0.0.1/a@b",
		"a rtsps://x:y@h b":   "a rtsps://***@h b",
	}
	for in, want := range cases {
		if got := Redact(in); got != want {
			t.Errorf("Redact(%q) = %q, want %q", in, got, want)
		}
	}
}

// pipeServer returns a raw connection to a server with one method "echo".
func pipeServer(t *testing.T) (net.Conn, *bufio.Reader, *Server) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(ServerOptions{Token: "tok"})
	s.Handle("echo", func(ctx context.Context, _ *Session, p json.RawMessage) (any, error) {
		return p, nil
	})
	s.Handle("boom", func(ctx context.Context, _ *Session, p json.RawMessage) (any, error) {
		panic("x")
	})
	go s.Serve(l)
	t.Cleanup(func() { s.Close() })
	c, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(5 * time.Second))
	return c, bufio.NewReader(c), s
}

func roundTrip(t *testing.T, c net.Conn, r *bufio.Reader, line string) map[string]any {
	t.Helper()
	if _, err := c.Write([]byte(line + "\n")); err != nil {
		t.Fatal(err)
	}
	resp, err := r.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(resp), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func code(m map[string]any) int {
	e, _ := m["error"].(map[string]any)
	if e == nil {
		return 0
	}
	return int(e["code"].(float64))
}

func TestServerProtocol(t *testing.T) {
	c, r, s := pipeServer(t)
	m := roundTrip(t, c, r, `{"jsonrpc":"2.0","id":1,"method":"hello","params":{"proto":1,"token":"tok"}}`)
	if code(m) != 0 {
		t.Fatalf("hello %v", m)
	}
	m = roundTrip(t, c, r, `{"jsonrpc":"2.0","id":"a","method":"echo","params":{"x":1}}`)
	if m["id"] != "a" || m["result"].(map[string]any)["x"].(float64) != 1 {
		t.Fatalf("echo %v", m)
	}
	if code(roundTrip(t, c, r, `not json`)) != CodeParseError {
		t.Fatal("parse error")
	}
	if code(roundTrip(t, c, r, `[{"jsonrpc":"2.0","id":1,"method":"echo"}]`)) != CodeInvalidRequest {
		t.Fatal("batch")
	}
	if code(roundTrip(t, c, r, `{"jsonrpc":"1.0","id":1,"method":"echo"}`)) != CodeInvalidRequest {
		t.Fatal("version")
	}
	if code(roundTrip(t, c, r, `{"jsonrpc":"2.0","id":2,"method":"boom"}`)) != CodeInternal {
		t.Fatal("panic not contained")
	}
	// A client notification gets no reply; the next call still does.
	c.Write([]byte(`{"jsonrpc":"2.0","method":"echo"}` + "\n"))
	if m := roundTrip(t, c, r, `{"jsonrpc":"2.0","id":3,"method":"echo"}`); m["id"].(float64) != 3 {
		t.Fatalf("after notification %v", m)
	}
	// Server notifications reach authenticated clients.
	s.Notify("devices.changed", nil)
	line, _ := r.ReadString('\n')
	if !strings.Contains(line, `"method":"devices.changed"`) || strings.Contains(line, `"id"`) {
		t.Fatalf("notification %q", line)
	}
}

func TestServerTooLarge(t *testing.T) {
	c, r, _ := pipeServer(t)
	big := `{"jsonrpc":"2.0","id":1,"method":"hello","params":{"token":"` + strings.Repeat("a", MaxMessageSize+10) + `"}}`
	go c.Write([]byte(big + "\n"))
	resp, _ := r.ReadString('\n')
	if !strings.Contains(resp, `"code":-32600`) {
		t.Fatalf("got %q", resp)
	}
	if _, err := r.ReadString('\n'); err == nil {
		t.Fatal("connection not closed")
	}
}
