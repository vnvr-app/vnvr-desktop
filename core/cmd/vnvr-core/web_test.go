package main

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/web"
)

// Every method the core registers must be allowed, confirmed or refused on
// purpose in the web interface's policy (internal/web/policy.go).
func TestEveryMethodIsClassified(t *testing.T) {
	dir, err := os.MkdirTemp("", "vnvr")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	methods := make(chan []string, 1)
	c := config{DataDir: dir, Fake: true, PipeName: "vnvr-core-policytest", MediaDir: dir + "/media",
		onServer: func(s *rpc.Server) { methods <- s.Methods() }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, c, slog.New(slog.DiscardHandler)) }()
	select {
	case got := <-methods:
		for _, m := range got {
			if !web.Classified(m) {
				t.Errorf("%s is not in the web policy", m)
			}
		}
	case err := <-done:
		t.Fatalf("run: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("not ready")
	}
	cancel()
	<-done
}
