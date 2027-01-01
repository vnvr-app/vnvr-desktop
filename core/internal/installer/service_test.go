package installer

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/installer/handover"
)

// secretPW must never show up outside a result that is meant to carry it.
const secretPW = "s3cret-Pass-word"

var testKey = proto.B64(bytes.Repeat([]byte{9}, 32))

type env struct {
	t   *testing.T
	s   *Service
	dir string
	now time.Time
}

func newEnv(t *testing.T) *env {
	e := &env{t: t, dir: t.TempDir(), now: time.Unix(1798113000, 0)}
	e.s = &Service{Now: func() time.Time { return e.now }}
	e.ok("store.open", `{"dir":`+quote(e.dir)+`,"key":"`+testKey+`"}`, nil)
	return e
}

func quote(v any) string { b, _ := json.Marshal(v); return string(b) }

func (e *env) ok(method, params string, out any) {
	e.t.Helper()
	res, err := e.s.Call(method, params)
	if err != nil {
		e.t.Fatalf("%s: %v", method, err)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(res), out); err != nil {
			e.t.Fatal(err)
		}
	}
}

func (e *env) fail(method, params string, want error) {
	e.t.Helper()
	_, err := e.s.Call(method, params)
	if !errors.Is(err, want) {
		e.t.Fatalf("%s: %v, want %v", method, err, want)
	}
	if strings.Contains(err.Error(), secretPW) || strings.Contains(err.Error(), testKey) {
		e.t.Fatalf("%s: secret in error", method)
	}
}

type snap struct {
	Customers       []Customer
	Projects        []Project
	Devices         []Device
	ActiveProjectID *string
}

func (e *env) snap() snap {
	var s snap
	e.ok("store.snapshot", `{}`, &s)
	return s
}

func (e *env) customer(name string) string {
	var c Customer
	e.ok("customer.save", quote(map[string]any{"name": name}), &c)
	return c.ID
}

func (e *env) project(customer, name string) string {
	var p Project
	e.ok("project.save", quote(map[string]any{"customerId": customer, "name": name}), &p)
	return p.ID
}

type saved struct {
	Device    Device
	Duplicate *duplicate
}

func (e *env) device(d map[string]any) saved {
	var r saved
	base := map[string]any{"name": "Cổng", "link": "address", "vendor": "dahua", "host": "192.168.1.64", "user": "admin", "password": secretPW}
	for k, v := range d {
		base[k] = v
	}
	e.ok("device.save", quote(base), &r)
	return r
}

func TestStoreFile(t *testing.T) {
	e := newEnv(t)
	name := filepath.Join(e.dir, fileName)
	if _, err := os.Stat(name); err == nil {
		t.Fatal("opening wrote a file")
	}
	p := e.project(e.customer("Chị Hà"), "Tạp hóa")
	e.device(map[string]any{"projectId": p})

	b, _ := os.ReadFile(name)
	prev, err := os.ReadFile(filepath.Join(e.dir, backupName))
	if err != nil || bytes.Equal(b, prev) {
		t.Fatal("no previous copy")
	}
	for _, plain := range []string{secretPW, "Chị Hà", "192.168.1.64"} {
		if bytes.Contains(b, []byte(plain)) {
			t.Fatalf("%q readable in the file", plain)
		}
	}
	if st, _ := os.Stat(name); st.Mode().Perm() != 0o600 && os.PathSeparator == '/' {
		t.Errorf("mode %v", st.Mode())
	}
	if files, _ := os.ReadDir(e.dir); len(files) != 2 {
		t.Errorf("left over files: %v", files)
	}

	open := func(key string) string { return `{"dir":` + quote(e.dir) + `,"key":"` + key + `"}` }
	again := &env{t: t, s: &Service{}, dir: e.dir}
	again.ok("store.open", open(testKey), nil)
	if s := again.snap(); len(s.Devices) != 1 || s.Devices[0].Password != secretPW {
		t.Fatal("not read back")
	}

	// A store that cannot be read is never written over.
	refused := func(what string) {
		t.Helper()
		before, _ := os.ReadFile(name)
		e.fail("store.open", open(testKey), ErrRead)
		e.fail("customer.save", `{"name":"x"}`, ErrNotOpen)
		after, _ := os.ReadFile(name)
		if !bytes.Equal(before, after) {
			t.Fatalf("%s: file changed", what)
		}
	}
	e.fail("store.open", open(proto.B64(make([]byte, 32))), ErrRead)
	e.fail("store.snapshot", `{}`, ErrNotOpen)
	damaged := bytes.Clone(b)
	damaged[len(damaged)-1] ^= 1
	os.WriteFile(name, damaged, 0o600)
	refused("damaged")
	os.WriteFile(name, []byte("VNVRSITE2 something newer and long enough to have a nonce"), 0o600)
	refused("newer")
	os.Remove(name)
	refused("missing with a copy")
}

func TestFailedWriteKeepsMemory(t *testing.T) {
	e := newEnv(t)
	e.customer("Bác Duyên")
	os.RemoveAll(e.dir)
	e.fail("customer.save", `{"name":"x"}`, ErrSave)
	if len(e.snap().Customers) != 1 {
		t.Fatal("kept a change that was not written")
	}
}

func TestDuplicates(t *testing.T) {
	e := newEnv(t)
	c := e.customer("Anh Trần Văn Nam")
	p1, p2 := e.project(c, "Nhà"), e.project(c, "Xưởng")
	first := e.device(map[string]any{"projectId": p1, "serial": "ab 123", "mac": "AA:BB:CC:00:11:22"})
	if first.Duplicate != nil || first.Device.ID == "" || first.Device.Serial != "AB123" {
		t.Fatalf("%+v", first)
	}
	check := func(what string, d map[string]any, dup bool) {
		t.Helper()
		n := len(e.snap().Devices)
		r := e.device(d)
		if got := r.Duplicate != nil; got != dup {
			t.Fatalf("%s: duplicate=%v", what, got)
		}
		if dup && (r.Duplicate.ID != first.Device.ID || len(e.snap().Devices) != n) {
			t.Fatalf("%s: saved anyway or wrong match", what)
		}
		if !dup {
			e.ok("device.delete", `{"id":"`+r.Device.ID+`"}`, nil)
		}
	}
	check("serial in another project", map[string]any{"projectId": p2, "serial": "AB123", "host": "10.0.0.1"}, true)
	check("mac in another project", map[string]any{"projectId": p2, "mac": "aabbcc001122", "host": "10.0.0.1"}, true)
	check("address in the same project", map[string]any{"projectId": p1, "port": 80}, true)
	check("same LAN address at another site", map[string]any{"projectId": p2}, false)
	check("other port", map[string]any{"projectId": p1, "port": 8080}, false)

	n := len(e.snap().Devices)
	if r := e.device(map[string]any{"projectId": p1, "force": true}); r.Duplicate != nil || len(e.snap().Devices) != n+1 {
		t.Fatal("force did not save")
	}
	// Saving a device again without changing what identifies it asks nothing.
	d := first.Device
	d.Name = "Sân"
	var r saved
	e.ok("device.save", quote(d), &r)
	if r.Duplicate != nil {
		t.Fatal("rename reported a duplicate")
	}
}

func TestDeleteAndAssign(t *testing.T) {
	e := newEnv(t)
	c := e.customer("Anh Thành")
	p := e.project(c, "Nhà")
	d := e.device(map[string]any{"projectId": p}).Device
	e.ok("project.setActive", `{"id":"`+p+`"}`, nil)
	if s := e.snap(); s.ActiveProjectID == nil || *s.ActiveProjectID != p || s.Projects[0].Status != StatusDoing || s.Projects[0].WarrantyMonths != 12 {
		t.Fatalf("%+v", s.Projects[0])
	}
	e.fail("customer.delete", `{"id":"`+c+`"}`, ErrInvalid)
	e.ok("device.assign", `{"ids":["`+d.ID+`"],"projectId":null,"mine":true}`, nil)
	if got := e.snap().Devices[0]; got.ProjectID != "" || !got.Mine {
		t.Fatalf("%+v", got)
	}
	e.ok("device.assign", `{"ids":["`+d.ID+`"],"projectId":"`+p+`"}`, nil)
	e.fail("device.assign", `{"ids":["`+d.ID+`"],"projectId":"`+p+`","mine":true}`, ErrInvalid)
	e.fail("device.assign", `{"ids":["nope"],"projectId":null}`, ErrNotFound)
	e.ok("project.delete", `{"id":"`+p+`"}`, nil)
	s := e.snap()
	if len(s.Projects) != 0 || s.ActiveProjectID != nil || s.Devices[0].ProjectID != "" || s.Devices[0].Password != secretPW {
		t.Fatalf("%+v", s)
	}
	e.ok("customer.delete", `{"id":"`+c+`"}`, nil)

	// One Hub belongs to one project.
	c = e.customer("x")
	a, b := e.project(c, "a"), e.project(c, "b")
	for _, id := range []string{a, b} {
		e.ok("project.save", quote(map[string]any{"id": id, "customerId": c, "name": "n", "hubId": "hub1"}), nil)
	}
	for _, pr := range e.snap().Projects {
		if (pr.HubID == "hub1") != (pr.ID == b) {
			t.Fatal("hub in two projects")
		}
	}
}

func TestImportLegacyTwice(t *testing.T) {
	e := newEnv(t)
	legacy := `{"devices":[
		{"id":"abc","name":"a","link":"address","vendor":"dahua","host":"10.0.0.2","user":"u","password":"p","addedAt":1,"cached":{"channels":[]}},
		{"id":"def","name":"b","link":"p2p","vendor":"dahua","serial":"S1","user":"u","password":"p","addedAt":2},
		{"name":"no id","link":"address","vendor":"onvif","host":"10.0.0.3","user":"u","password":"p","addedAt":3}]}`
	var r importResult
	e.ok("store.importLegacy", legacy, &r)
	if r.Imported != 3 {
		t.Fatal(r.Imported)
	}
	e.ok("store.importLegacy", legacy, &r)
	if r.Imported != 0 || len(e.snap().Devices) != 3 {
		t.Fatal("imported twice")
	}
	// Deleted afterwards, it does not come back.
	e.ok("device.delete", `{"id":"abc"}`, nil)
	e.ok("store.importLegacy", legacy, &r)
	if r.Imported != 0 || len(e.snap().Devices) != 2 {
		t.Fatal("came back")
	}
}

type received struct {
	Link, Secret, Fingerprint string
	Exp                       int64
}

func (e *env) code() received {
	var r received
	e.ok("handover.receiveCode", `{"deviceName":"Máy khách","ttlSeconds":600}`, &r)
	return r
}

func (e *env) buildParams(project string, code received, extra map[string]any) string {
	p := map[string]any{"projectIds": []string{project}, "receiveLink": code.Link, "withPassword": true,
		"receiverFingerprint": code.Fingerprint,
		"installer":           map[string]any{"name": "Anh Thành"}}
	for k, v := range extra {
		p[k] = v
	}
	return quote(p)
}

// handOver builds a package and opens it as the customer would.
func (e *env) handOver(project string, extra map[string]any, known []handover.Known) (buildResult, handoverOpenResult) {
	e.t.Helper()
	code := e.code()
	var b buildResult
	e.ok("handover.build", e.buildParams(project, code, extra), &b)
	// The customer's side needs no store.
	customer := &env{t: e.t, s: &Service{Now: e.s.Now}}
	var o handoverOpenResult
	customer.ok("handover.open", quote(map[string]any{"packet": b.Packet, "secret": code.Secret, "known": known}), &o)
	if o.Fingerprint != b.Fingerprint || b.ReceiverFingerprint != code.Fingerprint {
		e.t.Fatal("fingerprints differ")
	}
	return b, o
}

func (e *env) dirty() bool { return e.snap().Projects[0].Dirty }

func TestHandover(t *testing.T) {
	e := newEnv(t)
	p := e.project(e.customer("Chị Hà"), "Tạp hóa")
	cached := map[string]any{"channels": []map[string]any{{"index": 1, "name": "Quầy"}}}
	d1 := e.device(map[string]any{"projectId": p, "cached": cached}).Device
	d2 := e.device(map[string]any{"projectId": p, "host": "192.168.1.65"}).Device
	e.fail("handover.delivered", `{"projectIds":["`+p+`"],"receiverName":"x"}`, ErrInvalid)

	_, o := e.handOver(p, nil, nil)
	pr := o.Payload.Projects[0]
	if pr.Revision != 1 || len(pr.Devices) != 2 || pr.Devices[0].Password != secretPW || *pr.Devices[0].Port != 80 ||
		pr.Devices[0].Channels[0].Name != "Quầy" || pr.WarrantyUntil == "" || o.Projects[0].State != handover.StateNew {
		t.Fatalf("%+v", o)
	}
	known := []handover.Known{{ProjectID: p, InstallerKey: o.InstallerKey, Revision: 1}}
	// Marking it delivered can happen later: the project says what waits.
	if w := e.snap().Projects[0].Pending; w == nil || w.Devices != 2 || w.At == 0 {
		t.Fatalf("pending: %+v", w)
	}
	// The same content again keeps the revision.
	if _, again := e.handOver(p, nil, known); again.Payload.Projects[0].Revision != 1 ||
		again.Projects[0].State != handover.StateOld || again.InstallerKey != o.InstallerKey {
		t.Fatalf("rebuild: %+v", again.Projects)
	}
	if e.dirty() {
		t.Fatal("dirty before delivery")
	}
	e.ok("handover.delivered", `{"projectIds":["`+p+`"],"receiverName":"Chị Hà"}`, nil)
	if e.dirty() || e.snap().Projects[0].Pending != nil {
		t.Fatal("dirty or pending after delivery")
	}

	// A new channel name makes it dirty; putting it back cleans it.
	d1.Cached = json.RawMessage(`{"channels":[{"index":1,"name":"Kho"}]}`)
	e.ok("device.save", quote(d1), nil)
	if !e.dirty() {
		t.Fatal("channel name")
	}
	d1.Cached = json.RawMessage(`{"channels":[{"index":1,"name":"Quầy","online":false}]}`)
	d1.Name = "Tên mới"
	e.ok("device.save", quote(d1), nil)
	if e.dirty() {
		t.Fatal("unrelated change")
	}

	// Replace a camera: the old one is listed as removed in a new revision.
	e.ok("device.delete", `{"id":"`+d2.ID+`"}`, nil)
	if !e.dirty() {
		t.Fatal("removal")
	}
	for _, d := range e.snap().Devices {
		if d.ID == d2.ID && (d.RemovedAt == 0 || d.Password != "") {
			t.Fatalf("removed entry keeps a password: %v", d.RemovedAt)
		}
	}
	_, up := e.handOver(p, nil, known)
	pr = up.Payload.Projects[0]
	if pr.Revision != 2 || !slices.Equal(pr.Removed, []string{d2.ID}) || len(pr.Devices) != 1 || up.Projects[0].State != handover.StateUpdate {
		t.Fatalf("update: %+v", pr)
	}
	// Delivery of the earlier content is not assumed: changes after a build
	// stay dirty.
	d1.Password = "another-" + secretPW
	e.ok("device.save", quote(d1), nil)
	e.ok("handover.delivered", `{"projectIds":["`+p+`"],"receiverName":"Chị Hà"}`, nil)
	if !e.dirty() {
		t.Fatal("changed after the build")
	}

	// Without passwords; choosing no device sends only the removals.
	_, np := e.handOver(p, map[string]any{"withPassword": false}, known)
	if np.Payload.Projects[0].Devices[0].Password != "" {
		t.Fatal("password sent")
	}
	_, only := e.handOver(p, map[string]any{"deviceIds": []string{}}, known)
	if len(only.Payload.Projects[0].Devices) != 0 || !slices.Equal(only.Payload.Projects[0].Removed, []string{d2.ID}) {
		t.Fatalf("%+v", only.Payload.Projects[0])
	}

	code := e.code()
	e.fail("handover.build", e.buildParams(p, code, map[string]any{"deviceIds": []string{"nope"}}), ErrInvalid)
	e.fail("handover.build", e.buildParams(p, code, map[string]any{"installer": map[string]any{}}), ErrInvalid)
	e.now = e.now.Add(11 * time.Minute)
	e.fail("handover.build", e.buildParams(p, code, nil), handover.ErrCodeExpired)

	// A package is refused after a day, and for another code.
	fresh := e.code()
	var b buildResult
	e.ok("handover.build", e.buildParams(p, fresh, nil), &b)
	e.fail("handover.open", quote(map[string]any{"packet": b.Packet, "secret": e.code().Secret}), handover.ErrRecipient)
	e.now = e.now.Add(25 * time.Hour)
	e.fail("handover.open", quote(map[string]any{"packet": b.Packet, "secret": fresh.Secret}), handover.ErrExpired)
}

func TestBadCalls(t *testing.T) {
	e := newEnv(t)
	e.fail("nope", `{}`, ErrInvalid)
	e.fail("device.save", `{"password":"`+secretPW, ErrInvalid)
	e.fail("device.save", quote(map[string]any{"link": "usb", "password": secretPW}), ErrInvalid)
	e.fail("project.save", `{"name":"x","customerId":"nope"}`, ErrInvalid)
	e.fail("customer.save", `{"id":"nope","name":"x"}`, ErrNotFound)
}

func TestConfirmReceiver(t *testing.T) {
	e := newEnv(t)
	p := e.project(e.customer("a"), "b")
	e.device(map[string]any{"projectId": p})
	code := e.code()
	var r readCodeResult
	e.ok("handover.readCode", quote(map[string]any{"receiveLink": code.Link}), &r)
	if r.Name != "Máy khách" || r.Fingerprint != code.Fingerprint || r.Exp != code.Exp {
		t.Fatalf("%+v", r)
	}
	for _, fp := range []string{"", e.code().Fingerprint} {
		e.fail("handover.build", e.buildParams(p, code, map[string]any{"receiverFingerprint": fp}), ErrInvalid)
	}
	e.ok("handover.build", e.buildParams(p, code, map[string]any{"receiverFingerprint": strings.ReplaceAll(r.Fingerprint, " ", "")}), nil)
}

func TestPartialDelivery(t *testing.T) {
	e := newEnv(t)
	p := e.project(e.customer("a"), "b")
	d1 := e.device(map[string]any{"projectId": p}).Device
	d2 := e.device(map[string]any{"projectId": p, "host": "192.168.1.65"}).Device
	deliver := func(ids ...string) {
		t.Helper()
		e.handOver(p, map[string]any{"deviceIds": ids}, nil)
		e.ok("handover.delivered", `{"projectIds":["`+p+`"],"receiverName":"x"}`, nil)
	}
	deliver(d1.ID)
	if !e.dirty() {
		t.Fatal("one device never sent")
	}
	deliver(d2.ID)
	if e.dirty() {
		t.Fatal("both sent")
	}
	// Changed, then only the other one sent again: still not delivered.
	d1.Password = "new"
	e.ok("device.save", quote(d1), nil)
	deliver(d2.ID)
	if !e.dirty() {
		t.Fatal("the change was not sent")
	}
	deliver(d1.ID)
	if e.dirty() {
		t.Fatal("sent")
	}
}

func TestHandoverOfOldData(t *testing.T) {
	e := newEnv(t)
	var r importResult
	e.ok("store.importLegacy", `{"devices":[{"id":"../x","name":"a\u202eb","link":"address","vendor":"dahua","host":"http://nha.ddns.net:8080/","user":"u","password":"p","cached":{"channels":[{"index":1,"name":"c\nd"}]}}]}`, &r)
	p := e.project(e.customer("a"), "b")
	d := e.snap().Devices[0]
	if !handover.ValidID(d.ID) {
		t.Fatal(d.ID)
	}
	e.ok("device.assign", `{"ids":["`+d.ID+`"],"projectId":"`+p+`"}`, nil)
	_, o := e.handOver(p, nil, nil)
	got := o.Payload.Projects[0].Devices[0]
	if got.Name != "ab" || *got.Host != "nha.ddns.net" || *got.Port != 8080 || got.Channels[0].Name != "cd" {
		t.Fatalf("%+v %s", got, *got.Host)
	}
	// A login that could not be shown safely is not altered: it is refused.
	bad := e.device(map[string]any{"projectId": p, "host": "evil/x?@127.0.0.1"}).Device
	code := e.code()
	e.fail("handover.build", e.buildParams(p, code, nil), ErrInvalid)
	e.ok("device.delete", `{"id":"`+bad.ID+`"}`, nil)
}

func TestRestorePrevious(t *testing.T) {
	e := newEnv(t)
	p := e.project(e.customer("a"), "b")
	e.device(map[string]any{"projectId": p})
	e.handOver(p, nil, nil)
	e.customer("last write")
	name := filepath.Join(e.dir, fileName)
	params := quote(map[string]any{"dir": e.dir, "key": testKey})
	wrongKey := quote(map[string]any{"dir": e.dir, "key": proto.B64(make([]byte, 32))})
	same := func(what, method, params string, want error) {
		t.Helper()
		before, _ := os.ReadFile(name)
		e.fail(method, params, want)
		if after, _ := os.ReadFile(name); !bytes.Equal(before, after) {
			t.Fatalf("%s: file changed", what)
		}
	}
	same("readable", "store.restorePrevious", params, ErrInvalid)
	if len(e.snap().Customers) != 2 {
		t.Fatal("a refused restore closed the store")
	}
	good, _ := os.ReadFile(name)
	damaged := bytes.Clone(good)
	damaged[len(damaged)-1] ^= 1
	os.WriteFile(name, damaged, 0o600)
	same("wrong key", "store.restorePrevious", wrongKey, ErrRead)
	os.WriteFile(name, []byte("VNVRSITE2 a later format, with enough bytes for a nonce"), 0o600)
	same("newer", "store.restorePrevious", params, ErrRead)

	os.WriteFile(name, damaged, 0o600)
	e.ok("store.restorePrevious", params, nil)
	s := e.snap()
	if len(s.Customers) != 1 || len(s.Devices) != 1 || s.Projects[0].Revision != 2 {
		t.Fatalf("%+v", s)
	}
	aside, _ := filepath.Glob(name + ".damaged-*")
	if len(aside) != 1 {
		t.Fatal(aside)
	}
	if b, _ := os.ReadFile(aside[0]); !bytes.Equal(b, damaged) {
		t.Fatal("damaged file not kept")
	}
	// The number that may have been used is skipped.
	if _, o := e.handOver(p, nil, nil); o.Payload.Projects[0].Revision != 3 {
		t.Fatal(o.Payload.Projects[0].Revision)
	}
	// A missing store with its copy restores too.
	os.Remove(name)
	e.ok("store.restorePrevious", params, nil)
}

// Cameras added by their stream address: one per link, and never in a
// package (an app from before them refuses the whole of it).
func TestStreamAddress(t *testing.T) {
	e := newEnv(t)
	p := e.project(e.customer("Chị Hà"), "Tạp hóa")
	nvr := e.device(map[string]any{"projectId": p, "port": 554}).Device
	link := func(url string) map[string]any {
		return map[string]any{"projectId": p, "vendor": "rtsp", "port": 554, "rtspUrl": url}
	}
	a := e.device(link("rtsp://192.168.1.64/1"))
	b := e.device(link("rtsp://192.168.1.64/2"))
	if a.Duplicate != nil || b.Duplicate != nil {
		t.Fatal("two channels of one recorder taken for the same camera")
	}
	if d := e.device(link("rtsp://192.168.1.64/2")); d.Duplicate == nil {
		t.Error("the same link twice is not seen")
	}
	e.fail("device.save", `{"name":"x","link":"address","host":"h","vendor":"rtsp"}`, ErrInvalid)
	e.fail("device.save", `{"name":"x","link":"address","host":"h","vendor":"onvif","rtspUrl":"rtsp://h/1"}`, ErrInvalid)

	_, got := e.handOver(p, nil, nil)
	if ds := got.Payload.Projects[0].Devices; len(ds) != 1 || ds[0].ID != nvr.ID {
		t.Fatalf("package: %+v", ds)
	}
}
