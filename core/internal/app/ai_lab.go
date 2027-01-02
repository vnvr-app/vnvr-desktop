package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/lab"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
)

// The AI video lab. Local only: these methods are not
// in the Hub's list for paired phones.

// SetLab attaches the lab (nil: no AI on this core).
func (a *App) SetLab(m *lab.Manager) { a.lab = m }

// NotifyLab sends a lab job's progress to every local client.
func (a *App) NotifyLab(st lab.Status) { a.notify(rpc.NotifyAILabProgress, st) }

var errNoLab = rpc.NewError(rpc.CodeUnsupported, "VNVR AI is not available on this computer")

func (a *App) registerLab(s *rpc.Server) {
	s.Handle(rpc.MethodAILabOpen, a.aiLabOpen)
	s.Handle(rpc.MethodAILabPreview, a.aiLabPreview)
	s.Handle(rpc.MethodAILabStart, a.aiLabStart)
	s.Handle(rpc.MethodAILabStop, a.aiLabStop)
	s.Handle(rpc.MethodAILabStatus, a.aiLabStatus)
	s.Handle(rpc.MethodAILabList, a.aiLabList)
	s.Handle(rpc.MethodAILabCancel, a.aiLabCancel)
	s.Handle(rpc.MethodAILabClose, a.aiLabClose)
	s.Handle(rpc.MethodAILabResult, a.aiLabResult)
	s.Handle(rpc.MethodAILabFrames, a.aiLabFrames)
	s.Handle(rpc.MethodAILabPicture, a.aiLabPicture)
	s.Handle(rpc.MethodAILabSave, a.aiLabSave)
}

func labErr(err error) error {
	switch {
	case errors.Is(err, lab.ErrInvalid):
		msg := strings.TrimPrefix(err.Error(), lab.ErrInvalid.Error()+": ")
		return invalid("Invalid parameters: " + msg)
	case errors.Is(err, lab.ErrNotFound):
		return rpc.NewError(rpc.CodeNotFound, "Not found")
	case errors.Is(err, lab.ErrBusy):
		return rpc.NewError(rpc.CodeInvalid, "Another video is being analysed")
	case errors.Is(err, lab.ErrNotReady):
		return rpc.NewError(rpc.CodeNotFound, "Not ready yet")
	}
	return mapErr(err)
}

func (a *App) aiLabOpen(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if a.lab == nil {
		return nil, errNoLab
	}
	var p lab.OpenParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	st, err := a.lab.Open(p)
	if err != nil {
		return nil, labErr(err)
	}
	return st, nil
}

// AILabPreviewResult is the first frame of an open video and a URL the
// webview plays it from.
type AILabPreviewResult struct {
	Mime     string `json:"mime"`
	Data     []byte `json:"data"`
	VideoURL string `json:"videoUrl"`
}

func (a *App) labVideoURL(path string) (string, error) {
	fs, ok := a.d.Gateway.(stream.FileServer)
	if !ok {
		return "", errNoRecorder
	}
	return fs.ServeFile(path, 6*time.Hour)
}

func (a *App) aiLabPreview(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	id, err := a.labJob(raw)
	if err != nil {
		return nil, err
	}
	jpg, err := a.lab.First(id)
	if err != nil {
		return nil, labErr(err)
	}
	video, err := a.lab.Video(id)
	if err != nil {
		return nil, labErr(err)
	}
	u, err := a.labVideoURL(video)
	if err != nil {
		return nil, err
	}
	return AILabPreviewResult{Mime: "image/jpeg", Data: jpg, VideoURL: u}, nil
}

func (a *App) aiLabStart(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if a.lab == nil {
		return nil, errNoLab
	}
	var p lab.StartParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	st, err := a.lab.Analyse(p)
	if err != nil {
		return nil, labErr(err)
	}
	return st, nil
}

func (a *App) aiLabStop(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	id, err := a.labJob(raw)
	if err != nil {
		return nil, err
	}
	if err := a.lab.StopRun(id); err != nil {
		return nil, labErr(err)
	}
	return struct{}{}, nil
}

func (a *App) labJob(raw json.RawMessage) (string, error) {
	if a.lab == nil {
		return "", errNoLab
	}
	var p rpc.AILabJobParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return "", err
	}
	if p.ID == "" {
		return "", invalid("Invalid parameters")
	}
	return p.ID, nil
}

func (a *App) aiLabStatus(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	id, err := a.labJob(raw)
	if err != nil {
		return nil, err
	}
	st, err := a.lab.Status(id)
	if err != nil {
		return nil, labErr(err)
	}
	return st, nil
}

func (a *App) aiLabList(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if a.lab == nil {
		return nil, errNoLab
	}
	return map[string]any{"jobs": a.lab.List()}, nil
}

func (a *App) aiLabCancel(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	id, err := a.labJob(raw)
	if err != nil {
		return nil, err
	}
	if err := a.lab.Cancel(id); err != nil {
		return nil, labErr(err)
	}
	return struct{}{}, nil
}

func (a *App) aiLabClose(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	id, err := a.labJob(raw)
	if err != nil {
		return nil, err
	}
	if err := a.lab.Close(id); err != nil {
		return nil, labErr(err)
	}
	return struct{}{}, nil
}

// AILabResult is a finished run with the URL of its video.
type AILabResult struct {
	*lab.Result
	VideoURL string `json:"videoUrl"`
}

func (a *App) aiLabResult(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	id, err := a.labJob(raw)
	if err != nil {
		return nil, err
	}
	res, video, err := a.lab.Result(id)
	if err != nil {
		return nil, labErr(err)
	}
	u, err := a.labVideoURL(video)
	if err != nil {
		return nil, err
	}
	return AILabResult{Result: res, VideoURL: u}, nil
}

func (a *App) aiLabFrames(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if a.lab == nil {
		return nil, errNoLab
	}
	var p rpc.AILabFramesParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	fr, err := a.lab.Frames(p.ID, p.From, p.To)
	if err != nil {
		return nil, labErr(err)
	}
	return map[string]any{"frames": fr}, nil
}

func (a *App) aiLabPicture(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if a.lab == nil {
		return nil, errNoLab
	}
	var p rpc.AILabPictureParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	b, err := a.lab.Picture(p.ID, p.Object, p.N)
	if err != nil {
		return nil, labErr(err)
	}
	return rpc.SnapshotResult{Mime: "image/jpeg", Data: b}, nil
}

// aiLabSave writes an export into <media>/AI lab/ under a cleaned name; only
// .csv, .json and .xlsx (.xml for device lists), never over an existing file.
func (a *App) aiLabSave(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AILabSaveParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	ext := strings.ToLower(filepath.Ext(p.Name))
	body := []byte(p.Text)
	switch {
	case ext == ".xlsx" && p.Text == "" && p.Data != "" && len(p.Data) <= rpc.MaxLabSave:
		b, err := base64.StdEncoding.DecodeString(p.Data)
		if err != nil || len(b) == 0 {
			return nil, invalid("Invalid parameters")
		}
		body = b
	case (ext == ".csv" || ext == ".json" || ext == ".xml" && p.Folder == "devices") && p.Data == "" && p.Text != "" && len(p.Text) <= rpc.MaxLabSave:
	default:
		return nil, invalid("Invalid parameters")
	}
	sub := "AI lab"
	switch p.Folder {
	case "":
	case "gates":
		sub = "Vehicle log"
	case "scenarios":
		sub = "Scenarios"
	case "devices":
		sub = "Device lists"
	default:
		return nil, invalid("Invalid parameters")
	}
	var b strings.Builder
	for _, r := range strings.TrimSuffix(filepath.Base(p.Name), filepath.Ext(p.Name)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	base := strings.Trim(b.String(), "-")
	if base == "" {
		base = "ai-lab"
	}
	if len(base) > 80 {
		base = base[:80]
	}
	dir, err := a.mediaDir(false)
	if err != nil {
		return nil, fmt.Errorf("media folder: %w", err)
	}
	dir = filepath.Join(dir, sub)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	path := uniquePath(dir, base, ext)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		return nil, fmt.Errorf("save: %w", err)
	}
	return rpc.ImageSaveResult{Path: path}, nil
}
