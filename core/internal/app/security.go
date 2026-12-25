package app

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/security"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// Security health check (docs/reference/local-rpc.md security.*).
// Results live in settings keys that settings.set cannot write:
//
//	security.report.<device id>  last DeviceSecurity (JSON)
//	security.ack.<device id>     fingerprints of findings kept as they are
//	security.lastRun             RFC 3339 time of the last check of every device
const (
	securityReportKey  = "security.report."
	securityAckKey     = "security.ack."
	securityLastRunKey = "security.lastRun"

	securityDeviceTimeout = 40 * time.Second
	securityConcurrency   = 4
)

// SecurityProbes are the network checks that do not go through a driver.
// Tests replace them; nil fields use the real ones.
type SecurityProbes struct {
	Dial  security.Dialer
	ONVIF func(ctx context.Context, baseURL string) (anonymous, ok bool)
}

type securityState struct {
	mu      sync.Mutex // serialises runs of the whole list
	devMu   sync.Map   // device id -> *sync.Mutex
	nextRun time.Time
	stop    context.CancelFunc
	done    chan struct{}
}

func (a *App) registerSecurity(s *rpc.Server) {
	s.Handle(rpc.MethodSecurityReport, a.securityReport)
	s.Handle(rpc.MethodSecurityAudit, a.securityAudit)
	s.Handle(rpc.MethodSecurityFix, a.securityFix)
	s.Handle(rpc.MethodSecurityAck, a.securityAck)
}

func (a *App) securityReport(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.SecurityParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	list, err := a.securityDevices(ctx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	res := rpc.SecurityResult{Devices: []model.DeviceSecurity{}}
	for i := range list {
		if r, ok := a.storedSecurity(ctx, list[i].ID); ok {
			res.Devices = append(res.Devices, r)
		}
	}
	a.fillRunTimes(ctx, &res)
	return res, nil
}

func (a *App) securityAudit(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.SecurityParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	list, err := a.securityDevices(ctx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	// The check runs on its own context: the UI's call gives up after 30 s,
	// so answer after securityAuditWait with what is done and let the rest
	// arrive as security.changed.
	done := make(chan []model.DeviceSecurity, 1)
	go func() { done <- a.auditDevices(context.WithoutCancel(ctx), list, p.DeviceID == "", false) }()
	res := rpc.SecurityResult{}
	select {
	case res.Devices = <-done:
	case <-time.After(a.securityAuditWait()):
		res.Devices = []model.DeviceSecurity{}
		for i := range list {
			if r, ok := a.storedSecurity(ctx, list[i].ID); ok {
				res.Devices = append(res.Devices, r)
			}
		}
	}
	a.fillRunTimes(ctx, &res)
	return res, nil
}

func (a *App) securityAuditWait() time.Duration {
	if a.d.SecurityAuditWait > 0 {
		return a.d.SecurityAuditWait
	}
	return 25 * time.Second
}

func (a *App) securityFix(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.SecurityFixParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.Action != model.ActionUPnPOff && p.Action != model.ActionP2POff {
		return nil, invalid("Invalid parameters")
	}
	d, drv, t, err := a.loadDevice(ctx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	if p.Action == model.ActionP2POff && d.Link != model.LinkDirect {
		// Turning P2P off would cut the very connection VNVR uses.
		return nil, invalid("VNVR reaches this device through the vendor's cloud, so P2P cannot be turned off from here")
	}
	fx, ok := drv.(drivers.SecurityFixer)
	if !ok {
		return nil, errUnsupported
	}
	mu := a.securityDeviceLock(d.ID)
	mu.Lock()
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	err = fx.SecurityFix(cctx, t, p.Action)
	cancel()
	mu.Unlock()
	if err != nil {
		a.log.Warn("security: fix failed", "device", d.ID, "action", string(p.Action), "err", rpc.Redact(err.Error()))
		return nil, mapErr(err)
	}
	a.log.Info("security: fix applied on the user's request", "device", d.ID, "action", string(p.Action))
	out := a.auditDevices(ctx, []model.Device{*d}, false, false)
	return rpc.SecurityDeviceResult{Device: out[0]}, nil
}

func (a *App) securityAck(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.SecurityAckParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.DeviceID == "" || p.FindingID == "" {
		return nil, invalid("Invalid parameters")
	}
	if _, err := a.d.Store.GetDevice(ctx, p.DeviceID); err != nil {
		return nil, mapErr(err)
	}
	r, ok := a.storedSecurity(ctx, p.DeviceID)
	if !ok {
		return nil, rpc.NewError(rpc.CodeNotFound, "Finding not found")
	}
	i := slices.IndexFunc(r.Findings, func(f model.SecurityFinding) bool { return f.ID == p.FindingID })
	if i < 0 {
		return nil, rpc.NewError(rpc.CodeNotFound, "Finding not found")
	}
	fp := security.Fingerprint(r.Findings[i])
	acks := a.securityAcks(ctx, p.DeviceID)
	acks = slices.DeleteFunc(acks, func(s string) bool { return s == fp })
	if p.Ack {
		acks = append(acks, fp)
	}
	b, _ := json.Marshal(acks)
	if err := a.d.Store.SetSetting(ctx, securityAckKey+p.DeviceID, string(b)); err != nil {
		return nil, err
	}
	r = a.applyAcks(ctx, r)
	a.notify(rpc.NotifySecurityChanged, rpc.SecurityResult{Devices: []model.DeviceSecurity{r}})
	return rpc.SecurityDeviceResult{Device: r}, nil
}

// securityDevices is one device (id given) or all of them.
func (a *App) securityDevices(ctx context.Context, id string) ([]model.Device, error) {
	if id != "" {
		d, err := a.d.Store.GetDevice(ctx, id)
		if err != nil {
			return nil, mapErr(err)
		}
		return []model.Device{*d}, nil
	}
	return a.d.Store.ListDevices(ctx)
}

func (a *App) fillRunTimes(ctx context.Context, res *rpc.SecurityResult) {
	if v, err := a.d.Store.GetSetting(ctx, securityLastRunKey); err == nil {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			res.LastRunAt = &t
		}
	}
	a.sec.mu.Lock()
	next := a.sec.nextRun
	a.sec.mu.Unlock()
	if !next.IsZero() {
		res.NextRunAt = &next
	}
}

func (a *App) securityDeviceLock(id string) *sync.Mutex {
	v, _ := a.sec.devMu.LoadOrStore(id, &sync.Mutex{})
	return v.(*sync.Mutex)
}

// auditDevices checks list (a few devices at a time), stores the results,
// tells the clients, and, when scheduled, raises alerts for new warn or
// critical findings. all records the time of a check of every device.
func (a *App) auditDevices(ctx context.Context, list []model.Device, all, scheduled bool) []model.DeviceSecurity {
	out := make([]model.DeviceSecurity, len(list))
	sem := make(chan struct{}, securityConcurrency)
	var wg sync.WaitGroup
	for i := range list {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			d := &list[i]
			mu := a.securityDeviceLock(d.ID)
			mu.Lock()
			defer mu.Unlock()
			prev, hadPrev := a.storedSecurity(ctx, d.ID)
			r := a.auditOne(ctx, d)
			// A failed check keeps what was found before, so a device that
			// is offline for a day does not lose its findings.
			if r.Error != "" && hadPrev && len(r.Findings) == 0 {
				r.Findings = prev.Findings
				r.Checked = prev.Checked
			}
			a.storeSecurity(ctx, r)
			r = a.applyAcks(ctx, r)
			if scheduled {
				a.alertNew(d, prev, hadPrev, r)
			}
			out[i] = r
		}()
	}
	wg.Wait()
	if all && ctx.Err() == nil {
		_ = a.d.Store.SetSetting(context.WithoutCancel(ctx), securityLastRunKey, time.Now().UTC().Format(time.RFC3339))
	}
	if len(out) > 0 {
		a.notify(rpc.NotifySecurityChanged, rpc.SecurityResult{Devices: out})
	}
	return out
}

// auditOne runs every check on one device. It never changes the device.
func (a *App) auditOne(ctx context.Context, d *model.Device) model.DeviceSecurity {
	ctx, cancel := context.WithTimeout(ctx, securityDeviceTimeout)
	defer cancel()
	res := model.DeviceSecurity{DeviceID: d.ID, CheckedAt: time.Now().UTC(), Findings: []model.SecurityFinding{}, Checked: []string{}}
	drv, ok := a.d.Drivers.Get(d.Info.Vendor)
	if !ok {
		res.Error = errUnsupported.Message
		return res
	}
	creds, err := a.creds(d.ID)
	if err != nil {
		res.Error = securityErr(err)
		return res
	}
	if a.awaitsPassword(ctx, d.ID, creds) {
		res.Error = errAwaitsPassword.Message
		return res
	}
	t := a.target(d, creds)
	in := security.Input{
		Vendor:         d.Info.Vendor,
		Creds:          creds,
		Firmware:       d.Info.Firmware,
		HTTPS:          t.HTTPS,
		ViaVendorCloud: d.Link != model.LinkDirect,
	}
	if _, ok := drv.(drivers.SecurityFixer); ok {
		in.CanFix = []model.SecurityAction{model.ActionUPnPOff, model.ActionP2POff}
	}

	// Driver facts; this also checks the stored credentials.
	if au, ok := drv.(drivers.SecurityAuditor); ok {
		rep, err := au.Security(ctx, t)
		switch {
		case err == nil:
			in.Report, in.CredsOK = rep, true
		case errors.Is(err, drivers.ErrUnsupported):
		default:
			res.Error = securityErr(err)
			a.log.Info("security: check failed", "device", d.ID, "err", rpc.Redact(err.Error()))
			return res
		}
	}
	if !in.CredsOK {
		if _, err := drv.Probe(ctx, t); err != nil {
			res.Error = securityErr(err)
			a.log.Info("security: check failed", "device", d.ID, "err", rpc.Redact(err.Error()))
			return res
		}
		in.CredsOK = true
	}

	// Generic checks need the device's address; a device behind the vendor
	// cloud has none (its target is a loopback tunnel).
	if d.Link == model.LinkDirect && d.Host != "" {
		in.Open = security.OpenPorts(ctx, a.d.SecurityProbes.Dial, d.Host, security.Ports)
		if d.Info.Vendor != model.VendorRTSP {
			port := d.Port
			if port == 0 {
				port = 80
			}
			base := "http://" + net.JoinHostPort(d.Host, strconv.Itoa(port))
			onvif := a.d.SecurityProbes.ONVIF
			if onvif == nil {
				onvif = func(ctx context.Context, base string) (bool, bool) {
					return security.ONVIFAnonymous(ctx, &http.Client{Timeout: 4 * time.Second}, base)
				}
			}
			if anon, ok := onvif(ctx, base); ok {
				in.ONVIFAnonymous = &anon
			}
		}
	}
	res.Findings, res.Checked = security.Audit(in, security.Vulns)
	return res
}

func securityErr(err error) string {
	var re *rpc.Error
	if errors.As(mapErr(err), &re) {
		return re.Message
	}
	return "The check could not finish"
}

func (a *App) storedSecurity(ctx context.Context, id string) (model.DeviceSecurity, bool) {
	v, err := a.d.Store.GetSetting(ctx, securityReportKey+id)
	if err != nil || v == "" {
		return model.DeviceSecurity{}, false
	}
	var r model.DeviceSecurity
	if json.Unmarshal([]byte(v), &r) != nil || r.DeviceID != id {
		return model.DeviceSecurity{}, false
	}
	if r.Findings == nil {
		r.Findings = []model.SecurityFinding{}
	}
	if r.Checked == nil {
		r.Checked = []string{}
	}
	return a.applyAcks(ctx, r), true
}

func (a *App) storeSecurity(ctx context.Context, r model.DeviceSecurity) {
	for i := range r.Findings {
		r.Findings[i].Acknowledged = false
	}
	b, err := json.Marshal(r)
	if err == nil {
		err = a.d.Store.SetSetting(context.WithoutCancel(ctx), securityReportKey+r.DeviceID, string(b))
	}
	if err != nil {
		a.log.Warn("security: cannot store the result", "device", r.DeviceID, "err", rpc.Redact(err.Error()))
	}
}

func (a *App) securityAcks(ctx context.Context, id string) []string {
	v, err := a.d.Store.GetSetting(ctx, securityAckKey+id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil
	}
	var acks []string
	_ = json.Unmarshal([]byte(v), &acks)
	return acks
}

func (a *App) applyAcks(ctx context.Context, r model.DeviceSecurity) model.DeviceSecurity {
	acks := a.securityAcks(ctx, r.DeviceID)
	fs := make([]model.SecurityFinding, len(r.Findings))
	for i, f := range r.Findings {
		f.Acknowledged = slices.Contains(acks, security.Fingerprint(f))
		fs[i] = f
	}
	r.Findings = fs
	return r
}

// forgetSecurity drops the stored check of a removed device.
func (a *App) forgetSecurity(ctx context.Context, id string) {
	_ = a.d.Store.SetSetting(ctx, securityReportKey+id, "")
	_ = a.d.Store.SetSetting(ctx, securityAckKey+id, "")
}

// alertNew reports warn and critical findings that the previous check did
// not have and the user has not kept as they are.
func (a *App) alertNew(d *model.Device, prev model.DeviceSecurity, hadPrev bool, now model.DeviceSecurity) {
	seen := map[string]bool{}
	if hadPrev {
		for _, f := range prev.Findings {
			seen[security.Fingerprint(f)] = true
		}
	}
	for _, f := range now.Findings {
		if f.Severity.Rank() < model.SeverityWarn.Rank() || f.Acknowledged || seen[security.Fingerprint(f)] {
			continue
		}
		a.log.Warn("security: new finding", "device", d.ID, "finding", f.ID, "severity", string(f.Severity))
		// TODO(notification-center): hand the alert to the Notification
		// Center once its RPC is on main (another session is adding it).
		// Until then clients get security.alert and the log has the line
		// above.
		a.notify(rpc.NotifySecurityAlert, rpc.SecurityAlert{DeviceID: d.ID, DeviceName: d.Name, Finding: f})
	}
}

// startSecurity runs the daily check in the background: first after
// SecurityDelay (2 min) or a day after the last full check, whichever is
// later, then every SecurityEvery (24 h).
func (a *App) startSecurity(ctx context.Context) {
	every, delay := a.d.SecurityEvery, a.d.SecurityDelay
	if every < 0 {
		return
	}
	if every == 0 {
		every = 24 * time.Hour
	}
	if delay <= 0 {
		delay = 2 * time.Minute
	}
	next := time.Now().Add(delay)
	if v, err := a.d.Store.GetSetting(ctx, securityLastRunKey); err == nil {
		if last, err := time.Parse(time.RFC3339, v); err == nil && last.Add(every).After(next) {
			next = last.Add(every)
		}
	}
	sctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	a.sec.mu.Lock()
	a.sec.nextRun, a.sec.stop, a.sec.done = next, cancel, done
	a.sec.mu.Unlock()
	go func() {
		defer close(done)
		for {
			a.sec.mu.Lock()
			wait := time.Until(a.sec.nextRun)
			a.sec.mu.Unlock()
			tm := time.NewTimer(max(wait, 0))
			select {
			case <-sctx.Done():
				tm.Stop()
				return
			case <-tm.C:
			}
			list, err := a.d.Store.ListDevices(sctx)
			if err != nil {
				a.log.Warn("security: daily check cannot list devices", "err", rpc.Redact(err.Error()))
			} else if len(list) > 0 {
				a.log.Info("security: daily check", "devices", len(list))
				a.auditDevices(sctx, list, true, true)
			}
			a.sec.mu.Lock()
			a.sec.nextRun = time.Now().Add(every)
			a.sec.mu.Unlock()
		}
	}()
}

func (a *App) stopSecurity() {
	a.sec.mu.Lock()
	stop, done := a.sec.stop, a.sec.done
	a.sec.stop = nil
	a.sec.mu.Unlock()
	if stop != nil {
		stop()
		<-done
	}
}
