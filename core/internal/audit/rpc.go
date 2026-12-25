package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// Methods (docs/reference/local-rpc.md "Audit log"). None is reachable remotely.
const (
	MethodList   = "audit.list"
	MethodVerify = "audit.verify"
	MethodExport = "audit.export"
	// NotifyNew carries an Entry each time one is recorded.
	NotifyNew = "audit.new"
)

// ListResult is the answer of audit.list.
type ListResult struct {
	Entries []Entry `json:"entries"`
	Next    int64   `json:"next,omitempty"` // pass as "before" for the next page
}

// ExportResult is the answer of audit.export.
type ExportResult struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
}

var errInvalid = rpc.NewError(rpc.CodeInvalid, "Invalid parameters")

func checkQuery(q *Query) error {
	if q.Limit < 0 || q.Before < 0 || len(q.Kinds) > 32 || len(q.Actor) > 128 {
		return errInvalid
	}
	for _, k := range q.Kinds {
		if k == "" || len(k) > 64 {
			return errInvalid
		}
	}
	if !q.From.IsZero() && !q.To.IsZero() && !q.From.Before(q.To) {
		return errInvalid
	}
	return nil
}

// Register installs audit.* on srv. dir returns the folder exports go to.
func (l *Log) Register(srv *rpc.Server, dir func() (string, error)) {
	srv.Handle(MethodList, func(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
		var q Query
		if len(raw) > 0 {
			if err := rpc.DecodeParams(raw, &q); err != nil {
				return nil, err
			}
		}
		if err := checkQuery(&q); err != nil {
			return nil, err
		}
		list, next, err := l.List(ctx, q)
		if err != nil {
			return nil, err
		}
		return ListResult{Entries: list, Next: next}, nil
	})
	srv.Handle(MethodVerify, func(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
		return l.Verify(ctx)
	})
	srv.Handle(MethodExport, func(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
		var q Query
		if len(raw) > 0 {
			if err := rpc.DecodeParams(raw, &q); err != nil {
				return nil, err
			}
		}
		if err := checkQuery(&q); err != nil {
			return nil, err
		}
		d, err := dir()
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
		name := fmt.Sprintf("VNVR-audit-%s.csv", l.o.Now().Format("20060102-150405"))
		path := filepath.Join(d, name)
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return nil, err
		}
		n, err := l.WriteCSV(ctx, f, q)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(path)
			return nil, err
		}
		l.Record(ctx, x.Actor(), KindExportAudit, name, map[string]any{"entries": n})
		return ExportResult{Path: path, Count: n}, nil
	})
}

// ExportDir is where exports go: <home>/Documents/VNVR, or override.
func ExportDir(override string) func() (string, error) {
	return func() (string, error) {
		if override != "" {
			return override, nil
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "Documents", "VNVR"), nil
	}
}
