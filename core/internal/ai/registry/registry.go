// Package registry keeps the detectors VNVR can use for its own AI
// (docs/reference/ai-detectors.md): the built-in model, model packs the user
// added (an ONNX file and vnvr-model.json, copied into the data directory)
// and HTTP plugins (DeepStack / CodeProject.AI compatible services in the
// LAN). One detector is in use for the whole machine; the AI manager asks
// Args for the sidecar's arguments each time it starts it.
//
// Every pack and plugin is checked by vnvr-ai itself (-check-pack,
// -check-http) before it is stored, so what the user sees as added is a
// detector that loads.
package registry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// Kinds of detector.
const (
	KindBuiltin = "builtin"
	KindPack    = "pack"
	KindHTTP    = "http"
)

// BuiltinID is the id of the model that ships with VNVR.
const BuiltinID = "builtin"

// Limits from the spec.
const (
	MaxModelBytes   = 500 << 20
	maxManifest     = 64 << 10
	maxLabels       = 1000
	defaultTimeout  = 2000
	defaultMinConf  = 0.4
	settingActive   = "ai.detector"
	settingPlugins  = "ai.plugins"
	manifestName    = "vnvr-model.json"
	checkTimeout    = 90 * time.Second
	builtinName     = "YOLOX (built-in)"
	builtinLicense  = "Apache-2.0"
	builtinSource   = "https://github.com/Megvii-BaseDetection/YOLOX"
	maxPlugins      = 32
	maxClassesInMap = 256
)

var (
	idRe    = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
	classRe = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)
)

// BuiltinClasses are the VNVR classes of the built-in model.
var BuiltinClasses = []string{"person", "bicycle", "car", "motorcycle", "bus", "truck"}

// Detector is one entry of ai.detectors.list.
type Detector struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Name    string   `json:"name"`
	Version string   `json:"version,omitempty"`
	License string   `json:"license,omitempty"`
	Source  string   `json:"source,omitempty"`
	URL     string   `json:"url,omitempty"`
	Classes []string `json:"classes"`
	Bytes   int64    `json:"bytes,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// Input is a pack's input description.
type Input struct {
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Color     string `json:"color,omitempty"`
	Scale     int    `json:"scale,omitempty"`
	Letterbox string `json:"letterbox,omitempty"`
	Pad       *int   `json:"pad,omitempty"`
}

// Manifest is vnvr-model.json.
type Manifest struct {
	Schema    int               `json:"schema"`
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Version   string            `json:"version"`
	License   string            `json:"license,omitempty"`
	Source    string            `json:"source,omitempty"`
	File      string            `json:"file"`
	SHA256    string            `json:"sha256,omitempty"`
	Format    string            `json:"format"`
	Input     Input             `json:"input"`
	Labels    []string          `json:"labels"`
	Classes   map[string]string `json:"classes,omitempty"`
	Threshold float64           `json:"threshold,omitempty"`
}

// Plugin is an HTTP detector's configuration.
type Plugin struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	URL           string            `json:"url"`
	Classes       map[string]string `json:"classes,omitempty"`
	MinConfidence float64           `json:"minConfidence,omitempty"`
	TimeoutMs     int               `json:"timeoutMs,omitempty"`
}

// CheckResult is the JSON line vnvr-ai prints for -check-pack/-check-http.
type CheckResult struct {
	OK      bool      `json:"ok"`
	Name    string    `json:"name,omitempty"`
	Inputs  [][]int64 `json:"inputs,omitempty"`
	Outputs [][]int64 `json:"outputs,omitempty"`
	Ms      float64   `json:"ms,omitempty"`
	Error   string    `json:"error,omitempty"`
}

// Checker runs vnvr-ai with -check-pack <dir> or -check-http <file>.
type Checker func(ctx context.Context, flag, arg string) (CheckResult, error)

// Errors shown to the user (English keys, translated by the UI).
var (
	ErrNotFound    = errors.New("No such detector.")
	ErrInUse       = errors.New("This detector is in use. Choose another one first.")
	ErrBuiltin     = errors.New("The built-in model cannot be removed.")
	ErrExists      = errors.New("A detector with this id is already added.")
	ErrTooMany     = errors.New("Too many plugins.")
	ErrUnavailable = errors.New("AI detection is not installed")
)

// Problem is a validation error with an English message key and params.
type Problem struct {
	Message string
	Params  map[string]string
}

func (p *Problem) Error() string { return p.Message }

func problem(msg string, kv ...string) error {
	p := &Problem{Message: msg}
	if len(kv) > 1 {
		p.Params = map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			p.Params[kv[i]] = kv[i+1]
		}
	}
	return p
}

// Registry is safe for concurrent use.
type Registry struct {
	// Dir is <dataDir>/ai; packs live in Dir/packs/<id>.
	Dir   string
	Store store.Store
	Check Checker

	mu sync.Mutex
}

func (r *Registry) packsDir() string { return filepath.Join(r.Dir, "packs") }

// Active returns the id of the detector in use (builtin by default, and
// when the stored one is gone).
func (r *Registry) Active(ctx context.Context) string {
	id, err := r.Store.GetSetting(ctx, settingActive)
	if err != nil || id == "" || id == BuiltinID {
		return BuiltinID
	}
	if _, err := r.find(ctx, id); err != nil {
		return BuiltinID
	}
	return id
}

// List returns every detector, the built-in one first.
func (r *Registry) List(ctx context.Context) ([]Detector, error) {
	out := []Detector{{ID: BuiltinID, Kind: KindBuiltin, Name: builtinName, License: builtinLicense, Source: builtinSource, Classes: BuiltinClasses}}
	packs, _ := os.ReadDir(r.packsDir())
	var ds []Detector
	for _, e := range packs {
		if !e.IsDir() || !idRe.MatchString(e.Name()) {
			continue
		}
		ds = append(ds, r.packEntry(e.Name()))
	}
	plugins, err := r.plugins(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range plugins {
		ds = append(ds, pluginEntry(p))
	}
	sort.SliceStable(ds, func(i, j int) bool { return strings.ToLower(ds[i].Name) < strings.ToLower(ds[j].Name) })
	return append(out, ds...), nil
}

func (r *Registry) packEntry(id string) Detector {
	dir := filepath.Join(r.packsDir(), id)
	d := Detector{ID: id, Kind: KindPack, Name: id, Classes: []string{}}
	m, err := readManifest(dir)
	if err != nil {
		d.Error = err.Error()
		return d
	}
	d.Name, d.Version, d.License, d.Source = m.Name, m.Version, m.License, m.Source
	d.Classes = classList(m.Classes, m.Labels)
	if fi, err := os.Stat(filepath.Join(dir, m.File)); err == nil {
		d.Bytes = fi.Size()
	} else {
		d.Error = "The model file is missing."
	}
	return d
}

func pluginEntry(p Plugin) Detector {
	return Detector{ID: p.ID, Kind: KindHTTP, Name: p.Name, URL: p.URL, Classes: classList(p.Classes, nil)}
}

// classList is the VNVR classes a detector reports, sorted.
func classList(classes map[string]string, labels []string) []string {
	seen := map[string]bool{}
	if len(classes) == 0 {
		for _, l := range labels {
			if c := defaultClass(l); c != "" {
				seen[c] = true
			}
		}
		if labels == nil {
			for _, c := range BuiltinClasses {
				seen[c] = true
			}
		}
	}
	for _, c := range classes {
		seen[c] = true
	}
	out := make([]string, 0, len(seen))
	for c := range seen {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// defaultClass maps a COCO label to a VNVR class when no classes map is given.
func defaultClass(label string) string {
	switch strings.ToLower(label) {
	case "person", "bicycle", "car", "bus", "truck":
		return strings.ToLower(label)
	case "motorcycle", "motorbike":
		return "motorcycle"
	}
	return ""
}

func (r *Registry) find(ctx context.Context, id string) (Detector, error) {
	if id == BuiltinID {
		return Detector{ID: BuiltinID, Kind: KindBuiltin}, nil
	}
	if !idRe.MatchString(id) {
		return Detector{}, ErrNotFound
	}
	if fi, err := os.Stat(filepath.Join(r.packsDir(), id, manifestName)); err == nil && !fi.IsDir() {
		return r.packEntry(id), nil
	}
	plugins, err := r.plugins(ctx)
	if err != nil {
		return Detector{}, err
	}
	for _, p := range plugins {
		if p.ID == id {
			return pluginEntry(p), nil
		}
	}
	return Detector{}, ErrNotFound
}

// Get returns one detector.
func (r *Registry) Get(ctx context.Context, id string) (Detector, error) {
	if id == BuiltinID {
		l, _ := r.List(ctx)
		return l[0], nil
	}
	return r.find(ctx, id)
}

// ---- packs ----

func readManifest(dir string) (Manifest, error) {
	var m Manifest
	f, err := os.Open(filepath.Join(dir, manifestName))
	if err != nil {
		return m, problem("No vnvr-model.json in this folder.")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxManifest+1))
	if err != nil || len(b) > maxManifest {
		return m, problem("vnvr-model.json is not valid.")
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, problem("vnvr-model.json is not valid: {error}", "error", trimErr(err))
	}
	return m, m.Validate()
}

// Validate checks every field of a manifest. The sidecar
// checks again when it loads the pack.
func (m *Manifest) Validate() error {
	switch {
	case m.Schema != 1:
		return problem("vnvr-model.json: schema must be 1.")
	case !idRe.MatchString(m.ID) || m.ID == BuiltinID:
		return problem("vnvr-model.json: id must be 1 to 40 lower-case letters, digits or dashes.")
	case strings.TrimSpace(m.Name) == "" || len(m.Name) > 64:
		return problem("vnvr-model.json: name is required (up to 64 characters).")
	case strings.TrimSpace(m.Version) == "" || len(m.Version) > 32:
		return problem("vnvr-model.json: version is required (up to 32 characters).")
	case len(m.License) > 64 || len(m.Source) > 512:
		return problem("vnvr-model.json: license or source is too long.")
	case !safeFileName(m.File) || !strings.EqualFold(filepath.Ext(m.File), ".onnx"):
		return problem("vnvr-model.json: file must be the name of an .onnx file in the same folder.")
	case m.SHA256 != "" && !isHex64(m.SHA256):
		return problem("vnvr-model.json: sha256 must be 64 hex digits.")
	case m.Format != "yolox" && m.Format != "yolov5" && m.Format != "yolov8":
		return problem("vnvr-model.json: format must be yolox, yolov5 or yolov8.")
	case !sideOK(m.Input.Width) || !sideOK(m.Input.Height):
		return problem("vnvr-model.json: input width and height must be 32 to 1280 and divisible by 32.")
	case m.Input.Color != "" && m.Input.Color != "rgb" && m.Input.Color != "bgr":
		return problem("vnvr-model.json: input color must be rgb or bgr.")
	case m.Input.Scale != 0 && m.Input.Scale != 1 && m.Input.Scale != 255:
		return problem("vnvr-model.json: input scale must be 1 or 255.")
	case m.Input.Letterbox != "" && m.Input.Letterbox != "center" && m.Input.Letterbox != "topleft":
		return problem("vnvr-model.json: input letterbox must be center or topleft.")
	case m.Input.Pad != nil && (*m.Input.Pad < 0 || *m.Input.Pad > 255):
		return problem("vnvr-model.json: input pad must be 0 to 255.")
	case len(m.Labels) == 0 || len(m.Labels) > maxLabels:
		return problem("vnvr-model.json: labels must list the model's classes.")
	case m.Threshold != 0 && (m.Threshold < 0.05 || m.Threshold > 0.95):
		return problem("vnvr-model.json: threshold must be 0.05 to 0.95.")
	}
	labels := map[string]bool{}
	for _, l := range m.Labels {
		if l == "" || len(l) > 64 {
			return problem("vnvr-model.json: labels must be 1 to 64 characters.")
		}
		labels[l] = true
	}
	if err := checkClasses(m.Classes, labels); err != nil {
		return err
	}
	if len(classList(m.Classes, m.Labels)) == 0 {
		return problem("vnvr-model.json: no label maps to a class. Add a classes map.")
	}
	return nil
}

func checkClasses(classes map[string]string, labels map[string]bool) error {
	if len(classes) > maxClassesInMap {
		return problem("Too many classes.")
	}
	for l, c := range classes {
		if labels != nil && !labels[l] {
			return problem("The class map names a label the model does not have: {label}.", "label", l)
		}
		if l == "" || len(l) > 64 {
			return problem("Labels must be 1 to 64 characters.")
		}
		if !classRe.MatchString(c) {
			return problem("Class names use 1 to 32 lower-case letters, digits, _ or -: {class}.", "class", c)
		}
	}
	return nil
}

func sideOK(n int) bool { return n >= 32 && n <= 1280 && n%32 == 0 }

func safeFileName(s string) bool {
	return s != "" && len(s) <= 128 && s == filepath.Base(s) && !strings.ContainsAny(s, `/\:`) && s != "." && s != ".." && !strings.HasPrefix(s, ".")
}

func isHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// AddPack checks the pack in dir (a folder, or its vnvr-model.json) and
// copies it into the data directory.
func (r *Registry) AddPack(ctx context.Context, path string) (Detector, error) {
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) {
		return Detector{}, problem("Enter the full path of the pack's folder.")
	}
	if filepath.Base(path) == manifestName {
		path = filepath.Dir(path)
	}
	fi, err := os.Stat(path)
	if err != nil || !fi.IsDir() {
		return Detector{}, problem("This folder does not exist.")
	}
	m, err := readManifest(path)
	if err != nil {
		return Detector{}, err
	}
	src := filepath.Join(path, m.File)
	mf, err := os.Lstat(src)
	if err != nil || !mf.Mode().IsRegular() {
		return Detector{}, problem("The model file {file} is not in the folder.", "file", m.File)
	}
	if mf.Size() > MaxModelBytes {
		return Detector{}, problem("The model file is larger than 500 MB.")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, err := r.find(ctx, m.ID); err == nil {
		return Detector{}, ErrExists
	}
	// Copy first, then check the copy: what is checked is what is used.
	if err := os.MkdirAll(r.packsDir(), 0o700); err != nil {
		return Detector{}, err
	}
	tmp, err := os.MkdirTemp(r.packsDir(), ".add-")
	if err != nil {
		return Detector{}, err
	}
	defer os.RemoveAll(tmp)
	sum, err := copyFile(src, filepath.Join(tmp, m.File), MaxModelBytes)
	if err != nil {
		return Detector{}, err
	}
	if m.SHA256 != "" && !strings.EqualFold(sum, m.SHA256) {
		return Detector{}, problem("The model file does not match the sha256 in vnvr-model.json.")
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(filepath.Join(tmp, manifestName), b, 0o600); err != nil {
		return Detector{}, err
	}
	if r.Check == nil {
		return Detector{}, ErrUnavailable
	}
	cctx, cancel := context.WithTimeout(ctx, checkTimeout)
	res, err := r.Check(cctx, "-check-pack", tmp)
	cancel()
	if err != nil {
		return Detector{}, err
	}
	if !res.OK {
		return Detector{}, problem("The model did not load: {error}", "error", res.Error)
	}
	dst := filepath.Join(r.packsDir(), m.ID)
	if err := os.Rename(tmp, dst); err != nil {
		return Detector{}, err
	}
	return r.packEntry(m.ID), nil
}

func copyFile(src, dst string, limit int64) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(in, limit+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	if n > limit {
		return "", problem("The model file is larger than 500 MB.")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ---- plugins ----

func (r *Registry) plugins(ctx context.Context) ([]Plugin, error) {
	v, err := r.Store.GetSetting(ctx, settingPlugins)
	if errors.Is(err, store.ErrNotFound) || (err == nil && v == "") {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ps []Plugin
	if json.Unmarshal([]byte(v), &ps) != nil {
		return nil, nil
	}
	return ps, nil
}

func (r *Registry) putPlugins(ctx context.Context, ps []Plugin) error {
	b, _ := json.Marshal(ps)
	return r.Store.SetSetting(ctx, settingPlugins, string(b))
}

// Normalize fills defaults and checks a plugin. The id is made
// from the name when empty.
func (p *Plugin) Normalize() error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" || len(p.Name) > 64 {
		return problem("Enter a name (up to 64 characters).")
	}
	if p.ID == "" {
		p.ID = slug(p.Name)
	}
	if !idRe.MatchString(p.ID) || p.ID == BuiltinID {
		return problem("Enter a name (up to 64 characters).")
	}
	if err := CheckPluginURL(p.URL); err != nil {
		return err
	}
	if p.MinConfidence == 0 {
		p.MinConfidence = defaultMinConf
	}
	if p.MinConfidence < 0.05 || p.MinConfidence > 0.95 {
		return problem("Minimum confidence must be 0.05 to 0.95.")
	}
	if p.TimeoutMs == 0 {
		p.TimeoutMs = defaultTimeout
	}
	if p.TimeoutMs < 200 || p.TimeoutMs > 10000 {
		return problem("Timeout must be 200 to 10000 ms.")
	}
	if len(p.Classes) == 0 {
		p.Classes = nil
	}
	return checkClasses(p.Classes, nil)
}

func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 32 {
		out = strings.Trim(out[:32], "-")
	}
	if out == "" || out == BuiltinID {
		out = "plugin"
	}
	return out
}

// CheckPluginURL allows http(s) to loopback and private LAN addresses only: frames never leave the local network. Names are resolved and
// every address must be private; .local names are accepted as they are
// resolved by mDNS on the LAN.
func CheckPluginURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return problem("Enter an http:// or https:// address.")
	}
	host := u.Hostname()
	if strings.HasSuffix(strings.ToLower(host), ".local") {
		return nil
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !privateAddr(ip) {
			return problem("The plugin must be on this computer or in your local network. VNVR does not send video to the internet.")
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return problem("Cannot find {host} on the network.", "host", host)
	}
	for _, ip := range ips {
		if !privateAddr(ip) {
			return problem("The plugin must be on this computer or in your local network. VNVR does not send video to the internet.")
		}
	}
	return nil
}

func privateAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate()
}

// AddHTTP checks a plugin with one test frame and stores it.
func (r *Registry) AddHTTP(ctx context.Context, p Plugin) (Detector, CheckResult, error) {
	p.ID = ""
	if err := p.Normalize(); err != nil {
		return Detector{}, CheckResult{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ps, err := r.plugins(ctx)
	if err != nil {
		return Detector{}, CheckResult{}, err
	}
	if len(ps) >= maxPlugins {
		return Detector{}, CheckResult{}, ErrTooMany
	}
	base := p.ID
	for i := 2; ; i++ {
		if _, err := r.find(ctx, p.ID); errors.Is(err, ErrNotFound) {
			break
		}
		p.ID = fmt.Sprintf("%s-%d", base, i)
	}
	res, err := r.checkPlugin(ctx, p)
	if err != nil {
		return Detector{}, res, err
	}
	if !res.OK {
		return Detector{}, res, problem("The plugin did not answer correctly: {error}", "error", res.Error)
	}
	if err := r.putPlugins(ctx, append(ps, p)); err != nil {
		return Detector{}, res, err
	}
	return pluginEntry(p), res, nil
}

func (r *Registry) checkPlugin(ctx context.Context, p Plugin) (CheckResult, error) {
	if r.Check == nil {
		return CheckResult{}, ErrUnavailable
	}
	f, err := r.writeConfig(map[string]any{"type": "http", "id": p.ID, "name": p.Name, "url": p.URL, "classes": p.Classes, "minConfidence": p.MinConfidence, "timeoutMs": p.TimeoutMs}, ".check-*.json")
	if err != nil {
		return CheckResult{}, err
	}
	defer os.Remove(f)
	cctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	return r.Check(cctx, "-check-http", f)
}

func (r *Registry) writeConfig(v any, pattern string) (string, error) {
	if err := os.MkdirAll(r.Dir, 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(r.Dir, pattern)
	if err != nil {
		return "", err
	}
	b, _ := json.Marshal(v)
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// ---- use ----

// Test checks a detector again (the built-in one is tested by the manager
// when it starts; Test returns ok for it).
func (r *Registry) Test(ctx context.Context, id string) (CheckResult, error) {
	d, err := r.find(ctx, id)
	if err != nil {
		return CheckResult{}, err
	}
	switch d.Kind {
	case KindPack:
		if r.Check == nil {
			return CheckResult{}, ErrUnavailable
		}
		cctx, cancel := context.WithTimeout(ctx, checkTimeout)
		defer cancel()
		return r.Check(cctx, "-check-pack", filepath.Join(r.packsDir(), id))
	case KindHTTP:
		p, err := r.plugin(ctx, id)
		if err != nil {
			return CheckResult{}, err
		}
		return r.checkPlugin(ctx, p)
	}
	return CheckResult{OK: true, Name: builtinName}, nil
}

func (r *Registry) plugin(ctx context.Context, id string) (Plugin, error) {
	ps, err := r.plugins(ctx)
	if err != nil {
		return Plugin{}, err
	}
	for _, p := range ps {
		if p.ID == id {
			return p, nil
		}
	}
	return Plugin{}, ErrNotFound
}

// Select makes id the detector in use.
func (r *Registry) Select(ctx context.Context, id string) error {
	d, err := r.find(ctx, id)
	if err != nil {
		return err
	}
	if d.Error != "" {
		return problem(d.Error)
	}
	return r.Store.SetSetting(ctx, settingActive, id)
}

// Remove deletes a pack or plugin that is not in use.
func (r *Registry) Remove(ctx context.Context, id string) error {
	if id == BuiltinID {
		return ErrBuiltin
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	d, err := r.find(ctx, id)
	if err != nil {
		return err
	}
	if r.Active(ctx) == id {
		return ErrInUse
	}
	if d.Kind == KindPack {
		return os.RemoveAll(filepath.Join(r.packsDir(), id))
	}
	ps, err := r.plugins(ctx)
	if err != nil {
		return err
	}
	out := ps[:0]
	for _, p := range ps {
		if p.ID != id {
			out = append(out, p)
		}
	}
	return r.putPlugins(ctx, out)
}

// Args returns the sidecar arguments for the detector in use and whether
// it needs ONNX Runtime.
func (r *Registry) Args(ctx context.Context) ([]string, bool) {
	id := r.Active(ctx)
	var cfg map[string]any
	needsRuntime := true
	switch d, _ := r.find(ctx, id); d.Kind {
	case KindPack:
		cfg = map[string]any{"type": "pack", "dir": filepath.Join(r.packsDir(), id)}
	case KindHTTP:
		p, err := r.plugin(ctx, id)
		if err != nil {
			return nil, true
		}
		cfg = map[string]any{"type": "http", "id": p.ID, "name": p.Name, "url": p.URL, "classes": p.Classes, "minConfidence": p.MinConfidence, "timeoutMs": p.TimeoutMs}
		needsRuntime = false
	default:
		return nil, true
	}
	b, _ := json.Marshal(cfg)
	path := filepath.Join(r.Dir, "detector.json")
	if err := os.MkdirAll(r.Dir, 0o700); err != nil {
		return nil, true
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return nil, true
	}
	return []string{"-detector", path}, needsRuntime
}

func trimErr(err error) string {
	s := err.Error()
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}
