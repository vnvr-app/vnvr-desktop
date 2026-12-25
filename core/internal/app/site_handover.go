package app

// Handing a customer's sites over, and the backup of the installer's site book
// (docs/reference/handover.md). The UI never names a path: files to
// keep are written under the media folder, and a backup to restore arrives as
// its bytes.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/pairing"
	"github.com/vnvr-app/vnvr-desktop/core/internal/installer"
	"github.com/vnvr-app/vnvr-desktop/core/internal/installer/handover"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

const (
	methodSiteSend          = sitePrefix + installer.MethodSend
	methodSiteQR            = sitePrefix + "handover.qr"
	methodSiteSaveFile      = sitePrefix + "handover.saveFile"
	methodSiteBackup        = sitePrefix + installer.MethodBackup
	methodSiteInspectBackup = sitePrefix + installer.MethodInspectBackup
	methodSiteRestore       = sitePrefix + installer.MethodRestoreBackup

	// siteFolder is the folder of saved files, inside the media folder.
	siteFolder = "Installer"
	// maxSiteUpload bounds a backup sent by the UI; in base64 it still fits
	// one request (rpc.MaxMessageSize).
	maxSiteUpload = 11 << 20
)

var (
	errSiteFile     = rpc.NewError(rpc.CodeInternal, "Could not save the file")
	errSiteTooLarge = rpc.NewError(rpc.CodeInvalid, "This backup is too large to open here")
)

// registerSiteHandover adds the site.* methods of this area.
func (a *App) registerSiteHandover(s *rpc.Server) {
	s.Handle(methodSiteSend, a.local(a.siteSend))
	s.Handle(methodSiteQR, a.local(a.siteQR))
	s.Handle(methodSiteSaveFile, a.local(a.siteSaveFile))
	s.Handle(methodSiteBackup, a.local(a.siteBackup))
	s.Handle(methodSiteInspectBackup, a.local(a.siteInspectBackup))
	s.Handle(methodSiteRestore, a.local(a.siteRestore))
}

func (a *App) siteSend(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if _, err := installer.SendPackage(ctx, string(raw)); err != nil {
		return nil, siteError(err)
	}
	return struct{}{}, nil
}

// siteQR draws the vnvr://handover link of a package that fits a QR code.
func (a *App) siteQR(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p struct {
		Link string `json:"link"`
	}
	if json.Unmarshal(raw, &p) != nil || !strings.HasPrefix(p.Link, "vnvr://handover?d=") || len(p.Link) > handover.MaxQRLink {
		return nil, invalid("Invalid parameters")
	}
	path, size, err := pairing.QRPath(p.Link)
	if err != nil {
		return nil, siteError(err)
	}
	return map[string]any{"qr": path, "qrSize": size}, nil
}

// siteSaveFile writes a built package as <name>.vnvrh.
func (a *App) siteSaveFile(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p struct {
		Name   string `json:"name"`
		Packet string `json:"packet"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return nil, invalid("Invalid parameters")
	}
	// Only a sealed package is written: not whatever the UI hands over.
	if _, err := handover.ParsePacket(p.Packet); err != nil {
		return nil, siteError(err)
	}
	dir, err := a.siteFiles()
	if err != nil {
		return nil, errSiteFile
	}
	path, err := writeNew(dir, fileWords(p.Name), ".vnvrh", []byte(p.Packet))
	if err != nil {
		return nil, errSiteFile
	}
	return map[string]string{"path": path}, nil
}

func (a *App) siteFiles() (string, error) {
	media, err := a.mediaDir(false)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(media, siteFolder)
	return dir, os.MkdirAll(dir, 0o755)
}

// fileWords keeps the letters and digits of a name a person chose.
func fileWords(name string) string {
	s := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == ' ' || r == '-' || r == '_' {
			return r
		}
		return -1
	}, name)
	s = strings.TrimSpace(s)
	for len(s) > 80 || !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	if s == "" {
		return "VNVR"
	}
	return s
}

func numbered(base string, n int) string {
	if n == 1 {
		return base
	}
	return base + "-" + strconv.Itoa(n)
}

// writeNew writes a new file, numbering the name rather than replacing one.
func writeNew(dir, base, ext string, data []byte) (string, error) {
	for n := 1; ; n++ {
		path := filepath.Join(dir, numbered(base, n)+ext)
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if os.IsExist(err) && n < 1000 {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(data)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(path)
			return "", err
		}
		return path, nil
	}
}

// siteBackup writes the whole site book, under the person's password, to a new
// .vnvrbak file the phone reads too.
func (a *App) siteBackup(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p struct {
		Password string `json:"password"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return nil, invalid("Invalid parameters")
	}
	dir, err := a.siteFiles()
	if err != nil {
		return nil, errSiteFile
	}
	// Reserve the name; the service then writes over the empty file.
	path, err := writeNew(dir, "vnvr-installer-"+time.Now().Format("20060102-150405"), ".vnvrbak", nil)
	if err != nil {
		return nil, errSiteFile
	}
	out, err := a.siteFileCall(installer.MethodBackup, map[string]string{"path": path, "password": p.Password})
	if err != nil {
		os.Remove(path)
		return nil, err
	}
	out["path"] = path
	return out, nil
}

type siteUpload struct {
	Data     string `json:"data"` // the .vnvrbak file, base64
	Password string `json:"password"`
	Mode     string `json:"mode,omitempty"`
	Key      string `json:"key,omitempty"`
}

func (a *App) siteInspectBackup(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	return a.withUpload(installer.MethodInspectBackup, raw)
}

func (a *App) siteRestore(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	return a.withUpload(installer.MethodRestoreBackup, raw)
}

// withUpload puts the sent backup in a file of the core's own for one call.
func (a *App) withUpload(method string, raw json.RawMessage) (any, error) {
	var p siteUpload
	if json.Unmarshal(raw, &p) != nil {
		return nil, invalid("Invalid parameters")
	}
	if len(p.Data) > base64.StdEncoding.EncodedLen(maxSiteUpload) {
		return nil, errSiteTooLarge
	}
	data, err := base64.StdEncoding.DecodeString(p.Data)
	if err != nil || len(data) == 0 {
		return nil, siteError(installer.ErrNotBackup)
	}
	if err := a.openSite(); err != nil {
		return nil, siteError(err)
	}
	f, err := os.CreateTemp(a.d.SiteDir, ".upload-*") // mode 0600
	if err != nil {
		return nil, errSiteFile
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, errSiteFile
	}
	return a.siteFileCall(method, map[string]string{"path": f.Name(), "password": p.Password, "mode": p.Mode, "key": p.Key})
}

// siteFileCall runs a service method that takes a path of the core's choosing.
func (a *App) siteFileCall(method string, params map[string]string) (map[string]any, error) {
	b, err := json.Marshal(params)
	if err != nil {
		return nil, siteError(err)
	}
	out, err := a.siteCall(method, b)
	if err != nil {
		return nil, err
	}
	m, ok := out.(map[string]any)
	if !ok {
		return nil, errSiteFile
	}
	return m, nil
}
