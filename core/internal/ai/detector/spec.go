package detector

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// Detector kinds in a Spec.
const (
	TypePack = "pack"
	TypeHTTP = "http"
)

// Spec is the file vnvr-ai -detector reads:
// {"type":"pack","dir":"..."} or {"type":"http", ...HTTPConfig}.
type Spec struct {
	Type string `json:"type"`
	Dir  string `json:"dir,omitempty"` // pack
	HTTPConfig
}

// ReadSpec reads a -detector file, or an HTTPConfig file for -check-http
// (type may then be absent). It checks only the shape: callers validate
// what they use.
func ReadSpec(path string) (*Spec, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("cannot open detector file")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxManifestBytes+1))
	if err != nil {
		return nil, fmt.Errorf("cannot read detector file")
	}
	if len(b) > maxManifestBytes {
		return nil, fmt.Errorf("detector file is too large")
	}
	var s Spec
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("detector file: invalid JSON")
	}
	switch s.Type {
	case TypePack:
		if s.Dir == "" {
			return nil, fmt.Errorf("detector file: dir is required")
		}
	case TypeHTTP, "":
	default:
		return nil, fmt.Errorf("detector file: type must be pack or http")
	}
	return &s, nil
}
