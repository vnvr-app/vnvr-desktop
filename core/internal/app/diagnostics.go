package app

// The camera report (diag.report) and debug mode (diag.debug.*).
//
// A report is what a technician copies and sends to the VNVR team so that a
// model can be made to work. It is built from the fields named here and
// nothing else, and passes a diag.Scrubber before it leaves the core. Never in
// it: passwords, user names, serial numbers (only a hash), addresses, host
// names, full MAC addresses, device or channel names, nonces and realms.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/diag"
	"github.com/vnvr-app/vnvr-desktop/core/internal/discovery"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/rtsp"
	"github.com/vnvr-app/vnvr-desktop/core/internal/link"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

const (
	maxOps     = 20 // failed operations kept per device
	maxReports = 8  // built reports kept, to add notes to without asking the device again
	debugFor   = 24 * time.Hour
	debugKey   = "debug.until"
)

var errNoReport = rpc.NewError(rpc.CodeNotFound, "There is no report. Try the action again, then copy the report.")

// attempt is one devices.add.
type attempt struct {
	id      string
	at      time.Time
	trace   *diag.Trace
	how     string
	chosen  model.Vendor
	link    model.Link
	address string // kind of address, never the address
	port    int
	rtsp    string // stream address pattern
	rtspP   int
	user    string // "default" | "other" | "none"
	steps   []string
	device  []string
	result  string
	scrub   diag.Scrubber
}

type opRecord struct {
	at     time.Time
	method string
	result string
	ms     int64
	tries  []diag.Try
}

type builtReport struct {
	id, body string
	scrub    diag.Scrubber
}

type diagState struct {
	mu      sync.Mutex
	failed  *attempt
	added   map[string]*attempt   // by device id
	ops     map[string][]opRecord // by device id
	reports []builtReport

	debugMu    sync.Mutex
	debugUntil time.Time
}

// defaultUsers are the factory user names of common devices: a report says
// only whether the name is one of them.
var defaultUsers = []string{"admin", "root", "administrator", "888888", "666666"}

func userKind(name string) string {
	switch {
	case name == "":
		return "none"
	case slices.Contains(defaultUsers, strings.ToLower(name)):
		return "default"
	}
	return "other"
}

func hideLogin(s *diag.Scrubber, c model.Credentials) {
	s.Hide(c.Password, "[password]")
	s.Hide(c.VideoKey, "[password]")
	if userKind(c.Username) == "other" {
		s.Hide(c.Username, "[user]")
	}
}

var generatedName = regexp.MustCompile(`^(Channel|Camera) \d+$`)

// hideDevice tells s everything private the app knows about d.
func (a *App) hideDevice(ctx context.Context, s *diag.Scrubber, d *model.Device) {
	public := []string{d.Info.Model, d.Info.Firmware}
	name := func(n string) {
		if !slices.Contains(public, n) && !generatedName.MatchString(n) {
			s.Hide(n, "[name]")
		}
	}
	s.Hide(d.Host, "[host]")
	for _, serial := range []string{d.Info.Serial, d.CloudSerial} {
		if serial != "" {
			s.Hide(serial, diag.SerialHash(serial))
			s.Hide(maskSerial(serial), "[serial]")
		}
	}
	name(d.Name)
	for _, c := range d.Channels {
		name(c.Name)
	}
	for _, g := range a.listGroups(ctx, []model.Device{*d}) {
		if g.ID == d.GroupID || len(g.Channels) > 0 {
			name(g.Name)
		}
	}
}

// beginAttempt starts the record of one devices.add and drops the report of
// the last failed one.
func (a *App) beginAttempt(p *rpc.DevicesAddParams, d *model.Device, creds model.Credentials) *attempt {
	at := &attempt{id: reportID(), at: time.Now(), trace: &diag.Trace{}, chosen: p.Vendor, link: d.Link, user: userKind(creds.Username), how: "not said"}
	if slices.Contains([]string{"scan", "manual", "qr", "bulk"}, p.Source) {
		at.how = p.Source
	}
	hideLogin(&at.scrub, creds)
	at.scrub.Hide(d.Name, "[name]")
	if d.Link == model.LinkDirect {
		at.address, at.port = diag.AddressType(d.Host), d.Port
		at.scrub.Hide(d.Host, "[host]")
		if d.RTSPURL != "" {
			at.rtsp = diag.PathPattern(d.RTSPURL)
			at.rtspP = d.Port
			at.port = 0
		}
	} else {
		at.scrub.Hide(d.CloudSerial, diag.SerialHash(d.CloudSerial))
		at.scrub.Hide(maskSerial(d.CloudSerial), "[serial]")
	}
	a.diag.mu.Lock()
	a.diag.failed = nil
	a.diag.mu.Unlock()
	return at
}

// linkSteps adds the P2P handshake steps of this attempt.
func (a *App) linkSteps(at *attempt, serial string) {
	if p, ok := a.d.Links.Get(at.link); ok {
		if t, ok := p.(link.Tracer); ok {
			at.steps = t.Steps(serial, at.at)
		}
	}
}

// endAttempt keeps the attempt for diag.report. err is what devices.add
// answered and cause the failure underneath it.
func (a *App) endAttempt(ctx context.Context, at *attempt, d *model.Device, err, cause error) {
	if at.steps == nil && d.Link != model.LinkDirect {
		a.linkSteps(at, d.CloudSerial)
	}
	a.hideDevice(ctx, &at.scrub, d)
	at.device = deviceLines(d, at.trace)
	at.result = "added"
	if err != nil {
		at.result = outcome(err, cause)
	}
	a.diag.mu.Lock()
	defer a.diag.mu.Unlock()
	if err != nil {
		a.diag.failed = at
		return
	}
	if a.diag.added == nil {
		a.diag.added = map[string]*attempt{}
	}
	a.diag.added[d.ID] = at
}

// outcome words a failure: the core's own answer (constant English) and the
// class of the cause. Other error texts are never used.
func outcome(err, cause error) string {
	out := "internal error"
	var re *rpc.Error
	if errors.As(err, &re) {
		out = fmt.Sprintf("%s (%d)", re.Message, re.Code)
	}
	if cause == nil {
		cause = err
	}
	switch {
	case errors.Is(cause, link.ErrNotFound):
		return out + " [P2P: unknown or offline]"
	case errors.Is(cause, link.ErrLogin):
		return out + " [P2P: no answer to the login]"
	case errors.Is(cause, link.ErrSignIn):
		return out + " [P2P: sign-in refused, not the password]"
	case errors.Is(cause, link.ErrRefused):
		return out + " [P2P: refused by the service]"
	case errors.Is(cause, link.ErrNoPath):
		return out + " [P2P: no path]"
	}
	if errors.As(cause, &re) {
		return out
	}
	return out + " [" + diag.Class(cause) + "]"
}

func deviceLines(d *model.Device, trace *diag.Trace) []string {
	var out []string
	add := func(k, v string) {
		if v != "" {
			out = append(out, k+": "+diag.Clean(v, 80))
		}
	}
	add("Driver", string(d.Info.Vendor))
	add("Model", d.Info.Model)
	add("Hardware", trace.Hardware())
	add("Firmware", d.Info.Firmware)
	if d.Info.Serial != "" {
		add("Serial", diag.SerialHash(d.Info.Serial))
	} else if d.CloudSerial != "" {
		add("Serial", diag.SerialHash(d.CloudSerial))
	}
	if d.Link == model.LinkDirect && d.Host != "" && diag.AddressType(d.Host) == "LAN" {
		if m := discovery.MACOf(d.Host); len(m) >= 8 {
			add("MAC prefix", strings.ToLower(strings.ReplaceAll(m[:8], "-", ":")))
		}
	}
	if d.Info.ChannelCount > 0 {
		add("Channels", strconv.Itoa(d.Info.ChannelCount))
	}
	// Video settings, each distinct one once.
	stream := func(s model.StreamInfo) string {
		codec := s.Codec
		if codec == "" {
			codec = "unknown codec"
		}
		if s.Width > 0 {
			codec += fmt.Sprintf(" %dx%d", s.Width, s.Height)
		}
		return codec
	}
	count := map[string]int{}
	var kinds []string
	for _, c := range d.Channels {
		k := "main " + stream(c.Main) + ", sub " + stream(c.Sub)
		if c.HasPTZ {
			k += ", PTZ"
		}
		if c.HasAudio {
			k += ", audio"
		}
		if !c.Online {
			k += ", offline"
		}
		if count[k] == 0 {
			kinds = append(kinds, k)
		}
		count[k]++
	}
	for _, k := range kinds[:min(len(kinds), 8)] {
		add("Video", fmt.Sprintf("%d× %s", count[k], k))
	}
	return out
}

func writeTries(b *strings.Builder, indent string, tries []diag.Try, dropped int) {
	for i, t := range tries {
		fmt.Fprintf(b, "%s%d. ", indent, i+1)
		if t.Driver != "" {
			fmt.Fprintf(b, "[%s] ", t.Driver)
		}
		fmt.Fprintf(b, "%s %s %s", strings.ToUpper(t.Proto), t.Method, t.Path)
		if t.Status != 0 {
			fmt.Fprintf(b, " → %d", t.Status)
		}
		fmt.Fprintf(b, " · %d ms", t.MS)
		part := func(k, v string) {
			if v != "" {
				fmt.Fprintf(b, " · %s: %s", k, v)
			}
		}
		part("error", t.Error)
		part("offered", strings.Join(t.Offered, ", "))
		part("sent", t.Sent)
		part("server", t.Server)
		part("codes", strings.Join(t.Codes, ", "))
		part("codec", t.Codec)
		b.WriteByte('\n')
		for _, l := range t.SDP {
			fmt.Fprintf(b, "%s     %s\n", indent, l)
		}
	}
	if dropped > 0 {
		fmt.Fprintf(b, "%s(%d more not kept)\n", indent, dropped)
	}
}

func writeAttempt(b *strings.Builder, at *attempt) {
	fmt.Fprintf(b, "\n[Adding the device] %s\n", at.at.UTC().Format(time.RFC3339))
	line := func(k, v string) {
		if v != "" {
			fmt.Fprintf(b, "%s: %s\n", k, v)
		}
	}
	line("How", at.how)
	chosen := string(at.chosen)
	if chosen == "" {
		chosen = "auto"
	}
	line("Type chosen", chosen)
	if at.link == model.LinkDirect {
		line("Connection", "network, "+at.address)
	} else {
		line("Connection", "vendor P2P ("+string(at.link)+")")
	}
	if at.port > 0 {
		line("HTTP port", strconv.Itoa(at.port))
	}
	if at.rtspP > 0 {
		line("RTSP port", strconv.Itoa(at.rtspP))
	}
	line("Stream address", at.rtsp)
	line("User name", at.user)
	line("Result", at.result)
	if tries, dropped := at.trace.Tries(); len(tries) > 0 {
		b.WriteString("Tries:\n")
		writeTries(b, "  ", tries, dropped)
	}
	if len(at.steps) > 0 {
		b.WriteString("P2P steps:\n")
		for _, s := range at.steps {
			fmt.Fprintf(b, "  %s\n", s)
		}
	}
}

var versionText = regexp.MustCompile(`^[0-9A-Za-z.+-]{1,32}$`)

func (a *App) reportHeader(b *strings.Builder, id, appVersion, kind string) {
	if !versionText.MatchString(appVersion) {
		appVersion = "unknown"
	}
	core := a.d.Version
	if !versionText.MatchString(core) {
		core = "unknown"
	}
	form := "desktop"
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		form = "mobile"
	}
	fmt.Fprintf(b, "VNVR camera report\nReport: %s\nMade: %s\nApp: %s · Core: %s · %s/%s · %s\nKind: %s\n",
		id, time.Now().UTC().Format(time.RFC3339), appVersion, core, runtime.GOOS, runtime.GOARCH, form, kind)
}

func reportID() string {
	id, err := newID()
	if err != nil {
		return "unknown"
	}
	return id
}

// ---- diag.report ----

func (a *App) diagReport(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.DiagReportParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if len(p.LabelModel) > 400 || len(p.Symptom) > 4000 {
		return nil, invalid("Invalid parameters")
	}
	var r builtReport
	switch {
	case p.ReportID != "":
		a.diag.mu.Lock()
		i := slices.IndexFunc(a.diag.reports, func(x builtReport) bool { return x.id == p.ReportID })
		if i >= 0 {
			r = a.diag.reports[i]
		}
		a.diag.mu.Unlock()
		if i < 0 {
			return nil, errNoReport
		}
	case p.DeviceID != "":
		var err error
		if r, err = a.deviceReport(ctx, p.DeviceID, p.AppVersion); err != nil {
			return nil, err
		}
		a.keepReport(r)
	default:
		a.diag.mu.Lock()
		at := a.diag.failed
		a.diag.mu.Unlock()
		if at == nil {
			return nil, errNoReport
		}
		var b strings.Builder
		a.reportHeader(&b, at.id, p.AppVersion, "adding a device failed")
		if len(at.device) > 0 {
			fmt.Fprintf(&b, "\n[Device]\n%s\n", strings.Join(at.device, "\n"))
		}
		writeAttempt(&b, at)
		r = builtReport{id: at.id, body: b.String(), scrub: at.scrub}
		a.keepReport(r)
	}

	text := r.body
	if m, s := diag.Clean(p.LabelModel, 100), strings.TrimSpace(p.Symptom); m != "" || s != "" {
		text += "\n[From the technician]\n"
		if m != "" {
			text += "Model on the label: " + m + "\n"
		}
		if s != "" {
			text += "What goes wrong: " + diag.Clean(strings.ReplaceAll(s, "\n", " / "), 1000) + "\n"
		}
	}
	return rpc.DiagReportResult{ReportID: r.id, Text: r.scrub.Scrub(text)}, nil
}

func (a *App) keepReport(r builtReport) {
	a.diag.mu.Lock()
	defer a.diag.mu.Unlock()
	a.diag.reports = slices.DeleteFunc(a.diag.reports, func(x builtReport) bool { return x.id == r.id })
	a.diag.reports = append(a.diag.reports, r)
	a.diag.reports = a.diag.reports[max(0, len(a.diag.reports)-maxReports):]
}

// deviceReport asks an added device again and puts that together with what
// went wrong with it since the core started.
func (a *App) deviceReport(ctx context.Context, id, appVersion string) (builtReport, error) {
	d, err := a.d.Store.GetDevice(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return builtReport{}, errDeviceNotFound
	}
	if err != nil {
		return builtReport{}, err
	}
	r := builtReport{id: reportID()}
	a.hideDevice(ctx, &r.scrub, d)

	trace := &diag.Trace{}
	start := time.Now()
	pctx, cancel := context.WithTimeout(diag.With(ctx, trace), 60*time.Second)
	defer cancel()
	asked := a.askAgain(pctx, d, &r.scrub)

	a.diag.mu.Lock()
	at := a.diag.added[id]
	ops := slices.Clone(a.diag.ops[id])
	a.diag.mu.Unlock()

	var b strings.Builder
	a.reportHeader(&b, r.id, appVersion, "device in the list")
	fmt.Fprintf(&b, "\n[Device]\n%s\n", strings.Join(deviceLines(d, trace), "\n"))
	if d.Link == model.LinkDirect {
		fmt.Fprintf(&b, "Connection: network, %s\n", diag.AddressType(d.Host))
		if d.RTSPURL != "" {
			fmt.Fprintf(&b, "Stream address: %s\nRTSP port: %d\n", diag.PathPattern(d.RTSPURL), d.Port)
		} else {
			fmt.Fprintf(&b, "HTTP port: %d\n", d.Port)
		}
	} else {
		fmt.Fprintf(&b, "Connection: vendor P2P (%s)\n", d.Link)
	}

	fmt.Fprintf(&b, "\n[Asked now] %s, %d ms\n", asked, time.Since(start).Milliseconds())
	tries, dropped := trace.Tries()
	writeTries(&b, "  ", tries, dropped)
	if p, ok := a.d.Links.Get(d.Link); ok && d.Link != model.LinkDirect {
		if t, ok := p.(link.Tracer); ok {
			if steps := t.Steps(d.CloudSerial, time.Time{}); len(steps) > 0 {
				b.WriteString("\n[P2P steps]\n")
				for _, s := range steps {
					fmt.Fprintf(&b, "  %s\n", s)
				}
			}
		}
	}
	if len(ops) > 0 {
		b.WriteString("\n[Recent errors]\n")
		for _, o := range ops {
			fmt.Fprintf(&b, "%s %s: %s · %d ms\n", o.at.UTC().Format(time.RFC3339), o.method, o.result, o.ms)
			writeTries(&b, "    ", o.tries, 0)
		}
	}
	if lines := a.videoLines(id); len(lines) > 0 {
		fmt.Fprintf(&b, "\n[Video engine]\n%s\n", strings.Join(lines, "\n"))
	}
	if at != nil {
		writeAttempt(&b, at)
	}
	r.body = b.String()
	return r, nil
}

// askAgain probes d, lists its channels and describes its first video
// stream. It stops at a refused login, so a wrong saved password cannot lock
// the account.
func (a *App) askAgain(ctx context.Context, d *model.Device, scrub *diag.Scrubber) string {
	_, drv, t, err := a.loadDevice(ctx, d.ID)
	if err != nil {
		return "could not: " + outcome(err, nil)
	}
	hideLogin(scrub, t.Creds)
	ctx = diag.WithDriver(ctx, string(d.Info.Vendor))
	settled := func(err error) bool {
		return errors.Is(err, drivers.ErrAuth) || errors.Is(err, drivers.ErrLocked) || ctx.Err() != nil
	}
	say := func(step string, err error) string { return step + " failed: " + diag.Class(err) }
	result := "answered"
	pctx, cancel := context.WithTimeout(ctx, a.probeTimeout(d))
	info, err := drv.Probe(pctx, t)
	cancel()
	if err != nil {
		result = say("identifying", err)
		if settled(err) {
			return result
		}
	} else if info.Serial != "" {
		scrub.Hide(info.Serial, diag.SerialHash(info.Serial))
	}
	cctx, cancel := context.WithTimeout(ctx, a.probeTimeout(d))
	channels, err := drv.Channels(cctx, t)
	cancel()
	if err != nil {
		result = say("listing channels", err)
		if settled(err) {
			return result
		}
	}
	for _, c := range channels {
		if !generatedName.MatchString(c.Name) {
			scrub.Hide(c.Name, "[name]")
		}
	}
	for _, kind := range []model.StreamKind{model.StreamMain, model.StreamSub} {
		src, err := drv.LiveSource(t, 1, kind)
		if err != nil {
			break
		}
		u, err := url.Parse(src)
		if err != nil || u.Scheme != "rtsp" {
			break // e.g. onvif://, which the video engine resolves itself
		}
		tt := t
		tt.Host = u.Hostname()
		if u.User != nil {
			tt.Creds.Username = u.User.Username()
			tt.Creds.Password, _ = u.User.Password()
			u.User = nil
		}
		port := rtsp.DefaultPort
		if p, err := strconv.Atoi(u.Port()); err == nil {
			port = p
		}
		u.Host = net.JoinHostPort(tt.Host, strconv.Itoa(port))
		dctx, cancel := context.WithTimeout(ctx, a.probeTimeout(d))
		_, err = rtsp.Describe(dctx, tt, port, u.String())
		cancel()
		if err != nil {
			result = say("asking for the video", err)
			if settled(err) {
				break
			}
		}
		if d.Info.Vendor == model.VendorRTSP {
			break // one stream
		}
	}
	return result
}

// ---- what went wrong with a device ----

// tracedMethods are the device operations whose failures a report shows.
var tracedMethods = []string{rpc.MethodDevicesRefresh, rpc.MethodLiveOpen, rpc.MethodPlaybackOpen, rpc.MethodRecordingsFind,
	rpc.MethodPTZMove, rpc.MethodPTZStop, rpc.MethodPTZPresetGoto, rpc.MethodTalkOpen, rpc.MethodSnapshotGet, rpc.MethodClipStart}

func (a *App) traced(method string) func(rpc.Handler) rpc.Handler {
	return func(next rpc.Handler) rpc.Handler {
		return func(ctx context.Context, s *rpc.Session, raw json.RawMessage) (any, error) {
			var p struct {
				DeviceID string `json:"deviceId"`
			}
			if json.Unmarshal(raw, &p) != nil || p.DeviceID == "" || len(p.DeviceID) > 64 {
				return next(ctx, s, raw)
			}
			trace := &diag.Trace{}
			start := time.Now()
			res, err := next(diag.With(ctx, trace), s, raw)
			if err != nil && !errors.Is(err, context.Canceled) {
				a.recordOp(p.DeviceID, method, start, err, trace)
			}
			return res, err
		}
	}
}

func (a *App) recordOp(id, method string, start time.Time, err error, trace *diag.Trace) {
	tries, _ := trace.Tries()
	// The last exchanges are the ones that failed.
	tries = tries[max(0, len(tries)-6):]
	a.diag.mu.Lock()
	defer a.diag.mu.Unlock()
	if a.diag.ops == nil {
		a.diag.ops = map[string][]opRecord{}
	}
	l := append(a.diag.ops[id], opRecord{at: start, method: method, result: outcome(err, nil), ms: time.Since(start).Milliseconds(), tries: tries})
	a.diag.ops[id] = l[max(0, len(l)-maxOps):]
}

func (a *App) forgetDiag(id string) {
	a.diag.mu.Lock()
	defer a.diag.mu.Unlock()
	delete(a.diag.added, id)
	delete(a.diag.ops, id)
}

// videoLogger is a stream manager that keeps the video engine's last lines.
type videoLogger interface{ RecentLog() []string }

var (
	videoFacts = []string{"wrong user/pass", "401", "403", "404", "453", "454", "461", "500", "503", "i/o timeout", "timeout",
		"connection refused", "connection reset", "broken pipe", "no route to host", "EOF", "codecs not matched", "unsupported", "wrong response"}
	videoCodec = regexp.MustCompile(`\b(H264|H265|HEVC|PCMA|PCMU|AAC|OPUS|MJPEG|G726|MPEG4-GENERIC)\b`)
)

// videoLines reduces the video engine's lines about a device's streams to
// known words: the lines themselves may quote addresses.
func (a *App) videoLines(id string) []string {
	v, ok := a.d.Streams.(videoLogger)
	if !ok {
		return nil
	}
	about := regexp.MustCompile(`\bd` + regexp.QuoteMeta(id) + `c(\d+)([ms])`)
	var out []string
	for _, line := range v.RecentLog() {
		m := about.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		var facts []string
		for _, f := range videoFacts {
			if strings.Contains(line, f) && !slices.ContainsFunc(facts, func(x string) bool { return strings.Contains(x, f) }) {
				facts = append(facts, f)
			}
		}
		facts = append(facts, videoCodec.FindAllString(line, 4)...)
		if len(facts) == 0 {
			continue
		}
		kind := "sub"
		if m[2] == "m" {
			kind = "main"
		}
		out = append(out, fmt.Sprintf("channel %s %s: %s", m[1], kind, strings.Join(facts, ", ")))
	}
	return out[max(0, len(out)-15):]
}

// ---- debug mode ----

func (a *App) debugResult() rpc.DiagDebugResult {
	if a.diag.debugUntil.IsZero() {
		return rpc.DiagDebugResult{}
	}
	return rpc.DiagDebugResult{On: true, Until: a.diag.debugUntil.UTC().Format(time.RFC3339)}
}

// setDebugLocked switches debug mode (until zero: off). a.diag.debugMu held.
func (a *App) setDebugLocked(ctx context.Context, until time.Time) error {
	value := ""
	if !until.IsZero() {
		value = until.UTC().Format(time.RFC3339)
	}
	if err := a.d.Store.SetSetting(ctx, debugKey, value); err != nil {
		return err
	}
	was := !a.diag.debugUntil.IsZero()
	a.diag.debugUntil = until
	if was != !until.IsZero() {
		if !until.IsZero() {
			a.log.Info("debug mode on", "until", value)
		} else {
			a.log.Info("debug mode off")
		}
		if a.d.SetDebug != nil {
			a.d.SetDebug(!until.IsZero())
		}
	}
	return nil
}

// expireDebug turns debug mode off once its time is up.
func (a *App) expireDebug(ctx context.Context, now time.Time) {
	a.diag.debugMu.Lock()
	defer a.diag.debugMu.Unlock()
	if !a.diag.debugUntil.IsZero() && !now.Before(a.diag.debugUntil) {
		if err := a.setDebugLocked(ctx, time.Time{}); err != nil {
			a.log.Warn("debug mode: not turned off", "err", err)
		}
	}
}

// startDebug resumes debug mode after a restart and watches for its end.
func (a *App) startDebug(ctx context.Context) {
	v, err := a.d.Store.GetSetting(ctx, debugKey)
	if until, perr := time.Parse(time.RFC3339, v); err == nil && perr == nil && time.Now().Before(until) {
		a.diag.debugMu.Lock()
		if latest := time.Now().Add(debugFor); until.After(latest) {
			until = latest // the clock was set back
		}
		if err := a.setDebugLocked(ctx, until); err != nil {
			a.log.Warn("debug mode: not resumed", "err", err)
		}
		a.diag.debugMu.Unlock()
	}
	a.folWG.Add(1)
	go func() {
		defer a.folWG.Done()
		// A ticker on the wall clock: a timer would not count time asleep.
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-a.folCtx.Done():
				return
			case <-t.C:
				a.expireDebug(a.folCtx, time.Now().Round(0))
			}
		}
	}()
}

func (a *App) diagDebugGet(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
	a.expireDebug(ctx, time.Now())
	a.diag.debugMu.Lock()
	defer a.diag.debugMu.Unlock()
	return a.debugResult(), nil
}

func (a *App) diagDebugSet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.DiagDebugSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	a.diag.debugMu.Lock()
	defer a.diag.debugMu.Unlock()
	var until time.Time
	if p.On {
		until = time.Now().Add(debugFor).Truncate(time.Second)
	}
	if err := a.setDebugLocked(ctx, until); err != nil {
		return nil, err
	}
	return a.debugResult(), nil
}

func (a *App) registerDiag(s *rpc.Server) {
	s.Handle(rpc.MethodDiagReport, a.diagReport)
	s.Handle(rpc.MethodDiagDebugGet, a.diagDebugGet)
	s.Handle(rpc.MethodDiagDebugSet, a.diagDebugSet)
	for _, m := range tracedMethods {
		s.Wrap(m, a.traced(m))
	}
}
