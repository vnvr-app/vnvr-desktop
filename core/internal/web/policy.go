package web

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/backup/remote"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// access is what the web interface may do with one RPC method.
type access int

const (
	// deny is also what a method missing from the table gets.
	deny access = iota
	// allow: any signed-in browser.
	allow
	// confirm: the administrator password must be typed again for each call.
	// These hand out passwords or lasting access, or replace or erase data.
	confirm
)

// policy classifies every method of the local API. A method the core registers
// that is not listed here is refused (and fails TestEveryMethodIsClassified).
var policy = map[string]access{}

func classify(a access, methods string) {
	for _, m := range strings.Fields(methods) {
		policy[m] = a
	}
}

func init() {
	classify(allow, `
		devices.list devices.add devices.remove devices.refresh devices.order.set devices.update
		devices.channels.set devices.events.get devices.events.set
		devices.time.get devices.time.sync devices.config.get devices.config.check devices.config.set
		devices.reboot discovery.scan discovery.network.set
		live.open live.close snapshot.get ptz.move ptz.stop ptz.preset.goto talk.open talk.data talk.close
		recordings.search playback.open clip.start clip.stop clip.boxes.cancel image.save events.list events.snapshot
		recording.config.get recording.config.set recording.folder.check recording.settings.get recording.settings.set
		recording.list recording.open storage.get storage.folder.get storage.folder.set storage.folder.check
		settings.get settings.set system.info stats.get stats.set
		groups.add groups.update groups.remove
		diag.report diag.debug.get diag.debug.set
		security.report security.audit security.fix security.ack
		notify.config.get notify.config.set notify.test notify.verify
		notify.link.status notify.link.cancel notify.identity.set notify.identity.remove
		notify.signin.status notify.signin.cancel notify.threads
		alerts.rules.list alerts.rules.set alerts.recent
		notifications.list notifications.add notifications.markRead notifications.clear
		outages.get outages.history outages.config.set
		audit.list audit.verify audit.export
		backup.get backup.run backup.inspect
		offsite.get offsite.estimate offsite.retry offsite.files offsite.scan offsite.unlock offsite.open offsite.save
		hub.status hub.config.set hub.pair.cancel hub.pair.confirm hub.clients.list hub.clients.revoke
		hub.sessions.list hub.sessions.close hub.cloud hub.cloud.licence
		hub.cloud.login.cancel hub.cloud.signout hub.connect.preview hub.connect.pair hub.connect.forget
		hub.remote.access.list hub.remote.access.revoke
		hub.remote.devices.scan hub.remote.devices.add
		installer.status installer.set installer.credentials.set installer.bulkAdd
		installer.bulk.status installer.checklist
		tools.scan tools.connect tools.close tools.activate tools.speed.start tools.speed.cancel
		handover.receive.start handover.receive.stop handover.receive.open handover.receive.preview
		handover.receive.discard
	`)
	// The installer's site book (internal/app/site.go).
	classify(allow, `
		site.store.snapshot site.store.inspectBackup
		site.customer.save site.customer.delete site.project.save site.project.delete
		site.project.setActive site.device.save site.device.delete site.device.assign
		site.price.save site.price.delete site.model.save site.model.delete
		site.checklist.save site.checklist.delete site.doc.save site.doc.list site.doc.delete
		site.handover.readCode site.handover.build site.handover.delivered site.handover.send
		site.handover.qr site.handover.saveFile site.device.addToComputer
		site.field.check site.field.diagnose site.field.audit site.field.ping site.field.ports
		site.field.trace site.field.wan site.field.connect site.field.clockSync site.field.password
		site.field.network site.field.viewer
	`)
	classify(allow, `
		ai.status ai.settings.get ai.settings.set ai.settings.setMany ai.download ai.files.remove
		ai.detectors.list ai.detectors.addPack ai.detectors.addCancel ai.detectors.test
		ai.detectors.draft ai.detectors.draftDrop ai.detectors.draftTry ai.detectors.draftAdd ai.detectors.export
		ai.market.list ai.market.install ai.cloud.list ai.cloud.service.remove
		ai.detectors.select ai.detectors.remove ai.live.start ai.live.stop ai.live.list ai.watch
		ai.search ai.scan.status ai.scan.list ai.scan.cancel ai.scan.notify ai.appearance.picture
		ai.lab.preview ai.lab.start ai.lab.stop ai.lab.status ai.lab.list ai.lab.cancel
		ai.lab.close ai.lab.result ai.lab.frames ai.lab.picture ai.lab.save
		ai.stats ai.objects.list ai.seen.recent ai.seen.scene ai.counts.adjust
		ai.rules.types ai.violations.list ai.violations.review ai.violations.picture
		ai.plates.search ai.plates.recent ai.plates.log ai.plates.classes.get ai.plates.classes.set
		ai.gates.list ai.gates.set ai.gates.delete ai.gates.rollcall ai.gates.webhook.test
		ai.visits.list ai.visits.update ai.visits.export ai.visits.alerts.get ai.visits.alerts.set
		ai.vehicles.list ai.vehicles.set ai.vehicles.delete ai.vehicles.export ai.vehicles.parse
		ai.pause ai.modules.set ai.background.set
		ai.people.list ai.people.add ai.people.rename ai.people.remove ai.people.face.add
		ai.people.face.remove ai.people.seen ai.people.review ai.people.recent ai.people.learn
		ai.people.actions.set ai.people.actions.test
		flows.list flows.save flows.turn flows.remove flows.runs flows.try flows.speak flows.run flows.send flows.stop flows.picture flows.calls flows.calls.set
		speech.get speech.set speech.voices
		mcp.get mcp.key.remove python.get python.files
	`)
	classify(confirm, `
		devices.exportQr
		hub.pair.start hub.handover.start
		backup.set backup.restore storage.pictures.clear
		backup.connect backup.disconnect offsite.set offsite.delete
		devices.password.change notify.link.start notify.signin.start ai.detectors.addHttp
		speech.key.set mcp.set mcp.key.add python.agree python.install python.try python.repo
		ai.cloud.service.set ai.cloud.checks.set ai.cloud.checks.test
		hub.clients.update hub.cloud.login hub.turn.set handover.receive.apply
		site.store.backup site.store.restore
	`)
	// ai.lab.open takes a stream address or a file under the server's folders
	// (checkPaths).
	// Restoring from a storage is not in the web interface yet.
	// The computer VNVR runs on asks its own user about its cameras.
	classify(deny, `webcams.list phonecam.open phonecam.data phonecam.close`)
	classify(deny, `backup.remoteFiles backup.fetch`)
	classify(allow, `ai.lab.open`)
}

// byHandler are methods whose handler asks for the password (Session.Confirm)
// when a call would send stored passwords, pictures or alerts somewhere new.
var byHandler = map[string]bool{
	"devices.update": true, "installer.bulkAdd": true,
	"notify.config.set": true, "notify.identity.set": true, "ai.gates.set": true,
	"flows.save": true, "flows.turn": true, "flows.run": true, "flows.send": true,
}

// confirmable reports whether the password can be typed for method.
func confirmable(method string) bool {
	return policy[method] == confirm || byHandler[method] ||
		method == "site.handover.build" || method == "hub.config.set" ||
		method == "devices.config.set" || method == "hub.pair.confirm" || method == "site.field.network"
}

// needsConfirm: the parameters make this call one that hands out passwords or
// access. It decodes as the handlers do (keys in any case); a request that
// does not decode is refused by the handler, which reads the same fields.
func needsConfirm(method string, params json.RawMessage) bool {
	switch method {
	case "site.handover.build":
		var p struct {
			WithPassword bool `json:"withPassword"`
		}
		return json.Unmarshal(params, &p) != nil || p.WithPassword
	case "hub.config.set":
		// The role and the relay decide who can reach this server.
		var p rpc.HubConfigSetParams
		return json.Unmarshal(params, &p) != nil || p.Role != nil || p.RelayMode != nil || p.RelayURL != nil
	case "hub.pair.confirm":
		// Saying no is never held back.
		var p rpc.HubPairConfirmParams
		return json.Unmarshal(params, &p) != nil || p.Accept
	case "devices.config.set":
		// After an address change the core signs in at the new address.
		var p struct {
			Section string `json:"section"`
		}
		return json.Unmarshal(params, &p) != nil || p.Section == "network"
	case "site.field.network":
		return true
	}
	return false
}

// webSetting reports whether settings.set may write key from a browser. The
// other keys configure the core and are written by their own methods, which
// check what they are given.
func webSetting(params json.RawMessage) bool {
	var p rpc.SettingsSetParams
	if json.Unmarshal(params, &p) != nil {
		return false
	}
	return strings.HasPrefix(p.Key, "ui.") || p.Key == "audit.retentionDays"
}

var errFolder = rpc.NewError(rpc.CodeInvalid, "This folder is outside the folders of this server")

var errSignInHere = rpc.NewError(rpc.CodeUnsupported, "Sign in to this drive in VNVR on the computer itself")

// checkPaths keeps the folders and files a browser names inside roots: the
// server's own file system is not the browser's to choose from.
func checkPaths(roots []string, method string, params json.RawMessage) error {
	if len(params) == 0 {
		return nil
	}
	// Each is decoded into the types its handler uses: with others, a key
	// given twice (the second null) reads differently here and there.
	var named string
	var err error
	switch method {
	case "backup.connect":
		// Google, Microsoft and Dropbox are signed in to with a browser on the
		// computer VNVR runs on (a loopback redirect), never from elsewhere.
		var p rpc.BackupConnectParams
		if err = json.Unmarshal(params, &p); err == nil && remote.SignsIn(p.Kind) {
			return errSignInHere
		}
	case "recording.config.set":
		var p rpc.RecordingConfigSetParams
		if err = json.Unmarshal(params, &p); err == nil && p.Dir != nil {
			named = *p.Dir
		}
	case "storage.folder.set":
		var p rpc.StorageFolderSetParams
		err = json.Unmarshal(params, &p)
		named = p.Dir
	case "recording.folder.check", "storage.folder.check":
		var p rpc.RecordingFolderCheckParams
		err = json.Unmarshal(params, &p)
		named = p.Dir
	case "backup.set":
		var p rpc.BackupSetParams
		err = json.Unmarshal(params, &p)
		named = p.Config.Folder
	case "backup.inspect", "backup.restore", "ai.detectors.addPack", "ai.detectors.draft", "ai.lab.open":
		var p struct {
			Path string `json:"path"`
		}
		err = json.Unmarshal(params, &p)
		named = p.Path
	case "ai.detectors.export":
		var p rpc.AIModelExportParams
		err = json.Unmarshal(params, &p)
		named = p.Folder
	default:
		return nil
	}
	if err != nil {
		return rpc.NewError(rpc.CodeInvalid, "Invalid parameters")
	}
	if named != "" && !within(roots, named) {
		return errFolder
	}
	return nil
}

// within reports whether path, with every symbolic link resolved, is one of
// roots or inside one. The path need not exist yet.
func within(roots []string, path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	real, ok := resolve(filepath.Clean(path))
	if !ok {
		return false
	}
	for _, r := range roots {
		root, ok := resolve(filepath.Clean(r))
		if !ok {
			continue
		}
		rel, err := filepath.Rel(root, real)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// resolve follows the links of the part of path that exists.
func resolve(path string) (string, bool) {
	rest := ""
	for {
		real, err := filepath.EvalSymlinks(path)
		if err == nil {
			return filepath.Join(real, rest), true
		}
		if !os.IsNotExist(err) {
			return "", false
		}
		// A link that points nowhere could later point anywhere.
		if fi, lerr := os.Lstat(path); lerr == nil && fi.Mode()&fs.ModeSymlink != 0 {
			return "", false
		}
		parent := filepath.Dir(path)
		if parent == path {
			return "", false
		}
		rest = filepath.Join(filepath.Base(path), rest)
		path = parent
	}
}

// Classified reports whether method is in the policy table.
func Classified(method string) bool {
	_, ok := policy[method]
	return ok || method == rpc.MethodHello
}
