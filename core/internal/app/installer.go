package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// Installer mode (docs/guide/installer.md): someone installs
// VNVR and the recorders for a customer, then hands the Hub over. The mode
// adds bulk add with one shared login, a per-site checklist and the
// handover (package hub). The shared login is kept in memory only and is
// wiped when the mode ends.

const (
	MethodInstallerStatus     = "installer.status"
	MethodInstallerSet        = "installer.set"
	MethodInstallerCreds      = "installer.credentials.set"
	MethodInstallerBulkAdd    = "installer.bulkAdd"
	MethodInstallerBulkStatus = "installer.bulk.status"
	MethodInstallerChecklist  = "installer.checklist"
	// NotifyInstaller carries InstallerStatus when it changes.
	NotifyInstaller = "installer.changed"
	// NotifyInstallerBulk carries a BulkJob while it runs.
	NotifyInstallerBulk = "installer.bulk"

	keyInstallerMode     = "installer.mode"
	keyInstallerName     = "installer.name"
	keyInstallerHandover = "installer.handover"

	maxBulk        = 256
	bulkWorkers    = 4
	maxCheckDevice = 64
)

// InstallerStatus is the mode as the UI shows it.
type InstallerStatus struct {
	Enabled bool `json:"enabled"`
	// Name is the installer's name or company, shown to the customer.
	Name string `json:"name,omitempty"`
	// SharedUsername is the shared login's user; the password never leaves.
	SharedUsername    string           `json:"sharedUsername,omitempty"`
	HasSharedPassword bool             `json:"hasSharedPassword"`
	HandedOver        *InstallerHanded `json:"handedOver,omitempty"`
	Bulk              *BulkJob         `json:"bulk,omitempty"`
}

// InstallerHanded is the last handover of this computer.
type InstallerHanded struct {
	At    time.Time `json:"at"`
	Owner string    `json:"owner"`
}

// InstallerSetParams turns the mode on or off and names the installer.
type InstallerSetParams struct {
	Enabled bool    `json:"enabled"`
	Name    *string `json:"name,omitempty"`
}

// InstallerCredsParams sets the shared login (an empty password clears it).
type InstallerCredsParams struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// BulkItem is one found device to add.
type BulkItem struct {
	Host   string       `json:"host"`
	Port   int          `json:"port,omitempty"`
	Vendor model.Vendor `json:"vendor,omitempty"`
	Name   string       `json:"name,omitempty"`
	Link   model.Link   `json:"link,omitempty"`
	Serial string       `json:"serial,omitempty"`
}

// BulkAddParams adds many devices with one login. Username and Password
// default to the shared login. NamePattern may use {n} (number from
// StartNumber), {nn} (two digits) and {host}; empty keeps each item's
// name or the device's own.
type BulkAddParams struct {
	Devices     []BulkItem `json:"devices"`
	NamePattern string     `json:"namePattern,omitempty"`
	StartNumber int        `json:"startNumber,omitempty"`
	Username    *string    `json:"username,omitempty"`
	Password    *string    `json:"password,omitempty"`
}

// BulkResult is the outcome for one item. State: "pending", "adding",
// "added", "exists" (already added), "failed" or "canceled".
type BulkResult struct {
	Host     string `json:"host"`
	Port     int    `json:"port,omitempty"`
	Name     string `json:"name,omitempty"`
	State    string `json:"state"`
	DeviceID string `json:"deviceId,omitempty"`
	Code     int    `json:"code,omitempty"`
	Error    string `json:"error,omitempty"`
}

// BulkJob is a bulk add in progress or finished.
type BulkJob struct {
	ID      string       `json:"id"`
	Running bool         `json:"running"`
	Total   int          `json:"total"`
	Done    int          `json:"done"`
	Added   int          `json:"added"`
	Failed  int          `json:"failed"`
	Results []BulkResult `json:"results"`
}

type installerState struct {
	mu     sync.Mutex
	user   string
	pass   []byte // wiped on leave
	job    *BulkJob
	cancel context.CancelFunc
}

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

func (a *App) registerInstaller(s *rpc.Server) {
	s.Handle(MethodInstallerStatus, func(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
		return a.installerStatus(ctx), nil
	})
	s.Handle(MethodInstallerSet, a.installerSet)
	s.Handle(MethodInstallerCreds, a.installerCreds)
	s.Handle(MethodInstallerBulkAdd, a.installerBulkAdd)
	s.Handle(MethodInstallerBulkStatus, func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		a.inst.mu.Lock()
		defer a.inst.mu.Unlock()
		if a.inst.job == nil {
			return nil, rpc.NewError(rpc.CodeNotFound, "No bulk add")
		}
		return copyJob(a.inst.job), nil
	})
	s.Handle(MethodInstallerChecklist, a.installerChecklist)
}

// InstallerMode reports whether installer mode is on (package hub tags
// clients paired meanwhile).
func (a *App) InstallerMode() bool {
	v, err := a.d.Store.GetSetting(context.Background(), keyInstallerMode)
	return err == nil && v == "1"
}

func (a *App) installerStatus(ctx context.Context) InstallerStatus {
	st := InstallerStatus{Enabled: a.InstallerMode()}
	if v, err := a.d.Store.GetSetting(ctx, keyInstallerName); err == nil {
		st.Name = v
	}
	if v, err := a.d.Store.GetSetting(ctx, keyInstallerHandover); err == nil && v != "" {
		var h InstallerHanded
		if json.Unmarshal([]byte(v), &h) == nil {
			st.HandedOver = &h
		}
	}
	a.inst.mu.Lock()
	st.SharedUsername, st.HasSharedPassword = a.inst.user, len(a.inst.pass) > 0
	if a.inst.job != nil {
		j := copyJob(a.inst.job)
		st.Bulk = &j
	}
	a.inst.mu.Unlock()
	return st
}

func (a *App) installerChanged() {
	a.notify(NotifyInstaller, a.installerStatus(context.Background()))
}

// leaveInstaller wipes the shared login and stops a running bulk add.
func (a *App) leaveInstaller() {
	a.inst.mu.Lock()
	wipe(a.inst.pass)
	a.inst.pass, a.inst.user = nil, ""
	if a.inst.cancel != nil {
		a.inst.cancel()
	}
	a.inst.mu.Unlock()
}

func (a *App) installerSet(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p InstallerSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.Name != nil {
		n := strings.TrimSpace(*p.Name)
		if len(n) > 64 {
			return nil, invalid("Invalid name")
		}
		if err := a.d.Store.SetSetting(ctx, keyInstallerName, n); err != nil {
			return nil, err
		}
	}
	was := a.InstallerMode()
	v := ""
	if p.Enabled {
		v = "1"
	}
	if err := a.d.Store.SetSetting(ctx, keyInstallerMode, v); err != nil {
		return nil, err
	}
	if !p.Enabled {
		a.leaveInstaller()
	}
	if was != p.Enabled {
		a.audit(ctx, x, "installer.mode", "", map[string]any{"enabled": p.Enabled})
		a.log.Info("installer mode", "on", p.Enabled)
	}
	a.installerChanged()
	return a.installerStatus(ctx), nil
}

// HandedOver ends installer mode after a handover (called by package hub).
func (a *App) HandedOver(owner string) {
	ctx := context.Background()
	b, _ := json.Marshal(InstallerHanded{At: time.Now().UTC(), Owner: owner})
	_ = a.d.Store.SetSetting(ctx, keyInstallerHandover, string(b))
	_ = a.d.Store.SetSetting(ctx, keyInstallerMode, "")
	a.leaveInstaller()
	a.installerChanged()
}

func (a *App) installerCreds(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p InstallerCredsParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if !a.InstallerMode() {
		return nil, invalid("Installer mode is off")
	}
	if len(p.Username) > 128 || len(p.Password) > 256 {
		return nil, invalid("Invalid parameters")
	}
	a.inst.mu.Lock()
	wipe(a.inst.pass)
	a.inst.user, a.inst.pass = p.Username, nil
	if p.Password != "" {
		a.inst.pass = []byte(p.Password)
	} else {
		a.inst.user = ""
	}
	a.inst.mu.Unlock()
	a.installerChanged()
	return a.installerStatus(ctx), nil
}

func copyJob(j *BulkJob) BulkJob {
	c := *j
	c.Results = append([]BulkResult(nil), j.Results...)
	return c
}

// expandName fills a naming pattern for the i-th device (0-based).
func expandName(pattern string, start, i int, host string) string {
	if pattern == "" {
		return ""
	}
	n := start + i
	r := strings.NewReplacer("{nn}", fmt.Sprintf("%02d", n), "{n}", strconv.Itoa(n), "{host}", host)
	out := strings.TrimSpace(r.Replace(pattern))
	if len([]rune(out)) > 100 {
		out = string([]rune(out)[:100])
	}
	return out
}

func newJobID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (a *App) installerBulkAdd(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p BulkAddParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if !a.InstallerMode() {
		return nil, invalid("Installer mode is off")
	}
	if len(p.Devices) == 0 || len(p.Devices) > maxBulk || len(p.NamePattern) > 100 || p.StartNumber < 0 {
		return nil, invalid("Invalid parameters")
	}
	if p.StartNumber == 0 {
		p.StartNumber = 1
	}
	a.inst.mu.Lock()
	if a.inst.job != nil && a.inst.job.Running {
		a.inst.mu.Unlock()
		return nil, invalid("A bulk add is running")
	}
	user, pass := a.inst.user, string(a.inst.pass)
	if p.Username != nil {
		user = *p.Username
	}
	if p.Password != nil {
		pass = *p.Password
	} else if pass != "" {
		// The shared password would be sent to every host named.
		if err := x.Confirm(MethodInstallerBulkAdd); err != nil {
			a.inst.mu.Unlock()
			return nil, err
		}
	}
	job := &BulkJob{ID: newJobID(), Running: true, Total: len(p.Devices)}
	for i, d := range p.Devices {
		name := d.Name
		if n := expandName(p.NamePattern, p.StartNumber, i, d.Host); n != "" {
			name = n
		}
		job.Results = append(job.Results, BulkResult{Host: d.Host, Port: d.Port, Name: name, State: "pending"})
	}
	jctx, cancel := context.WithCancel(context.Background())
	a.inst.job, a.inst.cancel = job, cancel
	// Copied before runBulk starts: from then on the job changes under
	// a.inst.mu.
	snap := copyJob(job)
	a.inst.mu.Unlock()

	// The wrapped handler (audit log) adds each device as this session.
	add := a.srv.Handler(rpc.MethodDevicesAdd)
	if add == nil {
		add = a.devicesAdd
	}
	go a.runBulk(jctx, cancel, x, add, job, p.Devices, user, pass)
	a.notify(NotifyInstallerBulk, snap)
	return snap, nil
}

func (a *App) runBulk(ctx context.Context, cancel context.CancelFunc, x *rpc.Session, add rpc.Handler, job *BulkJob, items []BulkItem, user, pass string) {
	defer cancel()
	idx := make(chan int)
	var wg sync.WaitGroup
	set := func(i int, f func(r *BulkResult)) {
		a.inst.mu.Lock()
		r := &job.Results[i]
		was := r.State
		f(r)
		if was != r.State && (r.State == "added" || r.State == "exists" || r.State == "failed" || r.State == "canceled") {
			job.Done++
			switch r.State {
			case "added", "exists":
				job.Added++
			default:
				job.Failed++
			}
		}
		c := copyJob(job)
		a.inst.mu.Unlock()
		a.notify(NotifyInstallerBulk, c)
	}
	for w := 0; w < bulkWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range idx {
				it := items[i]
				if ctx.Err() != nil {
					set(i, func(r *BulkResult) { r.State = "canceled" })
					continue
				}
				set(i, func(r *BulkResult) { r.State = "adding" })
				a.inst.mu.Lock()
				name := job.Results[i].Name
				a.inst.mu.Unlock()
				params, _ := json.Marshal(rpc.DevicesAddParams{Host: it.Host, Port: it.Port, Vendor: it.Vendor, Username: user,
					Password: pass, Name: name, Link: it.Link, Serial: it.Serial, Source: "bulk"})
				res, err := add(ctx, x, params)
				set(i, func(r *BulkResult) {
					if err != nil {
						var re *rpc.Error
						if errors.As(err, &re) && re == errDuplicate {
							r.State = "exists"
							return
						}
						r.State = "failed"
						if errors.As(err, &re) {
							r.Code, r.Error = re.Code, re.Message
						} else if ctx.Err() != nil {
							r.State = "canceled"
						} else {
							r.Error = "Internal error"
						}
						return
					}
					if dr, ok := res.(rpc.DeviceResult); ok {
						r.State, r.DeviceID, r.Name = "added", dr.Device.ID, dr.Device.Name
					} else {
						r.State = "added"
					}
				})
			}
		}()
	}
	for i := range items {
		idx <- i
	}
	close(idx)
	wg.Wait()
	a.inst.mu.Lock()
	job.Running = false
	c := copyJob(job)
	a.inst.mu.Unlock()
	a.notify(NotifyInstallerBulk, c)
	a.log.Info("bulk add finished", "added", c.Added, "failed", c.Failed)
}

// ---- checklist ----

// Checklist is the state of one site (this computer and its devices).
type Checklist struct {
	At      time.Time         `json:"at"`
	Devices []ChecklistDevice `json:"devices"`
	// RecordingOnComputer is true when recording on this computer is on.
	RecordingOnComputer bool          `json:"recordingOnComputer"`
	Hub                 ChecklistHub  `json:"hub"`
	Security            *SecurityLink `json:"security,omitempty"` // set when a security check exists
}

// securityMethods are the security health check's report methods, newest name first.
var securityMethods = []string{"security.report", "security.audit", "security.check"}

// SecurityLink says the security check can run on this core.
type SecurityLink struct {
	Method string `json:"method"`
}

// ChecklistHub is remote access readiness.
type ChecklistHub struct {
	Role       string `json:"role"`
	RelayState string `json:"relayState,omitempty"`
	Owners     int    `json:"owners"`
	Installer  int    `json:"installer"` // clients paired in installer mode
	Ready      bool   `json:"ready"`     // a Hub, relay online (or LAN only)
}

// ChecklistDevice is one recorder or camera.
type ChecklistDevice struct {
	DeviceID       string   `json:"deviceId"`
	Name           string   `json:"name"`
	Host           string   `json:"host,omitempty"`
	Reachable      bool     `json:"reachable"`
	Code           int      `json:"code,omitempty"`
	Error          string   `json:"error,omitempty"`
	ChannelsTotal  int      `json:"channelsTotal"`
	ChannelsOnline int      `json:"channelsOnline"`
	Offline        []string `json:"offline,omitempty"`
	// RecordingOnComputer counts channels this computer records now;
	// RecordingEnabled those with recording turned on here.
	RecordingEnabled    int `json:"recordingEnabled"`
	RecordingOnComputer int `json:"recordingOnComputer"`
	// DeviceFootage counts channels with footage on the recorder in the
	// last hour, out of DeviceChecked (0 when the device cannot be searched).
	DeviceFootage int               `json:"deviceFootage"`
	DeviceChecked int               `json:"deviceChecked"`
	Time          *DeviceTimeResult `json:"time,omitempty"`
}

func (a *App) installerChecklist(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
	devs, err := a.d.Store.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	if len(devs) > maxCheckDevice {
		devs = devs[:maxCheckDevice]
	}
	cl := Checklist{At: time.Now(), Devices: make([]ChecklistDevice, len(devs))}
	if a.rec != nil {
		if c, err := a.rec.GetConfig(ctx); err == nil {
			cl.RecordingOnComputer = c.Enabled
		}
	}
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i := range devs {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer func() { <-sem; wg.Done() }()
			cl.Devices[i] = a.checkDevice(ctx, &devs[i])
		}(i)
	}
	wg.Wait()
	cl.Hub = a.checkHub(ctx)
	if a.srv != nil {
		// The security health check is another workstream; link to it when present.
		for _, m := range securityMethods {
			if a.srv.Handler(m) != nil {
				cl.Security = &SecurityLink{Method: m}
				break
			}
		}
	}
	return cl, nil
}

func (a *App) checkDevice(ctx context.Context, d *model.Device) ChecklistDevice {
	out := ChecklistDevice{DeviceID: d.ID, Name: d.Name, Host: d.Host}
	_, drv, t, err := a.loadDevice(ctx, d.ID)
	if err != nil {
		return failed(out, err)
	}
	cctx, cancel := context.WithTimeout(ctx, a.d.ProbeTimeout)
	chans, err := drv.Channels(cctx, t)
	cancel()
	if errors.Is(err, drivers.ErrUnsupported) {
		chans, err = d.Channels, nil
	}
	if err != nil {
		return failed(out, mapErr(err))
	}
	out.Reachable = true
	out.ChannelsTotal = len(chans)
	var online []int
	for _, c := range chans {
		if c.Online {
			out.ChannelsOnline++
			online = append(online, c.Index)
		} else {
			n := c.Name
			if n == "" {
				n = "#" + strconv.Itoa(c.Index)
			}
			out.Offline = append(out.Offline, n)
		}
		if a.rec != nil {
			if cs, err := a.rec.GetChannel(ctx, d.ID, c.Index); err == nil && cs.Enabled {
				out.RecordingEnabled++
				if a.rec.Status(d.ID, c.Index).State == "recording" {
					out.RecordingOnComputer++
				}
			}
		}
	}
	if pb, ok := drv.(drivers.Playback); ok {
		now := time.Now()
		for _, ch := range online {
			if out.DeviceChecked >= 32 {
				break
			}
			rctx, cancel := context.WithTimeout(ctx, a.d.ProbeTimeout)
			recs, err := pb.Recordings(rctx, t, ch, now.Add(-time.Hour), now)
			cancel()
			if err != nil {
				continue
			}
			out.DeviceChecked++
			if len(recs) > 0 {
				out.DeviceFootage++
			}
		}
	}
	if tr, err := a.deviceTime(ctx, d.ID); err == nil {
		out.Time = &tr
	}
	return out
}

func failed(out ChecklistDevice, err error) ChecklistDevice {
	var re *rpc.Error
	if errors.As(err, &re) {
		out.Code, out.Error = re.Code, re.Message
	} else {
		out.Error = "Internal error"
	}
	return out
}

func (a *App) checkHub(ctx context.Context) ChecklistHub {
	var h ChecklistHub
	call := func(method string, out any) bool {
		if a.srv == nil {
			return false
		}
		f := a.srv.Handler(method)
		if f == nil {
			return false
		}
		res, err := f(ctx, nil, json.RawMessage(`{}`))
		if err != nil {
			return false
		}
		b, _ := json.Marshal(res)
		return json.Unmarshal(b, out) == nil
	}
	var st rpc.HubStatus
	if !call(rpc.MethodHubStatus, &st) {
		return h
	}
	h.Role, h.RelayState = st.Role, st.RelayState
	var cl rpc.HubClientsResult
	if call(rpc.MethodHubClientsList, &cl) {
		for _, c := range cl.Clients {
			if c.Role == "owner" {
				h.Owners++
			}
			if c.Access == store.AccessInstaller {
				h.Installer++
			}
		}
	}
	h.Ready = st.Role == rpc.RoleHub && (st.Relay.Mode == rpc.RelayLAN || st.RelayState == "online")
	return h
}
