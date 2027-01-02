package app_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/lab"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

type labMedia struct{}

func (labMedia) Picture(context.Context, string) ([]byte, error) {
	return []byte{0xff, 0xd8, 0xff}, nil
}

func (labMedia) Prepare(_ context.Context, _ lab.Source, _, _ float64, out string, _ func(float64)) (lab.Info, error) {
	return lab.Info{Duration: 2, Codec: "h264", Width: 640, Height: 360}, os.WriteFile(out, []byte("v"), 0o600)
}

type labAnalyser struct{}

func (labAnalyser) Analyse(_ context.Context, spec ai.ScanSpec, _ func(context.Context, io.Writer) error, emit func(proto.Message)) (time.Time, error) {
	emit(proto.Message{Type: proto.TypeFrame, Frame: &proto.Frame{T: spec.Start, W: 640, H: 360, Tracks: []proto.FrameTrack{{ID: 3, Class: "motorbike", Score: 0.8}}}})
	emit(proto.Message{Type: proto.TypeObject, Key: 3, Kind: "vehicle", Class: "motorbike", Start: spec.Start, End: spec.Start.Add(time.Second),
		Dir: proto.DirOut, Crossings: []proto.Crossing{{Line: "l1", Dir: proto.DirOut, At: spec.Start}}, JPEGs: [][]byte{{0xff, 0xd8, 9}}})
	return spec.Start, nil
}

// The lab's RPCs: refused sources, a run to its result, pictures, close.
func TestAILab(t *testing.T) {
	e := newEnv(t, func(*app.Deps) {})
	c := e.connect()
	wantCode(t, call(c, rpc.MethodAILabStart, map[string]any{"path": "/x.mp4"}, nil), rpc.CodeUnsupported)

	m := lab.New(lab.Options{Dir: filepath.Join(t.TempDir(), "lab"), Media: labMedia{}, Analyser: labAnalyser{}, Notify: e.app.NotifyLab})
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	e.app.SetLab(m)

	for _, bad := range []lab.OpenParams{{URL: "exec:/bin/sh"}, {URL: "echo:x"}, {Path: "relative.mp4"}, {Path: "/etc/hosts"}, {}} {
		wantCode(t, call(c, rpc.MethodAILabOpen, bad, nil), rpc.CodeInvalid)
	}
	clip := filepath.Join(t.TempDir(), "cam1.mp4")
	_ = os.WriteFile(clip, []byte("x"), 0o600)
	var st lab.Status
	if err := call(c, rpc.MethodAILabOpen, lab.OpenParams{Path: clip}, &st); err != nil || st.Source != "cam1.mp4" {
		t.Fatalf("open %+v %v", st, err)
	}
	waitLab := func(want string) {
		t.Helper()
		for i := 0; i < 200 && st.State != want; i++ {
			time.Sleep(5 * time.Millisecond)
			if err := call(c, rpc.MethodAILabStatus, rpc.AILabJobParams{ID: st.ID}, &st); err != nil {
				t.Fatal(err)
			}
		}
		if st.State != want {
			t.Fatalf("state %+v, want %s", st, want)
		}
	}
	waitLab(lab.StateReady)
	var pv struct {
		Data     []byte `json:"data"`
		VideoURL string `json:"videoUrl"`
	}
	if err := call(c, rpc.MethodAILabPreview, rpc.AILabJobParams{ID: st.ID}, &pv); err != nil || len(pv.Data) != 3 || pv.VideoURL == "" {
		t.Fatalf("preview %+v %v", pv, err)
	}
	params := map[string]any{"id": st.ID, "zones": []map[string]any{{"id": "l1", "type": "line", "points": []map[string]float64{{"x": 0, "y": 0.5}, {"x": 1, "y": 0.5}}}}}
	if err := call(c, rpc.MethodAILabStart, params, &st); err != nil {
		t.Fatal(err)
	}
	waitLab(lab.StateDone)
	var res struct {
		VideoURL string               `json:"videoUrl"`
		Totals   map[string]lab.Count `json:"totals"`
		Objects  []lab.Object         `json:"objects"`
		Settings lab.Settings         `json:"settings"`
	}
	if err := call(c, rpc.MethodAILabResult, rpc.AILabJobParams{ID: st.ID}, &res); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.VideoURL, "http") || res.Totals["motorbike"].Out != 1 || len(res.Objects) != 1 || res.Settings.FPS != 10 {
		t.Fatalf("result %+v", res)
	}
	var fr struct {
		Frames []lab.Frame `json:"frames"`
	}
	if err := call(c, rpc.MethodAILabFrames, rpc.AILabFramesParams{ID: st.ID}, &fr); err != nil || len(fr.Frames) != 1 {
		t.Fatalf("frames %+v %v", fr, err)
	}
	var pic rpc.SnapshotResult
	if err := call(c, rpc.MethodAILabPicture, rpc.AILabPictureParams{ID: st.ID, Object: 3, N: 0}, &pic); err != nil || pic.Data[2] != 9 {
		t.Fatalf("picture %+v %v", pic, err)
	}
	wantCode(t, call(c, rpc.MethodAILabPicture, rpc.AILabPictureParams{ID: st.ID, Object: 3, N: 1}, nil), rpc.CodeNotFound)
	if err := call(c, rpc.MethodAILabClose, rpc.AILabJobParams{ID: st.ID}, nil); err != nil {
		t.Fatal(err)
	}
	wantCode(t, call(c, rpc.MethodAILabResult, rpc.AILabJobParams{ID: st.ID}, nil), rpc.CodeNotFound)

	// Exports go to the media folder's "AI lab" folder, .csv and .json only.
	var saved rpc.ImageSaveResult
	if err := call(c, rpc.MethodAILabSave, rpc.AILabSaveParams{Name: "../../street ai/lab.csv", Text: "id,class\n1,car\n"}, &saved); err != nil {
		t.Fatal(err)
	}
	if filepath.Base(filepath.Dir(saved.Path)) != "AI lab" || filepath.Base(saved.Path) != "lab.csv" {
		t.Fatalf("saved at %s", saved.Path)
	}
	if b, _ := os.ReadFile(saved.Path); string(b) != "id,class\n1,car\n" {
		t.Fatalf("content %q", b)
	}
	if err := call(c, rpc.MethodAILabSave, rpc.AILabSaveParams{Name: "lab.csv", Text: "x"}, &saved); err != nil || filepath.Base(saved.Path) != "lab-2.csv" {
		t.Fatalf("second save %s %v", saved.Path, err)
	}
	if err := call(c, rpc.MethodAILabSave, rpc.AILabSaveParams{Name: "Ngã.json", Text: "{}", Folder: "scenarios"}, &saved); err != nil || filepath.Base(filepath.Dir(saved.Path)) != "Scenarios" {
		t.Fatalf("%q %v", saved.Path, err)
	}
	if err := call(c, rpc.MethodAILabSave, rpc.AILabSaveParams{Name: "vnvr-devices.xml", Text: "<VNVRDevices/>", Folder: "devices"}, &saved); err != nil || filepath.Base(filepath.Dir(saved.Path)) != "Device lists" || filepath.Base(saved.Path) != "vnvr-devices.xml" {
		t.Fatalf("%q %v", saved.Path, err)
	}
	for _, bad := range []rpc.AILabSaveParams{{Name: "x.sh", Text: "x"}, {Name: "x.xml", Text: "<x/>"}, {Name: "x.json"}, {Name: "x", Text: "x"}} {
		wantCode(t, call(c, rpc.MethodAILabSave, bad, nil), rpc.CodeInvalid)
	}
}
