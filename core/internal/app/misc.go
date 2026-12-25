package app

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

const (
	defaultScan = 3 * time.Second
	maxScan     = 10 * time.Second
)

func (a *App) discoveryScan(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.DiscoveryScanParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.TimeoutMs < 0 {
		return nil, invalid("Invalid parameters")
	}
	timeout := defaultScan
	if p.TimeoutMs > 0 {
		timeout = min(time.Duration(p.TimeoutMs)*time.Millisecond, maxScan)
	}
	found := []model.Found{}
	if a.d.Scan != nil {
		sctx, cancel := context.WithTimeout(ctx, timeout+2*time.Second)
		defer cancel()
		f, err := a.d.Scan(sctx, timeout)
		if err != nil && len(f) == 0 && !errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		if f != nil {
			found = f
		}
	}
	return rpc.DiscoveryScanResult{Found: found}, nil
}

var (
	settingKey  = regexp.MustCompile(`^[a-z][a-zA-Z0-9_]*(\.[a-zA-Z0-9_]+){0,5}$`)
	languageTag = regexp.MustCompile(`^[a-zA-Z]{2,3}(-[a-zA-Z0-9]{2,8})*$`)
)

// validSetting checks the keys docs/reference/local-rpc.md defines; other well-formed keys
// are stored as they are so the UI can add settings without a core release.
func validSetting(key, value string) bool {
	if len(key) > 64 || !settingKey.MatchString(key) || len(value) > 4096 {
		return false
	}
	// notify.* is written only through notify.config.set, which validates it.
	// hub.* is written only through hub.config.set and hub.connect.*.
	// security.* is written only by the security check (security.ack).
	// installer.* is written only through installer.set.
	// ai.plateClasses is written only through ai.plates.classes.set.
	// ai.paused is written only through ai.pause, ai.off through ai.modules.set.
	// backup.* is written only through backup.set and the backup service.
	if strings.HasPrefix(key, "backup.") {
		return false
	}
	if key == "ai.plateClasses" || key == "ai.paused" || key == "ai.off" || key == backgroundKey || key == visitAlertsKey {
		return false
	}
	if strings.HasPrefix(key, "notify.") || strings.HasPrefix(key, "hub.") || strings.HasPrefix(key, "security.") || strings.HasPrefix(key, "installer.") {
		return false
	}
	// debug.* is written only through diag.debug.set; handover.* records what
	// came from which installer (handover_import.go).
	if strings.HasPrefix(key, "debug.") || strings.HasPrefix(key, "handover.") {
		return false
	}
	// devices.* is written only through devices.order.set.
	if isOrderSetting(key) {
		return false
	}
	// audit.* other than the retention is the log's own state.
	if strings.HasPrefix(key, "audit.") && key != "audit.retentionDays" {
		return false
	}
	switch key {
	case "ui.language":
		return languageTag.MatchString(value)
	case "ui.theme":
		return value == "system" || value == "dark" || value == "light"
	case "ui.wall.layout":
		return value == "1" || value == "4" || value == "9" || value == "16"
	case "audit.retentionDays":
		n, err := strconv.Atoi(value)
		return err == nil && n >= 30 && n <= 3650
	case "ui.wall.tourSeconds":
		n, err := strconv.Atoi(value)
		return err == nil && n >= 0 && n <= 86400
	}
	return true
}

func (a *App) settingsGet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.SettingsGetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if len(p.Key) > 64 || !settingKey.MatchString(p.Key) {
		return nil, invalid("Invalid parameters")
	}
	v, err := a.d.Store.GetSetting(ctx, p.Key)
	if errors.Is(err, store.ErrNotFound) {
		return rpc.SettingResult{Value: ""}, nil
	}
	if err != nil {
		return nil, err
	}
	return rpc.SettingResult{Value: v}, nil
}

func (a *App) settingsSet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.SettingsSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if !validSetting(p.Key, p.Value) {
		return nil, invalid("Invalid setting")
	}
	if err := a.d.Store.SetSetting(ctx, p.Key, p.Value); err != nil {
		return nil, err
	}
	return struct{}{}, nil
}
