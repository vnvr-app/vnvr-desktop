package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/detector"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/ort"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/pipeline"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// validateTimeout bounds the DNS lookup that checks a plugin's host.
const validateTimeout = 5 * time.Second

// setupDetector builds the engine from a -detector file: a model pack runs
// on ONNX Runtime like the built-in model, a plugin needs no runtime.
func setupDetector(path, lib string, accel bool, threads int) (*pipeline.Engine, setupInfo, func(), error) {
	var info setupInfo
	spec, err := detector.ReadSpec(path)
	if err != nil {
		return nil, info, nil, err
	}
	switch spec.Type {
	case detector.TypePack:
		rt, m, sess, err := openPack(spec.Dir, lib, accel, threads)
		if err != nil {
			return nil, info, nil, err
		}
		info = setupInfo{version: rt.Version(), model: m.Name, provider: sess.Provider}
		eng := &pipeline.Engine{NewDetector: func() pipeline.Detector { return detector.NewPack(m, ortModel{sess}) }}
		return eng, info, func() { sess.Close(); rt.Close() }, nil
	case detector.TypeHTTP:
		cfg := spec.HTTPConfig
		ctx, cancel := context.WithTimeout(context.Background(), validateTimeout)
		defer cancel()
		if err := cfg.Validate(ctx); err != nil {
			return nil, info, nil, err
		}
		pl := detector.NewPlugin(&cfg)
		info = setupInfo{model: cfg.Name, provider: "http"}
		eng := &pipeline.Engine{NewDetector: func() pipeline.Detector { return pl.NewDetector() }}
		return eng, info, pl.Close, nil
	}
	return nil, info, nil, errors.New("detector file: type is required")
}

// openPack checks a pack and loads its model into a session.
func openPack(dir, lib string, accel bool, threads int) (*ort.Runtime, *detector.Manifest, *ort.Session, error) {
	m, err := detector.ReadManifest(dir)
	if err != nil {
		return nil, nil, nil, err
	}
	b, err := m.ReadModel()
	if err != nil {
		return nil, nil, nil, err
	}
	rt, err := loadRuntime(lib)
	if err != nil {
		return nil, nil, nil, err
	}
	sess, err := rt.NewSession(b, ort.Options{Threads: threads, Accelerate: accel && rt.HasCoreML()})
	if err != nil {
		rt.Close()
		return nil, nil, nil, err
	}
	return rt, m, sess, nil
}

// checkResult is the one JSON line -check-pack and -check-http print.
type checkResult struct {
	OK      bool      `json:"ok"`
	Name    string    `json:"name,omitempty"`
	Inputs  [][]int64 `json:"inputs,omitempty"`
	Outputs [][]int64 `json:"outputs,omitempty"`
	Ms      *float64  `json:"ms,omitempty"`
	Error   string    `json:"error,omitempty"`
}

func failed(err error) checkResult {
	msg := err.Error()
	if len(msg) > 300 {
		msg = msg[:300] + "..."
	}
	return checkResult{Error: msg}
}

// printCheck prints r and returns the exit code.
func printCheck(r checkResult) int {
	b, _ := json.Marshal(r)
	fmt.Println(string(b))
	if r.OK {
		return 0
	}
	return 1
}

func roundMs(ms float64) *float64 {
	v := math.Round(ms*10) / 10
	return &v
}

// checkPack loads a pack as -detector would and runs one grey frame.
func checkPack(dir, lib string, accel bool, threads int) checkResult {
	rt, m, sess, err := openPack(dir, lib, accel, threads)
	if err != nil {
		return failed(err)
	}
	defer rt.Close()
	defer sess.Close()
	res, err := detector.Check(m, ortModel{sess})
	if err != nil {
		return failed(err)
	}
	return checkResult{OK: true, Name: m.Name, Inputs: res.Inputs, Outputs: res.Outputs, Ms: roundMs(res.Ms)}
}

// checkHTTP sends one grey 640x360 frame to a plugin and times the answer.
func checkHTTP(path string) checkResult {
	spec, err := detector.ReadSpec(path)
	if err != nil {
		return failed(err)
	}
	if spec.Type != "" && spec.Type != detector.TypeHTTP {
		return failed(errors.New("not an HTTP plugin file"))
	}
	cfg := spec.HTTPConfig
	ctx, cancel := context.WithTimeout(context.Background(), validateTimeout)
	defer cancel()
	if err := cfg.Validate(ctx); err != nil {
		return failed(err)
	}
	pl := detector.NewPlugin(&cfg)
	defer pl.Close()
	img := vision.NewRGB(640, 360)
	for i := range img.Pix {
		img.Pix[i] = 128
	}
	t0 := time.Now()
	if _, err := pl.Detect(context.Background(), img); err != nil {
		return failed(err)
	}
	return checkResult{OK: true, Name: cfg.Name, Ms: roundMs(float64(time.Since(t0).Microseconds()) / 1000)}
}
