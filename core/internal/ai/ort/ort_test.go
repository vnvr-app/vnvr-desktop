package ort

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

// testRuntime loads the runtime named by VNVR_ORT_LIB, or skips: the shared
// library is fetched by scripts/fetch-ai, not committed.
func testRuntime(t *testing.T) *Runtime {
	t.Helper()
	p := os.Getenv("VNVR_ORT_LIB")
	if p == "" {
		t.Skip("VNVR_ORT_LIB not set")
	}
	r, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	return r
}

func TestRunYOLOX(t *testing.T) {
	r := testRuntime(t)
	dir := os.Getenv("VNVR_AI_MODELS")
	model, err := os.ReadFile(filepath.Join(dir, "yolox_nano.onnx"))
	if err != nil {
		t.Skip("model not fetched:", err)
	}
	for _, acc := range []bool{false, true} {
		s, err := r.NewSession(model, Options{Threads: 1, Accelerate: acc})
		if err != nil {
			t.Fatal(err)
		}
		if got := s.Inputs(); len(got) != 1 || got[0] != "images" {
			t.Fatalf("inputs %v", got)
		}
		in := Tensor{Shape: []int64{1, 3, 416, 416}, Data: make([]float32, 3*416*416)}
		for i := range in.Data {
			in.Data[i] = 114
		}
		out, err := s.Run(in)
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 1 || len(out[0].Shape) != 3 || out[0].Shape[1] != 3549 || out[0].Shape[2] != 85 {
			t.Fatalf("output shape %v", out[0].Shape)
		}
		t.Logf("version %s provider %s first %v", r.Version(), s.Provider, out[0].Data[:6])
		s.Close()
	}
}

func TestLoadMissing(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope.dylib")); err == nil {
		t.Fatal("want error")
	}
}

// TestConcurrentRunsUnderGC runs one session from several goroutines while
// the collector runs and stacks grow: out-parameters must not move.
func TestConcurrentRunsUnderGC(t *testing.T) {
	r := testRuntime(t)
	model, err := os.ReadFile(filepath.Join(os.Getenv("VNVR_AI_MODELS"), "yolox_nano.onnx"))
	if err != nil {
		t.Skip("model not fetched:", err)
	}
	s, err := r.NewSession(model, Options{Threads: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				in := Tensor{Shape: []int64{1, 3, 416, 416}, Data: make([]float32, 3*416*416)}
				out, err := grow(20, func() ([]Tensor, error) { return s.Run(in) })
				if err != nil || len(out) != 1 || out[0].Shape[1] != 3549 {
					errs <- fmt.Errorf("run %d: %v %v", i, err, out)
					return
				}
				runtime.GC()
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

// grow calls f from deep in the stack so the goroutine's stack is likely to
// be copied around the call.
func grow(depth int, f func() ([]Tensor, error)) ([]Tensor, error) {
	var pad [256]byte
	if depth == 0 {
		return f()
	}
	out, err := grow(depth-1, f)
	_ = pad
	return out, err
}
