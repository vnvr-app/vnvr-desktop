// Command vnvr-core is the VNVR background process: device drivers, go2rtc,
// the vault and the local JSON-RPC server the desktop UI talks to.
//
// On Windows it runs as a service (installed by the app installer) or in the
// foreground from a console; on macOS and Linux it is a normal process.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/vnvr-app/vnvr-desktop/core/internal/background"
	"github.com/vnvr-app/vnvr-desktop/core/internal/keepawake"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/assets"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/gate"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/lab"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/people"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/pipeline"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/plate"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/procattr"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/registry"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/scan"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/stats"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/violations"
	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/audit"
	"github.com/vnvr-app/vnvr-desktop/core/internal/backup"
	"github.com/vnvr-app/vnvr-desktop/core/internal/backup/remote"
	"github.com/vnvr-app/vnvr-desktop/core/internal/discovery"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	_ "github.com/vnvr-app/vnvr-desktop/core/internal/drivers/dahua"
	_ "github.com/vnvr-app/vnvr-desktop/core/internal/drivers/hikvision"
	_ "github.com/vnvr-app/vnvr-desktop/core/internal/drivers/onvif"
	_ "github.com/vnvr-app/vnvr-desktop/core/internal/drivers/rtsp"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ipc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/link"
	"github.com/vnvr-app/vnvr-desktop/core/internal/link/dahuap2p"
	"github.com/vnvr-app/vnvr-desktop/core/internal/logfile"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notices"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
	"github.com/vnvr-app/vnvr-desktop/core/internal/offsite"
	"github.com/vnvr-app/vnvr-desktop/core/internal/phonecam"
	"github.com/vnvr-app/vnvr-desktop/core/internal/picdir"
	"github.com/vnvr-app/vnvr-desktop/core/internal/pictures"
	"github.com/vnvr-app/vnvr-desktop/core/internal/pybox"
	"github.com/vnvr-app/vnvr-desktop/core/internal/recorder"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rtspscale"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
	"github.com/vnvr-app/vnvr-desktop/core/internal/webcam"
)

// version is set at build time: -ldflags "-X main.version=0.1.0".
var version = "0.1.0-dev"

type config struct {
	Service   bool // running as a Windows service
	DataDir   string
	Fake      bool
	PipeName  string
	AllowSIDs []string
	LogLevel  slog.Level
	LogFile   bool   // log to <dataDir>/logs/core.log instead of stderr
	Go2rtc    string // go2rtc binary; empty means stream.DefaultBinary()
	AI        string // vnvr-ai binary; empty means ai.DefaultBinary(), "off" disables
	DevOrigin string // extra allowed browser origin for the media gateway (dev only)
	MediaDir  string // where clips and pictures go; empty means the user's Movies/Videos and Pictures
	Web       webConfig
	// onServer, if set, sees the API server once every method is registered
	// (tests).
	onServer func(*rpc.Server)
	// ready, if set, is called once the server is listening (tests).
	ready func()
	// fileVault is for tests of real mode: they must never touch the user's
	// Keychain, which would stop the run on a password dialog.
	fileVault bool
	// diskFree replaces the measured free space (tests).
	diskFree func(dir string) (free, total uint64, err error)
}

func parseFlags(args []string) (config, error) {
	var c config
	fs := flag.NewFlagSet("vnvr-core", flag.ContinueOnError)
	fs.StringVar(&c.DataDir, "data-dir", "", "data directory (default: the platform's VNVR data directory)")
	fs.BoolVar(&c.Fake, "fake", false, "use fake drivers, discovery and streaming (no devices, no go2rtc)")
	fs.StringVar(&c.PipeName, "pipe", ipc.DefaultPipeName, `Windows named pipe name (\\.\pipe\<name>)`)
	allow := fs.String("allow-sid", "", "comma-separated Windows SIDs allowed on the pipe and token file besides SYSTEM and the service account (the installing user)")
	level := fs.String("log-level", "info", "debug, info, warn or error")
	fs.BoolVar(&c.LogFile, "log-file", false, "log to <data-dir>/logs/core.log (always on when running as a Windows service)")
	fs.StringVar(&c.AI, "ai", "", `path to the vnvr-ai detector (default: next to vnvr-core, else PATH); "off" disables AI`)
	fs.StringVar(&c.Go2rtc, "go2rtc", "", "path to the go2rtc binary (default: next to vnvr-core, else core/third_party/bin/<os>_<arch>)")
	fs.StringVar(&c.DevOrigin, "dev-origin", "", "extra browser origin allowed by the media gateway, e.g. http://localhost:1420 (development only)")
	fs.StringVar(&c.MediaDir, "media-dir", "", "folder for saved clips and pictures (default: VNVR in the user's Movies/Videos and Pictures folders)")
	webFlags := c.Web.register(fs)
	showVersion := fs.Bool("version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	if *showVersion {
		fmt.Println(version)
		os.Exit(0)
	}
	if err := c.LogLevel.UnmarshalText([]byte(*level)); err != nil {
		return c, err
	}
	for _, s := range strings.Split(*allow, ",") {
		if s = strings.TrimSpace(s); s != "" {
			c.AllowSIDs = append(c.AllowSIDs, s)
		}
	}
	if c.DataDir == "" {
		d, err := ipc.DefaultDataDir()
		if err != nil {
			return c, err
		}
		c.DataDir = d
	}
	abs, err := filepath.Abs(c.DataDir)
	if err != nil {
		return c, err
	}
	c.DataDir = abs
	if err := webFlags(); err != nil {
		return c, err
	}
	if c.Web.Addr != "" && c.MediaDir == "" {
		// A server has no Movies folder of a user to put clips in.
		c.MediaDir = filepath.Join(c.DataDir, "media")
	}
	return c, nil
}

// logLevel is the level of the log newLogger made; debug mode changes it.
var logLevel slog.LevelVar

func newLogger(c config) (*slog.Logger, io.Closer, error) {
	logLevel.Set(c.LogLevel)
	var w io.Writer = os.Stderr
	var closer io.Closer = io.NopCloser(nil)
	if c.LogFile {
		dir := filepath.Join(c.DataDir, "logs")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, nil, err
		}
		f, err := logfile.Open(filepath.Join(dir, "core.log"), logfile.DefaultMaxSize, logfile.DefaultKeep)
		if err != nil {
			return nil, nil, err
		}
		w, closer = f, f
	}
	h := slog.NewTextHandler(w, &slog.HandlerOptions{Level: &logLevel})
	l := slog.New(app.NewRedactingHandler(h))
	slog.SetDefault(l)
	return l, closer, nil
}

// errRestart: the core stopped so its supervisor (the app, the macOS
// LaunchAgent, the Windows service manager) starts it again, which applies
// a staged restore.
var errRestart = errors.New("restarting to apply a restore")

// run serves until ctx is canceled.
func run(ctx context.Context, c config, log *slog.Logger) error {
	if err := os.MkdirAll(c.DataDir, 0o700); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var restart atomic.Bool
	diskFree := recorder.DiskFree
	if c.diskFree != nil {
		diskFree = c.diskFree
	}
	// --fake (tests, UI development) keeps secrets in a file vault under the
	// data folder: the macOS Keychain would ask for the login password for
	// every new test binary.
	vo := vault.Options{Dir: filepath.Join(c.DataDir, "vault")}
	var v vault.Vault
	var err error
	if c.Fake || c.fileVault {
		v, err = vault.OpenFileVault(vo)
	} else {
		v, err = vault.Open(vo)
	}
	if err != nil {
		return fmt.Errorf("open vault: %w", err)
	}
	eventDir := filepath.Join(c.DataDir, "events")
	// A restore staged before the last stop replaces the data now, before
	// the store opens.
	if ap := backup.ApplyPending(c.DataDir, "core.db", eventDir, v, time.Now()); ap != nil {
		if ap.Error != "" {
			log.Error("restore failed; the data is unchanged", "err", ap.Error)
		} else {
			log.Info("restored a backup", "machine", ap.Manifest.Machine, "created", ap.Manifest.Created, "previous", ap.Previous)
		}
	}
	st, err := store.OpenSQLite(ctx, filepath.Join(c.DataDir, "core.db"))
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()
	if err := st.Seal(ctx, v); err != nil {
		log.Error("the encrypted settings (AI and scenarios) cannot be read", "err", err)
	}

	var streamReplaced atomic.Pointer[func(string)] // set once the app exists
	var media stream.MSESource                      // remote access reads go2rtc's MSE output
	// Pictures stay in the data directory unless the user chose a folder.
	pics := picdir.New(ctx, picdir.Options{Store: st, Default: c.DataDir, Login: app.PicturesLogin(v), Logger: log})
	go pics.Run(ctx)
	deps := app.Deps{Vault: v, Store: st, Logger: log, MediaDir: c.MediaDir, EventDir: eventDir, Pictures: pics, Version: version}
	deps.SiteDir = filepath.Join(c.DataDir, "site")
	deps.CallDir = filepath.Join(c.DataDir, "calls")
	deps.Python = &pybox.Box{Dir: filepath.Join(c.DataDir, "python")}
	setDebug := func(on bool) {
		if on {
			logLevel.Set(min(slog.LevelDebug, c.LogLevel))
		} else {
			logLevel.Set(c.LogLevel)
		}
	}
	deps.SetDebug = setDebug
	if c.Fake {
		deps.Drivers = fakes.DefaultRegistry()
		deps.Scan = fakes.Scan
		deps.ScanHosts = fakes.ScanHosts
		deps.Activate = fakes.Activate
		deps.Knock = fakes.Knock
		deps.Streams = fakes.NewManager()
		deps.Gateway = fakes.NewGateway()
		log.Warn("running with fake drivers, discovery and streaming")
	} else {
		sidecar := stream.NewSidecar(stream.Options{Binary: c.Go2rtc, Logger: log})
		sidecar.WatchStalls(app.LiveStream, func(name string) {
			if f := streamReplaced.Load(); f != nil {
				(*f)(name)
			}
		})
		gw, err := stream.NewGateway(sidecar, stream.GatewayOptions{DevOrigin: c.DevOrigin, Logger: log})
		if err != nil {
			return fmt.Errorf("start media gateway: %w", err)
		}
		defer func() {
			sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = gw.Shutdown(sctx)
		}()
		deps.Drivers = app.GlobalRegistry()
		if cams, err := webcam.New(labFFmpeg(""), webcam.Options{Logger: log}); err != nil {
			log.Warn("webcams are not available", "err", err)
		} else if cams != nil {
			defer cams.Close()
			drivers.Register(webcam.Driver{S: cams})
			deps.Webcams = cams
		}
		if phones, err := phonecam.New(webcam.Options{Logger: log}); err != nil {
			log.Warn("phones cannot be used as cameras", "err", err)
		} else {
			defer phones.Close()
			drivers.Register(phonecam.Driver{P: phones})
			deps.Phones = phones
		}
		deps.Scan = func(ctx context.Context, d time.Duration) ([]model.Found, error) {
			return discovery.Scan(ctx, discovery.Options{Timeout: d})
		}
		deps.ScanHosts = func(ctx context.Context, d time.Duration) ([]model.Host, error) {
			return discovery.ScanHosts(ctx, discovery.HostOptions{Timeout: d})
		}
		deps.Streams = sidecar
		deps.SetDebug = func(on bool) { setDebug(on); sidecar.SetDebug(on) }
		deps.Gateway = gw
		media = sidecar
		speed := rtspscale.New(log)
		defer speed.Close()
		deps.Speed = speed
		// Vendor P2P/cloud services. Each is
		// optional: the user chooses per device in Add device.
		links := &link.Registry{}
		p2p := dahuap2p.New(log)
		p2p.RememberIn(filepath.Join(c.DataDir, "p2p-ways.json"))
		links.Register(p2p)
		defer links.Close()
		go p2p.WatchNetwork(ctx.Done())
		deps.Links = links
		log.Info("media gateway listening", "addr", gw.Addr())
	}

	if err := deps.Streams.Start(ctx); err != nil {
		return fmt.Errorf("start streaming: %w", err)
	}
	defer deps.Streams.Stop()

	icfg := ipc.Config{DataDir: c.DataDir, PipeName: c.PipeName, AllowSIDs: c.AllowSIDs}
	token, err := ipc.WriteToken(icfg)
	if err != nil {
		return fmt.Errorf("write token: %w", err)
	}
	defer ipc.RemoveToken(icfg)

	srv := rpc.NewServer(rpc.ServerOptions{Token: token, CoreVersion: version, Role: "standalone", Logger: log})
	auditLog := audit.New(audit.Options{Store: st, Vault: v, Logger: log,
		Notify: func(e audit.Entry) { srv.Notify(audit.NotifyNew, e) }})
	go auditLog.Run(ctx)
	deps.Audit = auditLog.Record
	a := app.New(deps)
	a.Register(srv)
	replaced := a.StreamReplaced
	streamReplaced.Store(&replaced)
	var conds []*notices.Condition
	var off *offsite.Service
	var viewers atomic.Pointer[hub.Service]
	{
		bk := &backup.Service{Store: st, Vault: v, DataDir: c.DataDir, Logger: log,
			Source: backup.Source{DB: st.DB(), Schema: store.LatestSchema(), Version: version, Machine: machineName(),
				TempDir: filepath.Join(c.DataDir, "tmp"), EventDir: eventDir, Folders: pics, SiteDir: deps.SiteDir, Secrets: backupSecrets(st, v)}}
		restored := backup.TakeApplied(c.DataDir)
		if restored != nil {
			d := map[string]any{"machine": restored.Manifest.Machine, "created": restored.Manifest.Created, "ok": restored.Error == ""}
			if restored.Error != "" {
				d["error"] = restored.Error
			}
			auditLog.Record(ctx, rpc.Actor{Kind: rpc.ActorSystem}, audit.KindBackupRestored, restored.Manifest.Machine, d)
		}
		bk.OnSignInFail = func(k remote.Kind, err error) {
			srv.Notify(rpc.NotifyBackupSignInFail, rpc.BackupSignInFail{Kind: k, Error: err.Error()})
		}
		bk.OnSignedIn = func(k remote.Kind, account string) {
			auditLog.Record(ctx, rpc.Actor{Kind: rpc.ActorSystem}, audit.KindBackupConfig, string(k),
				map[string]any{"drive": string(k), "action": "connect", "account": account})
		}
		a.SetBackup(&app.BackupHost{Service: bk, Restored: restored, Restart: func() { restart.Store(true); cancel() }})
		go bk.Loop(ctx)
		off = offsite.New(offsite.Options{Store: st, DB: st.DB(), Vault: v, Machine: machineName(), DataDir: c.DataDir, Logger: log,
			Open: bk.Objects, Install: bk.InstallID, Cameras: a.OffsiteCameras, DiskFree: diskFree, OnChange: a.NotifyOffsite,
			Watched: watched(&viewers)})
		a.SetOffsite(off)
		signedIn := bk.OnSignedIn
		bk.OnSignedIn = func(k remote.Kind, account string) { signedIn(k, account); off.Reconnected() }
		conds = append(conds, &notices.Condition{
			Key: notices.KindOffsiteFailed, Kind: notices.KindOffsiteFailed, Level: rpc.LevelWarn, Link: "settings/backup",
			Check: func(ctx context.Context) (bool, map[string]string) {
				state, msg := off.Trouble(ctx)
				return state != "", map[string]string{"state": state, "error": msg}
			},
		})
		// Three failed backups in a row: the user should know.
		conds = append(conds, &notices.Condition{
			Key: notices.KindBackupFailed, Kind: notices.KindBackupFailed, Level: rpc.LevelWarn, Link: "settings/backup",
			Check: func(ctx context.Context) (bool, map[string]string) {
				st := bk.Status(ctx)
				if st.Failures >= 3 {
					return true, map[string]string{"error": st.LastError}
				}
				msg, bad := bk.DriveFailing(ctx)
				return bad, map[string]string{"error": msg}
			},
		})
	}
	// The notification center (docs/reference/local-rpc.md, notifications.*).
	inbox := notices.New(st, srv.Notify, log)
	inbox.Register(srv)
	a.SetNotices(inbox.Raise)
	hubWatch := inbox.HubTracker()
	srv.Handle(rpc.MethodSystemInfo, systemInfo(deps.Streams, a.CanDrawBoxes))
	defer a.Close()
	if err := a.Start(ctx); err != nil {
		return fmt.Errorf("start events: %w", err)
	}
	installation := startCloud(ctx, c, srv, log)
	transcoder := stream.NewTranscoder(labFFmpeg(""), log)
	a.SetTranscoder(transcoder)
	remote, err := startHub(ctx, hubDeps{cloud: installation, srv: srv, notify: hubWatch.Wrap(srv.Notify), app: a, vault: v, store: st, log: log, media: media, gateway: deps.Gateway, transcoder: transcoder, version: version,
		audit: auditLog, installer: a.InstallerMode, handedOver: a.HandedOver})
	if err != nil {
		return fmt.Errorf("start remote access: %w", err)
	}
	defer remote.Close()
	viewers.Store(remote)
	a.SetFFmpeg(labFFmpeg(""))
	// The folders below are written by the event and AI code; what they take
	// is shown, and cleared, in Settings.
	a.SetPictures(&pictures.Store{DB: st.DB(), EventDir: eventDir, ObjectDir: filepath.Join(c.DataDir, "ai-objects"),
		PlateDir: filepath.Join(c.DataDir, "ai-plates"), ViolationDir: filepath.Join(c.DataDir, "violations"), ScanDir: filepath.Join(c.DataDir, "ai-scan"), Folders: pics})
	defer a.StartFlows(ctx, nil)()
	defer a.StartMCP(ctx)()
	if c.AI != "off" {
		bin := c.AI
		if bin == "" {
			bin = ai.DefaultBinary()
		}
		opts := ai.Options{Binary: bin, Store: st, Streams: a.AIStreams(), EventDir: deps.EventDir, Folders: pics, Notify: a.NotifyEvent, Logger: log, OnChange: a.NotifyAIStatus,
			Objects: a.RecordObject, Violation: a.RecordViolation, People: a.People, Person: a.RecordPerson, Away: a.Away, Tracks: a.LiveTracks, Appear: a.FlowAppear, Plates: a.FlowTracks}
		// A server has no app window to be closed: its AI always runs.
		if c.Web.Addr == "" {
			a.SetLocalClients(srv.LocalClients)
		}
		// Model packs and HTTP plugins (docs/reference/ai-detectors.md); vnvr-ai
		// checks each before it is added.
		var runtimeArgs func() []string
		reg := &registry.Registry{Dir: filepath.Join(c.DataDir, "ai"), Store: st, AppVersion: version}
		if bin != "" {
			reg.Check = sidecarChecker(bin, func() []string {
				if runtimeArgs != nil {
					return runtimeArgs()
				}
				return nil
			})
		}
		opts.Models = app.ResolveModels(reg)
		a.SetAIRegistry(reg)
		// Models and ONNX Runtime ship next to vnvr-ai in development and
		// may in future installers; otherwise they are fetched into the data
		// directory the first time a camera turns AI on.
		if bin != "" && !assets.Bundled(filepath.Dir(bin)) {
			in := &assets.Installer{Dir: filepath.Join(c.DataDir, "ai")}
			files := &aiFiles{in: in, ctx: ctx, log: log}
			in.OnChange = func(p assets.Progress) { a.NotifyAIDownload(rpc.AIDownload(p)) }
			opts.Assets = func() ([]string, bool) {
				if in.Ready() {
					return in.Args(), true
				}
				return nil, false
			}
			runtimeArgs = func() []string {
				if in.Ready() {
					return in.Args()
				}
				return nil
			}
			a.SetAIAssets(files)
		}
		m := ai.New(opts)
		if err := m.Start(ctx); err != nil {
			return fmt.Errorf("start ai: %w", err)
		}
		defer m.Stop()
		a.SetAI(m)
		// Questions about a picture to cloud AI services the user added.
		defer a.StartCloudAI(ctx, nil, 0)()
		// Searching recordings.
		if sq, ok := any(st).(interface{ DB() *sql.DB }); ok {
			sc := scan.New(scan.Options{DB: sq.DB(), Footage: a.Footage(), Analyser: m, Plate: a.RecordScanPlate,
				PictureDir: filepath.Join(c.DataDir, "ai-scan"), Folders: pics, Notify: a.NotifyScan, Logger: log})
			if err := sc.Start(ctx); err != nil {
				return fmt.Errorf("start ai scan: %w", err)
			}
			defer sc.Stop()
			a.SetScanner(sc)
			// Objects and counts.
			a.SetStats(&stats.Store{DB: sq.DB(), ThumbDir: filepath.Join(c.DataDir, "ai-objects"), Folders: pics})
			// Rule violations.
			a.SetViolations(&violations.Store{DB: sq.DB(), Dir: filepath.Join(c.DataDir, "violations"), Folders: pics})
			// Licence plates.
			a.SetPlates(&plate.Store{DB: sq.DB(), Dir: filepath.Join(c.DataDir, "ai-plates"), Folders: pics})
			// The vehicle log of gates and car parks.
			a.SetGates(&gate.Store{DB: sq.DB()})
			// Enrolled people.
			a.SetPeople(&people.Store{DB: sq.DB(), Vault: v}, m)
			m.Changed()
		}
		// The AI video lab: videos and results in a
		// temporary folder for this session only.
		if ff := labFFmpeg(bin); ff != "" {
			lm := lab.New(lab.Options{Dir: labDir(c.DataDir), Media: &lab.FFmpeg{Path: ff}, Analyser: m, Notify: a.NotifyLab, Logger: log,
				Engine: func() (string, string) { st := m.Status(); return st.Provider, st.Model }})
			if err := lm.Start(); err != nil {
				log.Warn("ai lab unavailable", "err", err)
			} else {
				defer lm.Stop()
				a.SetLab(lm)
			}
		}
		conds = append(conds, &notices.Condition{
			Key: notices.KindAIFailed, Kind: notices.KindAIFailed, Level: rpc.LevelError, Link: "ai", For: time.Minute,
			Check: func(context.Context) (bool, map[string]string) {
				st := m.Status()
				return st.Error != "", map[string]string{"error": st.Error}
			},
		})
	}

	if sq, ok := any(st).(recorder.Store); ok {
		awake := keepawake.New(log)
		rec := recorder.New(recorder.Options{Store: sq, Streams: a.RecorderStreams(), DefaultDir: defaultRecordingDir(c.MediaDir), Logger: log, DiskFree: diskFree, Awake: awake.Set, Login: app.RecordingLogin(v)})
		if err := rec.Start(ctx); err != nil {
			return fmt.Errorf("start recorder: %w", err)
		}
		defer rec.Stop()
		a.SetRecorder(rec)
		conds = append(conds, &notices.Condition{
			Key: notices.KindRecordingPaused, Kind: notices.KindRecordingPaused, Level: rpc.LevelWarn, Link: "settings/recording",
			Check: func(ctx context.Context) (bool, map[string]string) {
				// Only while recording on this computer is on: the disk
				// check runs either way.
				if c, err := rec.GetConfig(ctx); err != nil || !c.Enabled {
					return false, nil
				}
				d, err := rec.Disk(ctx)
				return err == nil && d.Paused, nil
			},
		})
		away := "" // the folder last said to be away
		conds = append(conds, &notices.Condition{
			Key: notices.KindRecordingOffline, Kind: notices.KindRecordingOffline, Level: rpc.LevelWarn, Link: "settings/recording",
			Check: func(ctx context.Context) (bool, map[string]string) {
				c, err := rec.GetConfig(ctx)
				if err != nil || !c.Enabled {
					away = ""
					return false, nil
				}
				d, err := rec.Disk(ctx)
				if err != nil {
					return away != "", map[string]string{"folder": c.Dir}
				}
				if d.Offline {
					away = c.Dir
				} else if away != "" {
					if away == c.Dir {
						inbox.Raise(store.Notice{Kind: notices.KindRecordingOnline, Level: rpc.LevelInfo, Link: "settings/recording",
							Params: map[string]string{"folder": c.Dir}})
					}
					away = ""
				}
				return d.Offline, map[string]string{"folder": c.Dir, "fallback": d.Fallback}
			},
		})
		a.SetRecordingHost(backgroundRunner(c), awake.On)
		a.SyncBackground(ctx)
	}

	offDone := make(chan struct{})
	offCtx, stopOff := context.WithCancel(ctx)
	go func() { defer close(offDone); off.Run(offCtx) }()
	defer func() { stopOff(); <-offDone }()

	conds = append(conds, &notices.Condition{
		Key: notices.KindRelayLost, Kind: notices.KindRelayLost, Level: rpc.LevelWarn, Link: "hub", For: 2 * time.Minute,
		Check: hubWatch.RelayLost,
	})
	go inbox.Watcher(conds...).Run(ctx, 20*time.Second)
	defer a.StartOutages(ctx, machineName())()

	// Last, so every handler registered above is wrapped.
	auditLog.Register(srv, audit.ExportDir(c.MediaDir))
	auditLog.Instrument(srv, st)

	if c.onServer != nil {
		c.onServer(srv)
	}

	stopWeb, err := startWeb(c, log, srv, deps.Gateway, auditLog)
	if err != nil {
		return err
	}
	defer stopWeb()

	l, err := ipc.Listen(icfg)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(l) }()
	log.Info("vnvr-core ready", "version", version, "addr", icfg.Address(), "dataDir", c.DataDir)
	if c.ready != nil {
		c.ready()
	}

	select {
	case <-ctx.Done():
	case err = <-errc:
	}
	srv.Close()
	log.Info("vnvr-core stopped")
	if restart.Load() {
		return errRestart
	}
	return err
}

// watched reports whether somebody is viewing from outside. The uploader
// asks for every few kilobytes, so the answer is kept for two seconds.
func watched(svc *atomic.Pointer[hub.Service]) func() bool {
	var at atomic.Int64
	var is atomic.Bool
	return func() bool {
		now := time.Now().UnixMilli()
		if last := at.Load(); now-last > 2000 && at.CompareAndSwap(last, now) {
			h := svc.Load()
			is.Store(h != nil && h.Viewers())
		}
		return is.Load()
	}
}

// machineName names this computer in backup file names and manifests.
func machineName() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "computer"
	}
	return strings.TrimSuffix(strings.TrimSuffix(h, ".local"), ".lan")
}

// backupSecrets returns the vault entries a restored database needs: the
// device logins, the tokens and sign-ins messages are sent with, and the key
// of the installer's site book. The Hub identity stays with the computer, and the audit anchor follows the restored log.
func backupSecrets(st *store.SQLite, v vault.Vault) func(context.Context) (map[string][]byte, error) {
	return func(ctx context.Context) (map[string][]byte, error) {
		out := map[string][]byte{}
		ds, err := st.ListDevices(ctx)
		if err != nil {
			return nil, err
		}
		keys := append(notify.SecretKeys(ctx, st), notify.WebhookURLKey, notify.WebhookSecretKey, people.VaultKey, store.SealKey, backup.SiteVaultKey, offsite.VaultKeys)
		for _, d := range ds {
			keys = append(keys, "device/"+d.ID)
		}
		for _, k := range keys {
			if b, err := v.Get(k); err == nil {
				out[k] = b
			}
		}
		return out, nil
	}
}

func main() {
	// `vnvr-core service install|uninstall|stop` is run by the Windows installer.
	if len(os.Args) > 1 && os.Args[1] == "service" {
		os.Exit(serviceCommand(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "web-reset" {
		os.Exit(webReset(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "uninstall-ping" {
		uninstallPing()
		return
	}
	c, err := parseFlags(os.Args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := runPlatform(c); err != nil {
		fmt.Fprintln(os.Stderr, "vnvr-core:", err)
		os.Exit(1)
	}
}

// aiFiles adapts assets.Installer to app.AIAssets.
type aiFiles struct {
	in  *assets.Installer
	ctx context.Context
	log *slog.Logger
}

func (f *aiFiles) Ready() bool     { return f.in.Ready() }
func (f *aiFiles) Supported() bool { return f.in.Supported() }
func (f *aiFiles) Progress() rpc.AIDownload {
	return rpc.AIDownload(f.in.Progress())
}
func (f *aiFiles) Remove() error { return f.in.Remove() }
func (f *aiFiles) Install() {
	f.log.Info("ai: downloading models and ONNX Runtime")
	f.in.Start(f.ctx)
}

// defaultRecordingDir is VNVR/Recordings in the user's Movies (macOS) or
// Videos folder, next to saved clips, until the user picks another folder.
func defaultRecordingDir(mediaDir string) string {
	if mediaDir != "" {
		return filepath.Join(mediaDir, "Recordings")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "VNVR", "Recordings")
	}
	sub := "Videos"
	if runtime.GOOS == "darwin" {
		sub = "Movies"
	}
	return filepath.Join(home, sub, "VNVR", "Recordings")
}

// backgroundRunner keeps the core running while recording on this computer
// is on: the Windows service already does; on macOS a LaunchAgent starts it
// at login (only for a core inside VNVR.app); elsewhere only the flag that
// asks the app to leave it running.
func backgroundRunner(c config) background.Runner {
	// A server with the web interface is kept running by its supervisor.
	if c.Service || c.Web.Addr != "" {
		return background.Service{}
	}
	if runtime.GOOS == "darwin" {
		if home, err := os.UserHomeDir(); err == nil {
			exe, _ := os.Executable()
			args := []string{exe, "--data-dir", c.DataDir, "--log-file"}
			if c.MediaDir != "" {
				args = append(args, "--media-dir", c.MediaDir)
			}
			return background.LaunchAgent{Label: "app.vnvr.core", Dir: filepath.Join(home, "Library", "LaunchAgents"), Args: args, DataDir: c.DataDir}
		}
	}
	return background.FlagOnly{DataDir: c.DataDir}
}

// systemInfo answers system.info: the core's version and, when the streams
// come from a go2rtc sidecar, the version it reports.
func systemInfo(streams any, boxes func() bool) rpc.Handler {
	type versioned interface {
		Version(ctx context.Context) (string, error)
	}
	return func(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
		info := rpc.SystemInfo{CoreVersion: version, ClipBoxes: boxes()}
		if v, ok := streams.(versioned); ok {
			vctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			info.Go2rtcVersion, _ = v.Version(vctx)
		}
		return info, nil
	}
}

// sidecarChecker runs vnvr-ai -check-pack/-check-http and reads the one
// JSON line it prints (docs/reference/ai-detectors.md).
func sidecarChecker(bin string, extra func() []string) registry.Checker {
	return func(ctx context.Context, flag, arg string) (registry.CheckResult, error) {
		args := append(append([]string{}, extra()...), flag, arg)
		cmd := exec.CommandContext(ctx, bin, args...)
		procattr.Hide(cmd)
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		runErr := cmd.Run()
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		var res registry.CheckResult
		if len(lines) > 0 && json.Unmarshal([]byte(lines[len(lines)-1]), &res) == nil && (res.OK || res.Error != "") {
			return res, nil
		}
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		msg := strings.TrimSpace(errb.String())
		if i := strings.LastIndexByte(msg, '\n'); i >= 0 {
			msg = msg[i+1:]
		}
		if msg == "" && runErr != nil {
			msg = runErr.Error()
		}
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return registry.CheckResult{OK: false, Error: msg}, nil
	}
}

// labFFmpeg is the ffmpeg the AI video lab uses: the one shipped next to
// vnvr-ai, else the one vnvr-ai itself would find.
func labFFmpeg(aiBin string) string {
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if aiBin != "" {
		p := filepath.Join(filepath.Dir(aiBin), name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	p, err := pipeline.FindFFmpeg()
	if err != nil {
		return ""
	}
	return p
}

// labDir is the lab's temporary folder, one per data directory so two cores
// on one machine (development) do not empty each other's.
func labDir(dataDir string) string {
	h := sha256.Sum256([]byte(dataDir))
	return filepath.Join(os.TempDir(), "vnvr-lab-"+hex.EncodeToString(h[:4]))
}
