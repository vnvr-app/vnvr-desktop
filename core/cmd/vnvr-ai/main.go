// Command vnvr-ai is VNVR's detection sidecar.
// vnvr-core starts it, hands it a secret in VNVR_AI_TOKEN, and streams each
// AI-enabled channel's sub stream to it; it answers with person and vehicle
// appearances and their pictures. A crash here never takes Live down.
//
// It needs three things next to it (or given by flags): ONNX Runtime's shared
// library, the models listed in models/manifest.json, and ffmpeg (an LGPL
// build in releases). scripts/fetch-ai fetches the first two for development.
//
//	vnvr-ai -listen 127.0.0.1:0            serve vnvr-core (prints "listening <addr>")
//	vnvr-ai -file clip.mp4 [-out dir]      analyse a file and print what it finds
//	vnvr-ai -file clip.mp4 -plates -plates-out dir   also read plates, dump crops and reads
//	vnvr-ai -detector det.json ...         use a model pack or HTTP plugin instead of YOLOX
//	vnvr-ai -check-pack dir                check a model pack, print one JSON line
//	vnvr-ai -check-http plugin.json        check an HTTP plugin, print one JSON line
//
// Detectors other than the built-in YOLOX are described in
// docs/reference/ai-detectors.md.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/assets"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/face"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/ort"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/pipeline"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/rules"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/server"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

// Model files, as named in models/manifest.json.
const (
	modelTiny = "yolox_tiny.onnx"
	modelNano = "yolox_nano.onnx"
)

// Larger YOLOX exports from the same release (Apache-2.0), 640x640 input.
// They are not in the manifest: only for measuring on test videos
// (-model s, m or x with the file in -models).
var bigModels = map[string]string{"s": "yolox_s.onnx", "m": "yolox_m.onnx", "x": "yolox_x.onnx"}

func main() {
	var (
		listen   = flag.String("listen", "127.0.0.1:0", "address to listen on (loopback only)")
		models   = flag.String("models", "", "folder with the .onnx models (default: next to the executable, then core/third_party/models)")
		ortLib   = flag.String("ort", os.Getenv("VNVR_ORT_LIB"), "ONNX Runtime shared library (default: next to the executable, then core/third_party/bin/<os>_<arch>)")
		ffmpeg   = flag.String("ffmpeg", "", "ffmpeg executable (default: next to the executable, then core/third_party/bin, then PATH)")
		model    = flag.String("model", "auto", "detector: auto, tiny or nano (auto: tiny with an accelerator, else nano); s, m or x for tests")
		tiles    = flag.String("tiles", "", "also detect on a grid of overlapping tiles, e.g. 2x2 (-file; tests only)")
		focus    = flag.Bool("focus", true, "also detect in the region around a channel's counting lines (pipeline.Engine.Focus)")
		near     = flag.Float64("near", 0, "tracker distance match, in box sides (-file; 0: default, <0: off)")
		legacy   = flag.Bool("legacy-count", false, "count without the rules of 2026-12-21 (riders, short crossings) (-file; to compare)")
		maxSide  = flag.Int("maxside", pipeline.MaxSide, "long side of decoded frames (-file; tests only)")
		accel    = flag.Bool("accel", true, "use the platform's accelerator (CoreML) when available")
		hw       = flag.Bool("hwdecode", true, "decode video with the GPU when available")
		threads  = flag.Int("threads", 1, "CPU threads per inference")
		file     = flag.String("file", "", "analyse this video file instead of serving")
		fps      = flag.Int("fps", 5, "frames analysed per second (-file)")
		out      = flag.String("out", "", "write event pictures here (-file)")
		realtime = flag.Bool("realtime", false, "read -file at its own speed, like a live stream (for CPU measurements)")
		tracksF  = flag.String("tracks", "", "write every analysed frame's tracks to this JSON-lines file (-file; for scripts/ai-overlay.py)")
		filterF  = flag.String("filter", "", "JSON file with a channel filter (classes, sensitivity, zones and counting lines) applied to -file")
		verbose  = flag.Bool("v", false, "debug logging")
		platesF  = flag.Bool("plates", false, "read licence plates of vehicles (-file; frames decoded up to 1920 px)")
		plateOut = flag.String("plates-out", "", "write every track's plate crop and reads here (-file -plates)")
		plateDet = flag.String("plate-det", "", "plate detector file in the models folder (default: "+modelPlateDet+"; bench only)")
		detFile  = flag.String("detector", "", "detector file ({\"type\":\"pack\",...} or {\"type\":\"http\",...}) used instead of the built-in model")
		chkPack  = flag.String("check-pack", "", "check the model pack in this folder, print one JSON line and exit")
		chkHTTP  = flag.String("check-http", "", "check the HTTP plugin in this settings file, print one JSON line and exit")
	)
	flag.Parse()
	plateDetFile = *plateDet
	if *maxSide > 0 {
		pipeline.DecodeSide = *maxSide
	}
	if *chkPack != "" {
		os.Exit(printCheck(checkPack(*chkPack, *ortLib, *accel, *threads)))
	}
	if *chkHTTP != "" {
		os.Exit(printCheck(checkHTTP(*chkHTTP)))
	}
	lvl := slog.LevelInfo
	if *verbose {
		lvl = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: lvl}))

	var (
		eng     *pipeline.Engine
		info    setupInfo
		cleanup func()
		err     error
	)
	if *detFile != "" {
		eng, info, cleanup, err = setupDetector(*detFile, *ortLib, *accel, *threads)
	} else {
		eng, info, cleanup, err = setup(*models, *ortLib, *model, *accel, *threads)
	}
	if err != nil {
		log.Error("vnvr-ai cannot start", "err", err)
		os.Exit(2)
	}
	defer cleanup()
	eng.Focus = *focus
	ff := *ffmpeg
	if ff == "" {
		if p, err := pipeline.FindFFmpeg(); err == nil {
			ff = p
		}
	}
	hwaccel := ""
	if *hw {
		hwaccel = pipeline.HWAccel()
	}
	log.Info("vnvr-ai ready", "onnxruntime", info.version, "model", info.model, "provider", info.provider, "plates", info.plateModel, "faces", info.faces != nil, "ffmpeg", ff != "", "hwaccel", hwaccel)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *file != "" {
		if ff == "" {
			log.Error("ffmpeg not found")
			os.Exit(2)
		}
		var filter *zone.Filter
		var specs []rules.Spec // "rules" next to the filter's fields
		if *filterF != "" {
			var fx struct {
				zone.Filter
				Rules []rules.Spec `json:"rules"`
			}
			b, err := os.ReadFile(*filterF)
			if err == nil {
				err = json.Unmarshal(b, &fx)
				filter = &fx.Filter
			}
			if err == nil {
				filter.Zones, err = zone.NormalizeZones(filter.Zones)
			}
			if err == nil {
				specs, err = rules.Normalize(fx.Rules, filter.Zones)
			}
			if err != nil {
				log.Error("filter", "err", err)
				os.Exit(2)
			}
		}
		if *legacy {
			eng.Count.RiderSpeed, eng.Count.Pair, eng.Count.CrossDuration = -1, -1, -1
		}
		eng.Near = float32(*near)
		if err := wrapDetector(eng, *tiles); err != nil {
			log.Error("tiles", "err", err)
			os.Exit(2)
		}
		if *tracksF != "" {
			tf, err := os.Create(*tracksF)
			if err != nil {
				log.Error("tracks", "err", err)
				os.Exit(2)
			}
			defer tf.Close()
			bw := bufio.NewWriter(tf)
			defer bw.Flush()
			te := json.NewEncoder(bw)
			eng.Debug = func(f pipeline.DebugFrame) { _ = te.Encode(f) }
		}
		if *platesF && eng.Plates == nil {
			log.Error("plate models not found (run scripts/fetch-ai)")
			os.Exit(2)
		}
		if *plateOut != "" {
			dump, closeDump, err := plateDump(*plateOut)
			if err != nil {
				log.Error("plates-out", "err", err)
				os.Exit(2)
			}
			defer closeDump()
			eng.PlateDebug = dump
		}
		if err := analyseFile(ctx, eng, ff, hwaccel, *file, *fps, *out, *realtime, filter, specs, *platesF); err != nil {
			log.Error("analysis failed", "err", err)
			os.Exit(1)
		}
		return
	}

	token := os.Getenv(proto.TokenEnv)
	if token == "" {
		log.Error(proto.TokenEnv + " is not set")
		os.Exit(2)
	}
	host, _, err := net.SplitHostPort(*listen)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		log.Error("listen address must be loopback", "addr", *listen)
		os.Exit(2)
	}
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Error("listen failed", "err", err)
		os.Exit(2)
	}
	fmt.Printf("listening %s\n", ln.Addr())
	srv := &server.Server{Token: token, Engine: eng, FFmpeg: ff, HWAccel: hwaccel, Provider: info.provider, Model: info.model, PlateModel: info.plateModel, Logger: log}
	if info.faces != nil {
		srv.FaceModel, srv.Embed = face.ModelName, info.faces.embed
	}
	// The core holds our stdin; when it dies without stopping us, stdin
	// closes and we leave instead of lingering.
	go func() {
		var b [1]byte
		for {
			if _, err := os.Stdin.Read(b[:]); err != nil {
				stop()
				return
			}
		}
	}()
	if err := srv.Serve(ctx, ln); err != nil {
		log.Error("serve failed", "err", err)
		os.Exit(1)
	}
}

// wrapDetector makes the engine detect on tiles (-tiles CxR) as well as on
// the whole frame.
func wrapDetector(eng *pipeline.Engine, tiles string) error {
	if tiles == "" {
		return nil
	}
	var c, r int
	if _, err := fmt.Sscanf(tiles, "%dx%d", &c, &r); err != nil || c < 1 || r < 1 {
		return fmt.Errorf("-tiles %q: want CxR", tiles)
	}
	regions := pipeline.Grid(c, r, 0.2)
	inner := eng.NewDetector
	eng.NewDetector = func() pipeline.Detector {
		return &pipeline.Tiled{Inner: inner(), Regions: regions, Whole: true}
	}
	return nil
}

type setupInfo struct {
	version, model, provider, plateModel string
	faces                                *faces // nil: no face models
}

// ortModel adapts an ONNX Runtime session to vision.Model.
type ortModel struct{ s *ort.Session }

func (m ortModel) Run(shape []int64, data []float32) ([][]float32, error) {
	_, out, err := m.RunShaped(shape, data)
	return out, err
}

// RunShaped also returns the output shapes (detector.ShapedModel).
func (m ortModel) RunShaped(shape []int64, data []float32) ([][]int64, [][]float32, error) {
	out, err := m.s.Run(ort.Tensor{Shape: shape, Data: data})
	if err != nil {
		return nil, nil, err
	}
	shapes := make([][]int64, len(out))
	res := make([][]float32, len(out))
	for i, t := range out {
		shapes[i], res[i] = t.Shape, t.Data
	}
	return shapes, res, nil
}

// loadRuntime finds and loads ONNX Runtime the same way for every path that
// runs a model.
func loadRuntime(lib string) (*ort.Runtime, error) {
	if lib == "" {
		lib = findLib(ortLibName(), filepath.Join("core", "third_party", "bin", runtime.GOOS+"_"+runtime.GOARCH))
	}
	if lib == "" {
		return nil, errors.New("ONNX Runtime library not found (run scripts/fetch-ai or pass -ort)")
	}
	return ort.Load(lib)
}

func setup(modelsDir, lib, which string, accel bool, threads int) (*pipeline.Engine, setupInfo, func(), error) {
	var info setupInfo
	if modelsDir == "" {
		if p := findNear(modelNano, filepath.Join("core", "third_party", "models")); p != "" {
			modelsDir = filepath.Dir(p)
		}
	}
	rt, err := loadRuntime(lib)
	if err != nil {
		return nil, info, nil, err
	}
	info.version = rt.Version()
	useAccel := accel && rt.HasCoreML()
	name, size := modelNano, 416
	switch which {
	case "s", "m", "x":
		name, size = bigModels[which], 640
	case "tiny":
		name = modelTiny
	case "nano":
	case "auto":
		if useAccel {
			name = modelTiny
		}
	default:
		rt.Close()
		return nil, info, nil, fmt.Errorf("unknown -model %q", which)
	}
	detBytes, err := os.ReadFile(filepath.Join(modelsDir, name))
	if err != nil && which == "auto" && name == modelTiny {
		name = modelNano // tiny not fetched: nano still works
		detBytes, err = os.ReadFile(filepath.Join(modelsDir, name))
	}
	if err != nil {
		rt.Close()
		return nil, info, nil, fmt.Errorf("model %s: %w (run scripts/fetch-ai or pass -models)", name, err)
	}
	det, err := rt.NewSession(detBytes, ort.Options{Threads: threads, Accelerate: useAccel})
	if err != nil {
		rt.Close()
		return nil, info, nil, err
	}
	info.model, info.provider = name[:len(name)-len(".onnx")], det.Provider
	eng := &pipeline.Engine{NewDetector: func() pipeline.Detector { return vision.NewYOLOX(ortModel{det}, size) }}
	plates, plateName, closePlates, err := loadPlates(rt, modelsDir, threads, useAccel)
	if err != nil {
		det.Close()
		rt.Close()
		return nil, info, nil, err
	}
	eng.Plates, info.plateModel = plates, plateName
	fc, err := loadFaces(rt, modelsDir, threads)
	if err != nil {
		closePlates()
		det.Close()
		rt.Close()
		return nil, info, nil, err
	}
	if fc != nil {
		eng.Faces, info.faces = fc.collector, fc
	}
	cleanup := func() {
		fc.close()
		closePlates()
		det.Close()
		rt.Close()
	}
	return eng, info, cleanup, nil
}

func ortLibName() string {
	switch runtime.GOOS {
	case "darwin":
		return "libonnxruntime.dylib"
	case "windows":
		return "onnxruntime.dll"
	}
	return "libonnxruntime.so"
}

// findNear looks for name where an installed app keeps it (next to the
// executable, its ai/ folder, or the macOS bundle's Resources/ai), then in
// rel under the working directory or any of its parents.
func findNear(name, rel string) string { return find(name, rel, assets.Dirs) }

// findLib is findNear for the ONNX Runtime library, which a macOS bundle
// keeps in Contents/Frameworks.
func findLib(name, rel string) string { return find(name, rel, assets.LibDirs) }

func find(name, rel string, dirs func(string) []string) string {
	if exe, err := os.Executable(); err == nil {
		for _, d := range dirs(filepath.Dir(exe)) {
			if p := filepath.Join(d, name); isFile(p) {
				return p
			}
		}
	}
	wd, err := os.Getwd()
	if err != nil {
		return ""
	}
	for dir := wd; ; dir = filepath.Dir(dir) {
		if p := filepath.Join(dir, rel, name); isFile(p) {
			return p
		}
		if filepath.Dir(dir) == dir {
			return ""
		}
	}
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

// analyseFile runs the pipeline on a file and prints one JSON line per
// appearance change (pictures go to outDir).
func analyseFile(ctx context.Context, eng *pipeline.Engine, ffmpeg, hwaccel, path string, fps int, outDir string, realtime bool, filter *zone.Filter, specs []rules.Spec, plates bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var in io.Reader = f
	if realtime {
		// Feed the file at its own speed as fragmented MP4, the way go2rtc
		// serves a live stream. This ffmpeg only copies packets.
		feed := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-re", "-i", path,
			"-c", "copy", "-an", "-f", "mp4", "-movflags", "frag_keyframe+empty_moov+default_base_moof", "pipe:1")
		feed.Stdin = nil
		pr, err := feed.StdoutPipe()
		if err != nil {
			return err
		}
		if err := feed.Start(); err != nil {
			return err
		}
		defer func() { _ = feed.Wait() }()
		in = pr
	}
	if outDir != "" {
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			return err
		}
	}
	var frames *pipeline.Frames
	side := pipeline.MaxSide
	if plates {
		side = pipeline.PlateMaxSide
	}
	if realtime {
		frames, err = pipeline.DecodeSize(ctx, ffmpeg, in, fps, hwaccel, side)
	} else {
		frames, err = pipeline.DecodeFileSize(ctx, ffmpeg, path, fps, hwaccel, side)
	}
	if err != nil {
		return err
	}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := pipeline.MediaClock(start, fps)
	enc := json.NewEncoder(os.Stdout)
	t0 := time.Now()
	n := 0
	err = eng.RunChannel(ctx, filter, specs, plates, frames.C, func() time.Time { n++; return clock() }, frames.Dropped, func(m proto.Message) {
		if len(m.JPEG) > 0 && outDir != "" {
			name := fmt.Sprintf("%d-%s.jpg", m.Key, m.Type)
			if m.Type == proto.TypeViolation {
				name = fmt.Sprintf("violation-%s-%s-%d.jpg", m.Rule, m.At.Sub(start).Round(time.Second), m.Key)
			}
			_ = os.WriteFile(filepath.Join(outDir, name), m.JPEG, 0o644)
		}
		if len(m.PlateJPEG) > 0 && outDir != "" {
			_ = os.WriteFile(filepath.Join(outDir, fmt.Sprintf("%d-plate.jpg", m.Key)), m.PlateJPEG, 0o644)
		}
		m.JPEG, m.PlateJPEG = nil, nil
		_ = enc.Encode(m)
	})
	if err == nil {
		err = frames.Err()
	}
	el := time.Since(t0)
	fmt.Fprintf(os.Stderr, "frames=%d wall=%s per-frame=%.1fms\n", n, el.Round(time.Millisecond), float64(el.Milliseconds())/float64(max(n, 1)))
	return err
}
