// Package audit is the audit log: an append-only record of
// who did what and when on this computer. Each entry carries the SHA-256 of
// the previous one, so editing or deleting an entry in the database breaks
// the chain and audit.verify reports where. Entries never hold secrets:
// the details of each kind are built from an allow-list of fields
// (instrument.go), never from raw parameters.
package audit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

// Kinds of entries. The UI groups them by the part before the first dot.
const (
	KindDeviceAdd    = "device.add"
	KindDeviceRemove = "device.remove"
	KindDeviceEdit   = "device.edit"
	// KindDeviceExport: a device's login drawn as an export code.
	KindDeviceExport      = "device.export"
	KindDeviceCredentials = "device.credentials"
	KindDeviceVideoKey    = "device.videokey" // the password itself is never in it
	KindDeviceTimeSync    = "device.timeSync"
	KindRecordingConfig   = "recording.config"
	KindRecordingSettings = "recording.settings"
	KindPicturesFolder    = "pictures.folder"
	KindHubConfig         = "hub.config"
	KindHubPair           = "hub.pair"
	KindHubClientUpdate   = "hub.clientUpdate"
	KindHubClientRevoke   = "hub.clientRevoke"
	KindHubHandover       = "hub.handover"
	KindHubMaintenanceEnd = "hub.maintenanceEnd"
	KindHubConnect        = "hub.connect"
	KindSessionStart      = "session.start"
	KindSessionEnd        = "session.end"
	KindSecurityFix       = "security.fix"
	KindSettings          = "settings.change"
	KindPTZ               = "ptz.remote"
	KindExportClip        = "export.clip"
	KindExportImage       = "export.image"
	KindExportAudit       = "export.audit"
	KindInstaller         = "installer.mode"
	KindAuditPruned       = "audit.pruned"
	KindWebSetup          = "web.setup"
	KindWebLogin          = "web.login"
	KindWebLoginFailed    = "web.loginFailed"
	KindWebPassword       = "web.password"
	// KindAISearch: a search of recordings with AI.
	KindAISearch = "ai.search"
	// KindAIViolationReview: a rule violation confirmed, dismissed or put
	// back.
	KindAIViolationReview = "ai.violation.review"
	// KindAICounts: the in/out counts of a camera corrected by hand.
	KindAICounts = "ai.counts"
	// KindAIPlateClasses: the plate classes changed (what plate colours
	// mean).
	KindAIPlateClasses = "ai.plate.classes"
	// KindAIPeople: somebody enrolled, renamed or removed, or one of their
	// pictures added or removed. Never a picture.
	KindAIPeople = "ai.people"
	// KindAIGate: a gate of the vehicle log added, changed or removed;
	// KindAIVisit: a visit corrected or closed by hand; KindAIVehicles: the
	// vehicle list changed; KindAIPause: AI paused or resumed.
	KindAIGate     = "ai.gate"
	KindAIVisit    = "ai.visit"
	KindAIVehicles = "ai.vehicles"
	KindAIPause    = "ai.pause"
	// KindBackupConfig: the backup setup changed; KindBackupRun: a backup
	// written by hand; KindBackupRestore: a restore staged, and
	// KindBackupRestored: applied at the next start.
	KindBackupConfig   = "backup.config"
	KindBackupRun      = "backup.run"
	KindBackupRestore  = "backup.restore"
	KindBackupRestored = "backup.restored"
	// KindOffsite: sending recordings to a storage changed (action set), or
	// files were deleted there by hand (action delete).
	KindOffsite = "offsite.config"
	// KindPicturesClear: pictures deleted from Settings, with how many.
	KindPicturesClear = "pictures.clear"
)

// Settings keys.
const (
	KeyRetention = "audit.retentionDays"
	keyAnchor    = "audit.anchor" // prev hash of the oldest entry kept after pruning
	vaultHead    = "audit/head"   // "<id> <hash>" of the newest entry
)

// DefaultRetention is how long entries are kept unless the user changes it.
const DefaultRetention = 365 * 24 * time.Hour

// Store is what the log needs from the database.
type Store interface {
	store.AuditLog
	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Options configures a Log.
type Options struct {
	Store Store
	// Vault keeps a copy of the newest entry's hash outside the database,
	// so deleting the newest entries is detected too. Optional.
	Vault  vault.Vault
	Logger *slog.Logger
	Now    func() time.Time
	// Notify is told about each new entry (the UI refreshes). Optional.
	Notify func(Entry)
}

// Log appends and reads entries.
type Log struct {
	o   Options
	log *slog.Logger
	mu  sync.Mutex // serialises appends: each needs the previous hash
}

// New returns a Log.
func New(o Options) *Log {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Log{o: o, log: o.Logger.With("component", "audit")}
}

// Entry is an entry as the RPC returns it.
type Entry struct {
	ID     int64          `json:"id"`
	Time   time.Time      `json:"time"`
	Kind   string         `json:"kind"`
	Actor  rpc.Actor      `json:"actor"`
	Target string         `json:"target,omitempty"`
	Detail map[string]any `json:"detail,omitempty"`
	Hash   string         `json:"hash"`
}

// Hash is the chain hash of an entry: SHA-256 over the previous hash and
// the entry's fields, each on its own line, as lower-case hex.
func Hash(e store.AuditEntry) string {
	h := sha256.New()
	for _, f := range []string{"vnvr-audit-v1", e.PrevHash, strconv.FormatInt(e.ID, 10),
		strconv.FormatInt(e.Time.UnixMilli(), 10), e.Kind, e.ActorKind, e.ActorID, e.ActorName, e.Target, e.Detail} {
		// Length-prefix each field so no two entries hash the same input.
		h.Write([]byte(strconv.Itoa(len(f))))
		h.Write([]byte{':'})
		h.Write([]byte(f))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Record appends an entry. Errors are logged, never returned: an action
// must not fail because it could not be logged. detail must not hold
// secrets; keys whose names look like secrets are dropped anyway.
func (l *Log) Record(ctx context.Context, a rpc.Actor, kind, target string, detail map[string]any) {
	if l == nil {
		return
	}
	if _, err := l.append(ctx, a, kind, target, detail); err != nil {
		l.log.Error("audit: cannot record", "kind", kind, "err", rpc.Redact(err.Error()))
	}
}

var secretKey = []string{"password", "passwd", "token", "secret", "key", "credential", "pin", "url", "otp"}

// clean drops values a secret could hide in, recursively.
func clean(d map[string]any) map[string]any {
	if len(d) == 0 {
		return nil
	}
	out := make(map[string]any, len(d))
	for k, v := range d {
		lk := strings.ToLower(k)
		bad := false
		for _, s := range secretKey {
			if strings.Contains(lk, s) && lk != "keys" {
				bad = true
				break
			}
		}
		if bad {
			continue
		}
		if m, ok := v.(map[string]any); ok {
			v = clean(m)
		}
		if s, ok := v.(string); ok && len(s) > 200 {
			v = s[:200]
		}
		out[k] = v
	}
	return out
}

func (l *Log) append(ctx context.Context, a rpc.Actor, kind, target string, detail map[string]any) (Entry, error) {
	if a.Kind == "" {
		a.Kind = rpc.ActorLocal
	}
	if a.Kind != rpc.ActorRemote && a.Kind != rpc.ActorWeb && a.Kind != rpc.ActorAgent {
		a.ID, a.Name = "", ""
	}
	detail = clean(detail)
	dj := []byte("{}")
	if len(detail) > 0 {
		var err error
		if dj, err = json.Marshal(detail); err != nil { // map keys are sorted
			return Entry{}, err
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	// A detached context: the caller's may be canceled as its call ends.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	prev, err := l.o.Store.LastAudit(ctx)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return Entry{}, err
	}
	if errors.Is(err, store.ErrNotFound) {
		// Empty log: continue from the anchor if everything was pruned.
		prev = store.AuditEntry{}
		if anc, err := l.o.Store.GetSetting(ctx, keyAnchor); err == nil {
			if id, h, ok := parseHead(anc); ok {
				prev.ID, prev.Hash = id-1, h
			}
		}
	}
	e := store.AuditEntry{ID: prev.ID + 1, Time: l.o.Now(), Kind: kind, ActorKind: a.Kind, ActorID: a.ID,
		ActorName: a.Name, Target: target, Detail: string(dj), PrevHash: prev.Hash}
	e.Hash = Hash(e)
	if err := l.o.Store.InsertAudit(ctx, e); err != nil {
		return Entry{}, err
	}
	if l.o.Vault != nil {
		if err := l.o.Vault.Put(vaultHead, []byte(strconv.FormatInt(e.ID, 10)+" "+e.Hash)); err != nil {
			l.log.Warn("audit: cannot keep the newest hash in the vault", "err", rpc.Redact(err.Error()))
		}
	}
	out := toEntry(e)
	if l.o.Notify != nil {
		l.o.Notify(out)
	}
	return out, nil
}

func parseHead(s string) (int64, string, bool) {
	id, h, ok := strings.Cut(strings.TrimSpace(s), " ")
	if !ok {
		return 0, "", false
	}
	n, err := strconv.ParseInt(id, 10, 64)
	return n, h, err == nil && len(h) == 64
}

func toEntry(e store.AuditEntry) Entry {
	out := Entry{ID: e.ID, Time: e.Time, Kind: e.Kind, Actor: rpc.Actor{Kind: e.ActorKind, ID: e.ActorID, Name: e.ActorName},
		Target: e.Target, Hash: e.Hash}
	if e.Detail != "" && e.Detail != "{}" {
		_ = json.Unmarshal([]byte(e.Detail), &out.Detail)
	}
	return out
}

// Query filters List.
type Query struct {
	From   time.Time `json:"from,omitzero"`
	To     time.Time `json:"to,omitzero"`
	Kinds  []string  `json:"kinds,omitempty"`
	Actor  string    `json:"actor,omitempty"`
	Before int64     `json:"before,omitempty"` // id cursor from the previous page
	Limit  int       `json:"limit,omitempty"`  // default 100, max 500
}

// List returns one page, newest first, and the cursor of the next page
// (0 when this is the last).
func (l *Log) List(ctx context.Context, q Query) ([]Entry, int64, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, 500)
	rows, err := l.o.Store.ListAudit(ctx, store.AuditQuery{From: q.From, To: q.To, Kinds: q.Kinds, Actor: q.Actor,
		BeforeID: q.Before, Limit: limit + 1})
	if err != nil {
		return nil, 0, err
	}
	var next int64
	if len(rows) > limit {
		rows = rows[:limit]
		next = rows[limit-1].ID
	}
	out := make([]Entry, 0, len(rows))
	for _, r := range rows {
		out = append(out, toEntry(r))
	}
	return out, next, nil
}

// Result of Verify.
type Result struct {
	OK      bool   `json:"ok"`
	Checked int    `json:"checked"`
	FirstID int64  `json:"firstId,omitempty"`
	LastID  int64  `json:"lastId,omitempty"`
	BadID   int64  `json:"badId,omitempty"` // the first entry that does not match
	Problem string `json:"problem,omitempty"`
}

// Problems Verify reports (the UI translates them).
const (
	ProblemEdited    = "edited"    // an entry's fields do not match its hash
	ProblemMissing   = "missing"   // an entry between two others was removed
	ProblemStart     = "start"     // the oldest entries were removed outside retention
	ProblemTruncated = "truncated" // the newest entries were removed
)

// Verify walks the whole chain, oldest first.
func (l *Log) Verify(ctx context.Context) (Result, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var r Result
	anchor := ""
	if anc, err := l.o.Store.GetSetting(ctx, keyAnchor); err == nil {
		if _, h, ok := parseHead(anc); ok {
			anchor = h
		}
	}
	var prev *store.AuditEntry
	var after int64
	for {
		page, err := l.o.Store.ListAudit(ctx, store.AuditQuery{Asc: true, AfterID: after, Limit: 1000})
		if err != nil {
			return r, err
		}
		if len(page) == 0 {
			break
		}
		for i := range page {
			e := page[i]
			if r.Checked == 0 {
				r.FirstID = e.ID
				if e.PrevHash != anchor {
					return fail(r, e.ID, ProblemStart), nil
				}
			} else if e.ID != prev.ID+1 || e.PrevHash != prev.Hash {
				return fail(r, e.ID, ProblemMissing), nil
			}
			if Hash(e) != e.Hash {
				return fail(r, e.ID, ProblemEdited), nil
			}
			r.Checked++
			r.LastID = e.ID
			prev = &page[i]
		}
		after = page[len(page)-1].ID
	}
	// An empty log that was never pruned is a fresh database (a reinstall
	// keeps the vault): nothing to compare with.
	if l.o.Vault != nil && (prev != nil || anchor != "") {
		if b, err := l.o.Vault.Get(vaultHead); err == nil {
			if id, h, ok := parseHead(string(b)); ok && (prev == nil || prev.ID < id || (prev.ID == id && prev.Hash != h)) {
				return fail(r, id, ProblemTruncated), nil
			}
		}
	}
	r.OK = true
	return r, nil
}

func fail(r Result, id int64, p string) Result {
	r.OK, r.BadID, r.Problem = false, id, p
	return r
}

// Retention returns the configured retention.
func (l *Log) Retention(ctx context.Context) time.Duration {
	if v, err := l.o.Store.GetSetting(ctx, KeyRetention); err == nil {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 {
			return time.Duration(n) * 24 * time.Hour
		}
	}
	return DefaultRetention
}

// Prune removes entries older than the retention. The hash of the last one
// removed becomes the anchor the oldest kept entry is checked against, and
// an entry records the pruning.
func (l *Log) Prune(ctx context.Context) error {
	cut := l.o.Now().Add(-l.Retention(ctx))
	l.mu.Lock()
	n, last, err := l.o.Store.DeleteAuditBefore(ctx, cut)
	if err == nil && n > 0 {
		err = l.o.Store.SetSetting(ctx, keyAnchor, strconv.FormatInt(last.ID+1, 10)+" "+last.Hash)
	}
	l.mu.Unlock()
	if err != nil || n == 0 {
		return err
	}
	l.Record(ctx, rpc.Actor{Kind: rpc.ActorSystem}, KindAuditPruned, "", map[string]any{"removed": n, "before": cut.UTC().Format(time.RFC3339)})
	return nil
}

// Run prunes once now and then daily until ctx ends.
func (l *Log) Run(ctx context.Context) {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		if err := l.Prune(ctx); err != nil && ctx.Err() == nil {
			l.log.Warn("audit: prune failed", "err", rpc.Redact(err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
