package app

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/rtsp"
	"github.com/vnvr-app/vnvr-desktop/core/internal/link"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notices"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
	"github.com/vnvr-app/vnvr-desktop/core/internal/outage"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

const (
	// knockTimeout bounds opening one port of a device.
	knockTimeout = 3 * time.Second
	// refusedPause is how long a login the device refused is not used again
	// by the watch: a few wrong ones in a row lock the account.
	refusedPause = time.Hour
	// deafAfter: a device whose ports open but that leaves this many
	// questions in a row unanswered hangs.
	deafAfter = 3
)

// watcher looks at devices for the outage monitor.
type watcher struct {
	a  *App
	mu sync.Mutex
	// refused logins: device id -> the login and until when it rests.
	refused map[string]refusedLogin
	deaf    map[string]int // unanswered questions in a row
}

type refusedLogin struct {
	creds model.Credentials
	until time.Time
}

// StartOutages begins watching devices, cameras and recording. The result
// stops it and waits.
func (a *App) StartOutages(ctx context.Context, machine string) func() {
	st, ok := a.d.Store.(outage.Store)
	if !ok {
		return func() {}
	}
	w := &watcher{a: a, refused: map[string]refusedLogin{}, deaf: map[string]int{}}
	o := outage.Options{Store: st, Probe: w.look, Send: a.sendOutage, Notice: a.noticeOutage, Machine: machine, Logger: a.log,
		Changed: func() { a.notify(rpc.NotifyOutagesChanged, nil) }}
	if a.rec != nil {
		o.Recording = a.recordingTrouble
	}
	if b := a.backup.Load(); b != nil && b.Restored != nil {
		o.Restored = true
	}
	m := outage.New(o)
	a.outages.Store(m)
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); m.Run(ctx) }()
	return func() { cancel(); <-done }
}

// look asks whether d answers. Opening a port needs no login and leaves no
// trace on the device; only the question about a recorder's cameras signs in,
// and never again with a login that was refused.
func (w *watcher) look(ctx context.Context, d model.Device, states bool) outage.Result {
	a := w.a
	if d.Info.Vendor.Attached() || a.following(d.ID) {
		return outage.Result{Skip: true}
	}
	creds, err := a.creds(d.ID)
	if err != nil {
		return outage.Result{Skip: true}
	}
	t := a.target(&d, creds)
	linked := d.Link != model.LinkDirect
	web := true
	if !linked {
		var up bool
		if a.d.Knock != nil {
			up = a.d.Knock(ctx, &d, t)
		} else {
			up, web = knock(ctx, &d, t)
		}
		if !up {
			return outage.Result{}
		}
	}
	drv, _ := a.d.Drivers.Get(d.Info.Vendor)
	sr, ok := drv.(drivers.StateReader)
	if !ok || !states || d.Info.NoAPI || a.awaitsPassword(ctx, d.ID, creds) {
		return outage.Result{Up: true, Skip: linked}
	}
	if !web {
		// Its web page is off, so its cameras cannot be asked about; it still
		// gives video.
		w.mu.Lock()
		delete(w.deaf, d.ID)
		w.mu.Unlock()
		return outage.Result{Up: true}
	}
	w.mu.Lock()
	r, bad := w.refused[d.ID]
	w.mu.Unlock()
	if bad && r.creds == creds && time.Now().Before(r.until) {
		// A linked device can only be asked with its login.
		return outage.Result{Up: true, Refused: true, Skip: linked}
	}
	qctx, cancel := context.WithTimeout(ctx, a.probeTimeout(&d))
	defer cancel()
	got, err := sr.ChannelStates(qctx, t)
	if linked && errors.Is(err, drivers.ErrUnreachable) {
		if p, ok := a.d.Links.Get(d.Link); ok {
			if r, ok := p.(link.Refuser); ok {
				if refused := r.Refused(d.CloudSerial, creds); refused != nil {
					err = refused
				}
			}
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.refused, d.ID)
	if !errors.Is(err, drivers.ErrUnreachable) && !errors.Is(err, context.DeadlineExceeded) {
		delete(w.deaf, d.ID)
	}
	switch {
	case err == nil:
		return outage.Result{Up: true, States: &got}
	case errors.Is(err, drivers.ErrAuth), errors.Is(err, drivers.ErrLocked):
		w.refused[d.ID] = refusedLogin{creds, time.Now().Add(refusedPause)}
		a.log.Warn("outages: the device refused the login; its cameras are not watched for a while", "device", d.ID)
		return outage.Result{Up: true, Refused: true}
	case errors.Is(err, drivers.ErrUnreachable), errors.Is(err, context.DeadlineExceeded):
		w.deaf[d.ID]++
		return outage.Result{Up: !linked && w.deaf[d.ID] < deafAfter}
	}
	return outage.Result{Up: true}
}

// knock reports whether one of d's ports opens, and whether it is the first,
// where the driver asks. The others are tried only when that one does not: a
// device whose web page is off still gives video.
func knock(ctx context.Context, d *model.Device, t drivers.Target) (up, first bool) {
	host, ports := t.Host, []int{t.Port}
	if t.Port == 0 {
		ports[0] = 80
	}
	switch d.Info.Vendor {
	case model.VendorRTSP:
		u, err := rtsp.Parse(d.RTSPURL)
		if err != nil {
			return false, false
		}
		port, _ := strconv.Atoi(u.Port())
		if port == 0 {
			port = rtsp.DefaultPort
		}
		host, ports = u.Hostname(), []int{port}
	case model.VendorHikvision:
		ports = append(ports, 554, 8000)
	case model.VendorDahua:
		ports = append(ports, 554, 37777)
	default:
		ports = append(ports, 554)
	}
	for i, p := range ports {
		nd := net.Dialer{Timeout: knockTimeout}
		c, err := nd.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(p)))
		if err == nil {
			_ = c.Close()
			return true, i == 0
		}
	}
	return false, false
}

// recordingTrouble reports what keeps this computer from recording.
func (a *App) recordingTrouble(ctx context.Context) outage.Recording {
	c, err := a.rec.GetConfig(ctx)
	if err != nil {
		return outage.Recording{Unknown: true}
	}
	if !c.Enabled {
		return outage.Recording{Off: true}
	}
	disk, err := a.rec.Disk(ctx)
	devs, derr := a.d.Store.ListDevices(ctx)
	if err != nil || derr != nil {
		return outage.Recording{Unknown: true}
	}
	out := outage.Recording{Folder: c.Dir, Full: disk.Paused, Away: disk.Offline}
	for _, d := range devs {
		for _, ch := range d.Channels {
			ref := outage.Ref{DeviceID: d.ID, Channel: ch.Index}
			switch a.rec.Status(d.ID, ch.Index).State {
			case "recording", "waiting":
			case "retrying", "starting":
				out.Stopped = append(out.Stopped, ref)
			case "off":
				// Also until the recorder has read its settings.
				if cs, err := a.rec.GetChannel(ctx, d.ID, ch.Index); err == nil && !cs.Enabled {
					out.NotWanted = append(out.NotWanted, ref)
					continue
				}
				fallthrough
			default: // outside its hours, or the disk is full
				out.Idle = append(out.Idle, ref)
			}
		}
	}
	return out
}

func (a *App) sendOutage(ctx context.Context, to []outage.Target, b outage.Batch) error {
	chats := make([]notify.Target, len(to))
	for i, x := range to {
		chats[i] = notify.Target(x)
	}
	p := &notify.WebhookOutage{State: b.Tell, Items: []notify.WebhookOutageItem{}}
	for _, o := range b.Items {
		x := notify.WebhookOutageItem{Kind: o.Kind, DeviceID: o.DeviceID, DeviceName: o.Device, Channel: o.Channel, Camera: o.Camera, Start: o.Start.UTC()}
		if !o.End.IsZero() {
			end := o.End.UTC()
			x.End = &end
		}
		p.Items = append(p.Items, x)
	}
	return a.alerts.Broadcast(ctx, chats, outage.Text(a.alerts.Language(ctx), b), notify.WebhookPayload{Type: "vnvr.outage", Outage: p})
}

// noticeOutage puts b in the notification centre. The recording folder has
// its own notices there.
func (a *App) noticeOutage(b outage.Batch) {
	raise := a.raise.Load()
	items := []store.Outage{}
	for _, o := range b.Items {
		if o.Kind != outage.KindDiskFull && o.Kind != outage.KindDiskAway {
			items = append(items, o)
		}
	}
	if raise == nil || len(items) == 0 {
		return
	}
	first := items[0]
	p := map[string]string{"what": first.Kind, "name": first.Device, "camera": first.Camera, "count": strconv.Itoa(len(items))}
	for _, o := range items {
		if o.Kind != first.Kind {
			p["what"] = "mixed"
		}
	}
	if b.All {
		p["all"] = "1"
	}
	n := store.Notice{Level: rpc.LevelWarn, Link: "events/outages", Params: p}
	switch b.Tell {
	case outage.TellLost:
		n.Kind, n.Level = notices.KindOutageLost, rpc.LevelError
	case outage.TellBack:
		n.Kind, n.Level = notices.KindOutageBack, rpc.LevelOK
		p["for"] = strconv.Itoa(int(first.End.Sub(first.Start) / time.Second))
	case outage.TellUnstable:
		n.Kind = notices.KindOutageUnstable
	case outage.TellSteady:
		n.Kind, n.Level = notices.KindOutageSteady, rpc.LevelOK
	}
	(*raise)(n)
}

func (a *App) registerOutages(s *rpc.Server) {
	s.Handle(rpc.MethodOutagesGet, a.outagesGet)
	s.Handle(rpc.MethodOutagesHistory, a.outagesHistory)
	s.Handle(rpc.MethodOutagesConfigSet, a.outagesConfigSet)
}

var errNoOutages = rpc.NewError(rpc.CodeUnsupported, "Watching for lost connections is not available")

func (a *App) outagesResult(ctx context.Context, m *outage.Monitor) (any, error) {
	st, err := m.Status(ctx)
	if err != nil {
		return nil, err
	}
	return rpc.OutagesResult{Config: m.Config(ctx), Status: st}, nil
}

func (a *App) outagesGet(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
	m := a.outages.Load()
	if m == nil {
		return nil, errNoOutages
	}
	return a.outagesResult(ctx, m)
}

func (a *App) outagesHistory(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	m := a.outages.Load()
	if m == nil {
		return nil, errNoOutages
	}
	var p rpc.OutagesHistoryParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.Limit == 0 {
		p.Limit = 50
	}
	if p.Before < 0 || p.Limit < 0 || p.Limit > 200 {
		return nil, invalid("Invalid parameters")
	}
	items, err := m.History(ctx, p.Before, p.Limit+1)
	if err != nil {
		return nil, err
	}
	more := len(items) > p.Limit
	if more {
		items = items[:p.Limit]
	}
	return rpc.OutagesHistoryResult{Items: items, More: more}, nil
}

func (a *App) outagesConfigSet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	m := a.outages.Load()
	if m == nil {
		return nil, errNoOutages
	}
	c := outage.Default()
	if err := rpc.DecodeParams(raw, &c); err != nil {
		return nil, err
	}
	if err := m.SetConfig(ctx, c); err != nil {
		if errors.Is(err, outage.ErrInvalid) {
			return nil, invalid("Invalid parameters")
		}
		return nil, err
	}
	return a.outagesResult(ctx, m)
}
