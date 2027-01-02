package audit

import (
	"context"
	"encoding/json"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/backup/remote"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/outage"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// Devices resolves a device id to its name for entries (optional).
type Devices interface {
	GetDevice(ctx context.Context, id string) (*model.Device, error)
}

// hook turns one successful call into an entry. Only fields listed here
// reach the log: never a password, token, URL or picture.
type hook func(c *call) (kind, target string, detail map[string]any, ok bool)

type call struct {
	ctx    context.Context
	x      *rpc.Session
	raw    json.RawMessage
	res    any
	before string // device name read before the call (removal)
	dev    func(id string) string
}

func decode[T any](raw json.RawMessage) (T, bool) {
	var v T
	if len(raw) == 0 {
		return v, false
	}
	return v, json.Unmarshal(raw, &v) == nil
}

func result[T any](res any) (T, bool) {
	var v T
	b, err := json.Marshal(res)
	if err != nil {
		return v, false
	}
	return v, json.Unmarshal(b, &v) == nil
}

func target(id string, ch int, name string) string {
	t := name
	if t == "" {
		t = id
	}
	if ch > 0 {
		t += " #" + itoa(ch)
	}
	return t
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// remotePTZ rate-limits PTZ entries: one per client, channel and minute.
type ptzSeen struct {
	mu   sync.Mutex
	last map[string]time.Time
}

func (p *ptzSeen) first(key string, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.last == nil {
		p.last = map[string]time.Time{}
	}
	if t, ok := p.last[key]; ok && now.Sub(t) < time.Minute {
		return false
	}
	p.last[key] = now
	if len(p.last) > 1024 {
		for k, t := range p.last {
			if now.Sub(t) >= time.Minute {
				delete(p.last, k)
			}
		}
	}
	return true
}

func (l *Log) hooks() map[string]hook {
	ptz := &ptzSeen{}
	ptzHook := func(c *call) (string, string, map[string]any, bool) {
		if !c.x.Remote() && !c.x.Web() {
			return "", "", nil, false // local PTZ is not logged: only remote and web users'
		}
		p, _ := decode[struct {
			DeviceID string `json:"deviceId"`
			Channel  int    `json:"channel"`
			Preset   int    `json:"preset"`
		}](c.raw)
		a := c.x.Actor()
		if p.Preset == 0 && !ptz.first(a.ID+"|"+p.DeviceID+"|"+itoa(p.Channel), l.o.Now()) {
			return "", "", nil, false
		}
		d := map[string]any{"deviceId": p.DeviceID, "channel": p.Channel}
		if p.Preset > 0 {
			d["preset"] = p.Preset
		}
		return KindPTZ, target(p.DeviceID, p.Channel, c.dev(p.DeviceID)), d, true
	}
	return map[string]hook{
		rpc.MethodDevicesAdd: func(c *call) (string, string, map[string]any, bool) {
			r, ok := result[rpc.DeviceResult](c.res)
			if !ok {
				return "", "", nil, false
			}
			d := r.Device
			det := map[string]any{"deviceId": d.ID, "vendor": string(d.Info.Vendor), "model": d.Info.Model, "channels": len(d.Channels)}
			if d.Host != "" {
				det["host"] = d.Host
			}
			if d.Link != model.LinkDirect {
				det["link"] = string(d.Link)
			}
			return KindDeviceAdd, d.Name, det, true
		},
		rpc.MethodDevicesRemove: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.DeviceIDParams](c.raw)
			if strings.HasPrefix(p.DeviceID, "r-") {
				return "", "", nil, false // a device of another Hub: hub/client records it with its name
			}
			return KindDeviceRemove, target(p.DeviceID, 0, c.before), map[string]any{"deviceId": p.DeviceID}, true
		},
		rpc.MethodDevicesChannelsSet: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.DevicesChannelsSetParams](c.raw)
			det := map[string]any{"deviceId": p.DeviceID}
			if p.Restore {
				det["restored"] = true
			} else {
				det["removedChannels"] = p.Remove
			}
			return KindDeviceEdit, target(p.DeviceID, 0, c.dev(p.DeviceID)), det, true
		},
		rpc.MethodDevicesEventsSet: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.DevicesEventsSetParams](c.raw)
			return KindDeviceEdit, target(p.DeviceID, 0, c.dev(p.DeviceID)), map[string]any{"deviceId": p.DeviceID, "deviceEvents": p.On}, true
		},
		rpc.MethodSettingsSet: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.SettingsSetParams](c.raw)
			// ui.wall.* changes with every layout click: not worth an entry.
			if strings.HasPrefix(p.Key, "ui.wall.") || strings.HasPrefix(p.Key, "ui.window") {
				return "", "", nil, false
			}
			v := p.Value
			if len(v) > 64 {
				v = v[:64] + "…"
			}
			if len(clean(map[string]any{p.Key: 1})) == 0 {
				return KindSettings, p.Key, nil, true // a key that may hold a secret: no value
			}
			return KindSettings, p.Key, map[string]any{"value": v}, true
		},
		rpc.MethodDiagDebugSet: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.DiagDebugSetParams](c.raw)
			return KindSettings, "debug mode", map[string]any{"enabled": p.On}, true
		},
		rpc.MethodRecordingConfigSet: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.RecordingConfigSetParams](c.raw)
			d := map[string]any{}
			if p.Enabled != nil {
				d["enabled"] = *p.Enabled
			}
			if p.Dir != nil {
				d["folder"] = *p.Dir
			}
			if p.RetentionDays != nil {
				d["retentionDays"] = *p.RetentionDays
			}
			if p.MinFreePercent != nil {
				d["minFreePercent"] = *p.MinFreePercent
			}
			return KindRecordingConfig, "", d, true
		},
		rpc.MethodStorageFolderSet: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.StorageFolderSetParams](c.raw)
			return KindPicturesFolder, "", map[string]any{"folder": p.Dir}, true
		},
		rpc.MethodRecordingSettingsSet: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.RecordingSettingsSetParams](c.raw)
			d := map[string]any{"deviceId": p.DeviceID, "channel": p.Channel, "enabled": p.Enabled}
			if p.Mode != "" {
				d["mode"] = p.Mode
			}
			if p.Stream != "" {
				d["stream"] = p.Stream
			}
			if p.Schedule != nil {
				d["schedule"] = *p.Schedule != ""
			}
			return KindRecordingSettings, target(p.DeviceID, p.Channel, c.dev(p.DeviceID)), d, true
		},
		rpc.MethodNotifyConfigSet: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.NotifyConfigSetParams](c.raw)
			d := map[string]any{}
			names := []string{}
			if w := p.Webhook; w != nil {
				names = append(names, "webhook")
				d["webhook"] = map[string]any{"enabled": w.Enabled, "addressChanged": w.URL != nil, "secretChanged": w.Secret != nil}
			}
			return KindSettings, "notify." + strings.Join(names, ","), d, true
		},
		rpc.MethodNotifyIdentitySet: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.NotifyIdentitySetParams](c.raw)
			d := map[string]any{"id": p.ID, "provider": p.Provider, "name": p.Name, "enabled": p.Enabled, "chats": len(p.Chats), "tokenChanged": p.Token != nil && *p.Token != ""}
			return KindSettings, "notify.identity", d, true
		},
		rpc.MethodNotifyIdentityRemove: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.NotifyIdentityRemoveParams](c.raw)
			return KindSettings, "notify.identity remove", map[string]any{"id": p.ID}, true
		},
		rpc.MethodNotifySignInStart: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.NotifySignInStartParams](c.raw)
			return KindSettings, "notify.zalochat sign-in", map[string]any{"id": p.ID}, true
		},
		rpc.MethodNotifyLinkStart: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.NotifyLinkStartParams](c.raw)
			return KindSettings, "notify.identity link", map[string]any{"id": p.ID, "removeWebhook": p.RemoveWebhook}, true
		},
		rpc.MethodAlertsRulesSet: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.AlertRuleSetParams](c.raw)
			d := map[string]any{"deviceId": p.DeviceID, "channel": p.Channel, "scope": p.Scope, "removed": p.Part == nil}
			if p.Part != nil {
				d["enabled"], d["kinds"], d["zones"] = p.Part.Enabled, p.Part.Kinds, len(p.Part.Zones)
			}
			return KindSettings, "alerts " + target(p.DeviceID, p.Channel, c.dev(p.DeviceID)), d, true
		},
		rpc.MethodOutagesConfigSet: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[outage.Config](c.raw)
			return KindSettings, "outages", map[string]any{"enabled": p.Enabled, "send": p.Send, "waitSec": p.WaitSec,
				"quietStart": p.QuietStart, "quietEnd": p.QuietEnd, "offDevices": p.OffDevices, "offCameras": len(p.OffCameras)}, true
		},
		rpc.MethodAISettingsSet: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[struct {
				DeviceID string `json:"deviceId"`
				Channel  int    `json:"channel"`
				Enabled  *bool  `json:"enabled"`
				Plates   *bool  `json:"plates"`
				People   *bool  `json:"people"`
			}](c.raw)
			d := map[string]any{"deviceId": p.DeviceID, "channel": p.Channel}
			if p.Enabled != nil {
				d["enabled"] = *p.Enabled
			}
			if p.Plates != nil {
				d["plates"] = *p.Plates
			}
			if p.People != nil {
				d["people"] = *p.People
			}
			return KindSettings, "ai " + target(p.DeviceID, p.Channel, c.dev(p.DeviceID)), d, true
		},
		rpc.MethodAILiveStart: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.AILiveStartParams](c.raw)
			var cams []string
			for _, ch := range p.Channels {
				cams = append(cams, target(ch.DeviceID, ch.Channel, c.dev(ch.DeviceID)))
			}
			// A live search is a search too.
			return KindAISearch, strings.Join(cams, ", "), map[string]any{"live": true}, true
		},
		rpc.MethodAISearch: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.AISearchParams](c.raw)
			var cams []string
			for _, ch := range p.Channels {
				cams = append(cams, target(ch.DeviceID, ch.Channel, c.dev(ch.DeviceID)))
			}
			d := map[string]any{"from": p.From, "to": p.To, "kinds": p.Kinds}
			// Logged even when nothing is found.
			if r, ok := result[struct {
				Results []json.RawMessage `json:"results"`
				JobID   string            `json:"jobId"`
			}](c.res); ok {
				d["results"] = len(r.Results)
				if r.JobID != "" {
					d["jobId"] = r.JobID
				}
			}
			return KindAISearch, strings.Join(cams, ", "), d, true
		},
		rpc.MethodAIViolationsReview: func(c *call) (string, string, map[string]any, bool) {
			r, ok := result[struct {
				ID       int64  `json:"id"`
				DeviceID string `json:"deviceId"`
				Channel  int    `json:"channel"`
				RuleType string `json:"ruleType"`
				Status   string `json:"status"`
			}](c.res)
			if !ok || r.ID == 0 {
				return "", "", nil, false
			}
			return KindAIViolationReview, target(r.DeviceID, r.Channel, c.dev(r.DeviceID)),
				map[string]any{"id": r.ID, "ruleType": r.RuleType, "status": r.Status}, true
		},
		rpc.MethodAICountsAdjust: func(c *call) (string, string, map[string]any, bool) {
			p, ok := decode[rpc.AICountsAdjustParams](c.raw)
			if !ok {
				return "", "", nil, false
			}
			d := map[string]any{"clear": p.Clear}
			if p.Vehicle != nil {
				d["vehicleIn"], d["vehicleOut"] = p.Vehicle.In, p.Vehicle.Out
			}
			if p.Person != nil {
				d["personIn"], d["personOut"] = p.Person.In, p.Person.Out
			}
			return KindAICounts, target(p.DeviceID, p.Channel, c.dev(p.DeviceID)), d, true
		},
		rpc.MethodDevicesExportQR: func(c *call) (string, string, map[string]any, bool) {
			p, ok := decode[rpc.DeviceIDParams](c.raw)
			if !ok || p.DeviceID == "" {
				return "", "", nil, false
			}
			return KindDeviceExport, target(p.DeviceID, 0, c.dev(p.DeviceID)), nil, true
		},
		rpc.MethodAIObjectsList: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.AIObjectsListParams](c.raw)
			var cams []string
			for _, ch := range p.Channels {
				cams = append(cams, target(ch.DeviceID, ch.Channel, c.dev(ch.DeviceID)))
			}
			d := map[string]any{"from": p.From, "to": p.To, "objects": true}
			for k, v := range map[string][]string{"kinds": p.Kinds, "classes": p.Classes, "colors": p.Colors, "colors2": p.Colors2, "dirs": p.Dirs} {
				if len(v) > 0 {
					d[k] = v
				}
			}
			if p.Confidence != "" {
				d["confidence"] = p.Confidence
			}
			if r, ok := result[struct {
				Objects []json.RawMessage `json:"objects"`
			}](c.res); ok {
				d["results"] = len(r.Objects)
			}
			return KindAISearch, strings.Join(cams, ", "), d, true
		},
		rpc.MethodAIPlateClassesSet: func(c *call) (string, string, map[string]any, bool) {
			r, ok := result[struct {
				Scheme    string            `json:"scheme"`
				Effective []json.RawMessage `json:"effective"`
			}](c.res)
			if !ok {
				return "", "", nil, false
			}
			return KindAIPlateClasses, "", map[string]any{"scheme": r.Scheme, "classes": len(r.Effective)}, true
		},
		rpc.MethodAIPeopleAdd: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.AIPeopleAddParams](c.raw)
			return KindAIPeople, p.Name, map[string]any{"action": "add", "agreed": p.Agreed}, true
		},
		rpc.MethodAIPeopleRename: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.AIPersonParams](c.raw)
			return KindAIPeople, p.Name, map[string]any{"action": "rename", "id": p.ID}, true
		},
		rpc.MethodAIPeopleRemove: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.AIPersonParams](c.raw)
			return KindAIPeople, p.ID, map[string]any{"action": "remove", "id": p.ID}, true
		},
		rpc.MethodAIPeopleFaceAdd: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.AIFaceAddParams](c.raw)
			r, ok := result[struct {
				Reason string `json:"reason"`
			}](c.res)
			if !ok || r.Reason != "" {
				return "", "", nil, false // not kept
			}
			return KindAIPeople, p.PersonID, map[string]any{"action": "picture", "id": p.PersonID}, true
		},
		rpc.MethodAIPeopleLearn: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.AIPeopleLearnParams](c.raw)
			r, ok := result[struct {
				Reason string `json:"reason"`
			}](c.res)
			if !ok || r.Reason != "" {
				return "", "", nil, false // not kept
			}
			return KindAIPeople, p.PersonID, map[string]any{"action": "picture", "id": p.PersonID}, true
		},
		rpc.MethodAIPeopleActions: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.AIPeopleActionsParams](c.raw)
			return KindAIPeople, p.ID, map[string]any{"action": "actions", "id": p.ID, "notice": p.Actions.Notice, "message": p.Actions.Message, "picture": p.Actions.Picture}, true
		},
		rpc.MethodAIPeopleFaceRemove: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.AIFaceIDParams](c.raw)
			return KindAIPeople, "", map[string]any{"action": "picture.remove", "picture": p.ID}, true
		},
		rpc.MethodAIGatesSet: func(c *call) (string, string, map[string]any, bool) {
			p, ok := decode[rpc.AIGatesSetParams](c.raw)
			if !ok {
				return "", "", nil, false
			}
			d := map[string]any{"id": p.Gate.ID, "action": "set", "lanes": len(p.Gate.Lanes),
				"enabled": p.Gate.Enabled, "alertUnknown": p.Gate.AlertUnknown, "turnOnPlates": p.TurnOnPlates}
			if w := p.Gate.Webhook; w != nil {
				// Where passes go, never the secret.
				host := ""
				if u, err := url.Parse(w.URL); err == nil {
					host = u.Host
				}
				d["webhook"] = map[string]any{"enabled": w.Enabled, "host": host, "newSecret": w.Secret != "", "pictures": w.Pictures}
			}
			return KindAIGate, p.Gate.Name, d, true
		},
		rpc.MethodAIGatesDelete: func(c *call) (string, string, map[string]any, bool) {
			p, ok := decode[rpc.AIGateIDParams](c.raw)
			if !ok {
				return "", "", nil, false
			}
			return KindAIGate, p.ID, map[string]any{"id": p.ID, "action": "delete"}, true
		},
		rpc.MethodAIVisitsUpdate: func(c *call) (string, string, map[string]any, bool) {
			p, ok := decode[rpc.AIVisitsUpdateParams](c.raw)
			if !ok {
				return "", "", nil, false
			}
			d := map[string]any{"id": p.ID}
			if p.Close {
				d["action"], d["note"] = "close", p.Note
			} else {
				d["action"], d["plate"] = "plate", p.Plate
			}
			return KindAIVisit, "", d, true
		},
		rpc.MethodBackupSet: func(c *call) (string, string, map[string]any, bool) {
			p, ok := decode[rpc.BackupSetParams](c.raw)
			if !ok {
				return "", "", nil, false
			}
			// The folder, never the passphrase.
			return KindBackupConfig, filepath.Base(p.Config.Folder), map[string]any{"enabled": p.Config.Enabled, "folder": p.Config.Folder,
				"schedule": p.Config.Schedule, "time": p.Config.Time, "keep": p.Config.Keep, "pictures": p.Config.Pictures, "newPassphrase": p.Passphrase != nil}, true
		},
		rpc.MethodBackupRun: func(c *call) (string, string, map[string]any, bool) {
			r, ok := result[rpc.BackupInfo](c.res)
			if !ok {
				return "", "", nil, false
			}
			return KindBackupRun, filepath.Base(r.Status.LastPath), map[string]any{"file": r.Status.LastPath, "size": r.Status.LastSize}, true
		},
		rpc.MethodBackupConnect: func(c *call) (string, string, map[string]any, bool) {
			p, ok := decode[rpc.BackupConnectParams](c.raw)
			if !ok {
				return "", "", nil, false
			}
			// A sign-in is recorded when it finishes, not when its page opens.
			if remote.SignsIn(p.Kind) {
				return "", "", nil, false
			}
			// The service and address, never the keys.
			return KindBackupConfig, string(p.Kind), map[string]any{"drive": string(p.Kind), "action": "connect", "address": withoutLogin(p.URL)}, true
		},
		rpc.MethodBackupDisconnect: func(c *call) (string, string, map[string]any, bool) {
			p, ok := decode[rpc.BackupRemoteParams](c.raw)
			if !ok {
				return "", "", nil, false
			}
			return KindBackupConfig, string(p.Kind), map[string]any{"drive": string(p.Kind), "action": "disconnect"}, true
		},
		rpc.MethodOffsiteSet: func(c *call) (string, string, map[string]any, bool) {
			p, ok := decode[rpc.OffsiteSetParams](c.raw)
			if !ok {
				return "", "", nil, false
			}
			// Never the password.
			x := p.Config
			return KindOffsite, string(x.Drive), map[string]any{"action": "set", "enabled": x.Enabled, "drive": string(x.Drive), "groups": x.Groups, "everyday": x.Everyday,
				"cameras": len(x.Cameras), "keepDays": x.KeepDays, "maxGB": x.MaxGB, "limitMbps": x.LimitMbps, "encrypt": x.Encrypt, "newPassword": p.Password != nil}, true
		},
		rpc.MethodOffsiteDelete: func(c *call) (string, string, map[string]any, bool) {
			r, ok := result[rpc.OffsiteDeleteResult](c.res)
			if !ok {
				return "", "", nil, false
			}
			return KindOffsite, "", map[string]any{"action": "delete", "files": r.Deleted}, true
		},
		rpc.MethodBackupRestore: func(c *call) (string, string, map[string]any, bool) {
			r, ok := result[rpc.BackupRestoreResult](c.res)
			if !ok {
				return "", "", nil, false
			}
			m := r.Pending.Manifest
			return KindBackupRestore, filepath.Base(r.Pending.From), map[string]any{"file": r.Pending.From, "machine": m.Machine,
				"created": m.Created, "devices": m.Devices, "safetyBackup": r.Pending.Safety}, true
		},
		rpc.MethodAIVehiclesSet: func(c *call) (string, string, map[string]any, bool) {
			r, ok := result[rpc.AIVehiclesSetResult](c.res)
			if !ok {
				return "", "", nil, false
			}
			return KindAIVehicles, "", map[string]any{"added": r.Added, "updated": r.Updated}, true
		},
		rpc.MethodAIVehiclesDel: func(c *call) (string, string, map[string]any, bool) {
			p, ok := decode[rpc.AIVehicleIDParams](c.raw)
			if !ok {
				return "", "", nil, false
			}
			return KindAIVehicles, "", map[string]any{"deleted": p.ID}, true
		},
		rpc.MethodAIPause: func(c *call) (string, string, map[string]any, bool) {
			p, ok := decode[rpc.AIPauseParams](c.raw)
			if !ok {
				return "", "", nil, false
			}
			return KindAIPause, "", map[string]any{"paused": p.Paused}, true
		},
		rpc.MethodAIVisitAlertsSet: func(c *call) (string, string, map[string]any, bool) {
			p, ok := decode[rpc.AIVisitAlerts](c.raw)
			if !ok {
				return "", "", nil, false
			}
			return KindAIPause, "", map[string]any{"vehicleIn": p.In, "vehicleOut": p.Out, "unknown": p.Unknown, "overstay": p.Overstay,
				"notice": p.Notice, "message": p.Message}, true
		},
		rpc.MethodAIBackgroundSet: func(c *call) (string, string, map[string]any, bool) {
			p, ok := decode[rpc.AIBackgroundParams](c.raw)
			if !ok {
				return "", "", nil, false
			}
			return KindAIPause, "", map[string]any{"background": p.On}, true
		},
		rpc.MethodAIModulesSet: func(c *call) (string, string, map[string]any, bool) {
			p, ok := decode[rpc.AIModuleParams](c.raw)
			if !ok {
				return "", "", nil, false
			}
			return KindAIPause, "", map[string]any{"module": p.Module, "on": p.On}, true
		},
		rpc.MethodAIPlatesSearch: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.AIPlatesSearchParams](c.raw)
			var cams []string
			for _, ch := range p.Channels {
				cams = append(cams, target(ch.DeviceID, ch.Channel, c.dev(ch.DeviceID)))
			}
			// What was looked for is part of the record.
			d := map[string]any{"from": p.From, "to": p.To, "plate": p.Plate.Text, "mode": p.Plate.Mode}
			if len(p.Classes) > 0 {
				d["classes"] = p.Classes
			}
			if len(p.Colors) > 0 {
				d["colors"] = p.Colors
			}
			if r, ok := result[struct {
				Results []json.RawMessage `json:"results"`
			}](c.res); ok {
				d["results"] = len(r.Results)
			}
			return KindAISearch, strings.Join(cams, ", "), d, true
		},
		rpc.MethodHubConfigSet: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.HubConfigSetParams](c.raw)
			d := map[string]any{}
			if p.Role != nil {
				d["role"] = *p.Role
			}
			if p.RelayMode != nil {
				d["relay"] = *p.RelayMode
			}
			if p.Name != nil {
				d["name"] = *p.Name
			}
			return KindHubConfig, "", d, true
		},
		rpc.MethodHubTURNSet: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.HubTURNSetParams](c.raw)
			return KindHubConfig, "", map[string]any{"ownTurn": p.KeyID != ""}, true
		},
		rpc.MethodHubClientsUpdate: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.HubClientUpdateParams](c.raw)
			return KindHubClientUpdate, p.ID, map[string]any{"clientId": p.ID, "role": p.Role, "channels": len(p.Channels)}, true
		},
		rpc.MethodHubClientsRevoke: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[rpc.HubIDParams](c.raw)
			return KindHubClientRevoke, p.ID, map[string]any{"clientId": p.ID}, true
		},
		rpc.MethodHubConnectPair: func(c *call) (string, string, map[string]any, bool) {
			r, _ := result[rpc.HubStatus](c.res)
			d := map[string]any{}
			name := ""
			if r.Remote != nil {
				d["hubId"], d["role"] = r.Remote.HubID, r.Remote.Role
				name = r.Remote.Name
			}
			return KindHubConnect, name, d, true
		},
		rpc.MethodPTZMove:       ptzHook,
		rpc.MethodPTZPresetGoto: ptzHook,
		rpc.MethodClipStop: func(c *call) (string, string, map[string]any, bool) {
			r, ok := result[rpc.ClipStopResult](c.res)
			if !ok || r.Path == "" {
				return "", "", nil, false
			}
			return KindExportClip, filepath.Base(r.Path), map[string]any{"bytes": r.Bytes, "sha256": r.SHA256}, true
		},
		rpc.MethodImageSave: func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[struct {
				DeviceID string `json:"deviceId"`
				Channel  int    `json:"channel"`
			}](c.raw)
			r, ok := result[rpc.ImageSaveResult](c.res)
			if !ok {
				return "", "", nil, false
			}
			return KindExportImage, target(p.DeviceID, p.Channel, c.dev(p.DeviceID)),
				map[string]any{"file": filepath.Base(r.Path), "sha256": r.SHA256}, true
		},
		// The security check (another workstream) registers security.fix;
		// when it is there, every applied fix is logged.
		"security.fix": func(c *call) (string, string, map[string]any, bool) {
			p, _ := decode[struct {
				DeviceID string `json:"deviceId"`
				ID       string `json:"id"`
				Finding  string `json:"finding"`
			}](c.raw)
			f := p.Finding
			if f == "" {
				f = p.ID
			}
			return KindSecurityFix, target(p.DeviceID, 0, c.dev(p.DeviceID)), map[string]any{"deviceId": p.DeviceID, "finding": f}, true
		},
	}
}

// Instrument wraps the handlers of srv so successful calls of the methods
// above are logged with the session's actor. Call it after every handler is
// registered and before Serve.
func (l *Log) Instrument(srv *rpc.Server, devices Devices) {
	name := func(ctx context.Context, id string) string {
		if devices == nil || id == "" {
			return ""
		}
		d, err := devices.GetDevice(ctx, id)
		if err != nil || d == nil {
			return ""
		}
		return d.Name
	}
	for method, h := range l.hooks() {
		srv.Wrap(method, func(next rpc.Handler) rpc.Handler {
			return func(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
				c := &call{ctx: ctx, x: x, raw: raw, dev: func(id string) string { return name(ctx, id) }}
				if method == rpc.MethodDevicesRemove {
					p, _ := decode[rpc.DeviceIDParams](raw)
					c.before = name(ctx, p.DeviceID)
				}
				res, err := next(ctx, x, raw)
				if err != nil {
					return res, err
				}
				c.res = res
				if kind, tgt, det, ok := h(c); ok {
					l.Record(ctx, x.Actor(), kind, tgt, det)
				}
				return res, nil
			}
		})
	}
}

// withoutLogin drops a "user:password@" someone typed into an address.
func withoutLogin(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	return u.String()
}
