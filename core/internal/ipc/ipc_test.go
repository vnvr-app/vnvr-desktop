package ipc

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"
)

func testConfig(t *testing.T) Config {
	dir, err := os.MkdirTemp("", "vnvr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return Config{DataDir: dir, PipeName: fmt.Sprintf("vnvr-core-ipctest-%d", time.Now().UnixNano())}
}

func TestTokenFile(t *testing.T) {
	c := testConfig(t)
	tok, err := WriteToken(c)
	if err != nil || len(tok) != 64 {
		t.Fatalf("%q %v", tok, err)
	}
	got, err := ReadToken(c)
	if err != nil || got != tok {
		t.Fatalf("read %q %v", got, err)
	}
	tok2, _ := WriteToken(c)
	if tok2 == tok {
		t.Fatal("token not regenerated")
	}
	if runtime.GOOS != "windows" {
		st, _ := os.Stat(c.TokenPath())
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("token mode %v", st.Mode().Perm())
		}
	}
	RemoveToken(c)
	if _, err := os.Stat(c.TokenPath()); !os.IsNotExist(err) {
		t.Fatal("not removed")
	}
}

func TestListenDial(t *testing.T) {
	c := testConfig(t)
	l, err := Listen(c)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if runtime.GOOS != "windows" {
		st, err := os.Stat(c.SocketPath())
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("socket mode %v", st.Mode().Perm())
		}
	}
	// A second instance must not steal the endpoint.
	if l2, err := Listen(c); err == nil {
		l2.Close()
		t.Fatal("second listener accepted")
	}
	// Greet every connection (the probe from the second Listen may arrive first).
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			conn.Write([]byte("hi\n"))
			conn.Close()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, err := Dial(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 3)
	if _, err := conn.Read(b); err != nil || string(b) != "hi\n" {
		t.Fatalf("read %q %v", b, err)
	}
	conn.Close()
}

func TestStaleSocketReplaced(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix sockets only")
	}
	c := testConfig(t)
	if err := os.WriteFile(c.SocketPath(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := Listen(c)
	if err != nil {
		t.Fatalf("stale socket not replaced: %v", err)
	}
	l.Close()
}
