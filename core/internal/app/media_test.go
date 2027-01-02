package app_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func TestClipRecordAndImageSave(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	var lo rpc.LiveOpenResult
	if err := call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: d.ID, Channel: 1, Stream: model.StreamMain}, &lo); err != nil {
		t.Fatal(err)
	}
	var cs rpc.ClipStartResult
	if err := call(c, rpc.MethodClipStart, rpc.ClipStartParams{TrackID: lo.TrackID}, &cs); err != nil {
		t.Fatal(err)
	}
	if filepath.Ext(cs.Path) != ".mp4" || strings.ContainsAny(filepath.Base(cs.Path), " /\\") {
		t.Fatalf("path %q", cs.Path)
	}
	// The viewer closing the track must not cut the recording.
	if err := call(c, rpc.MethodLiveClose, rpc.LiveCloseParams{TrackID: lo.TrackID}, nil); err != nil {
		t.Fatal(err)
	}
	time.Sleep(250 * time.Millisecond) // longer than the idle timeout
	var st rpc.ClipStopResult
	if err := call(c, rpc.MethodClipStop, rpc.ClipStopParams{ClipID: cs.ClipID}, &st); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(st.Path)
	if err != nil || fi.Size() != st.Bytes || st.Bytes < 200 {
		t.Fatalf("clip %+v, %v", st, err)
	}
	if _, err := os.Stat(st.Path + ".sha256"); !os.IsNotExist(err) || len(st.SHA256) != 64 {
		t.Fatalf("no side file expected: %v", err)
	}
	wantCode(t, call(c, rpc.MethodClipStop, rpc.ClipStopParams{ClipID: cs.ClipID}, nil), rpc.CodeNotFound)

	var is rpc.ImageSaveResult
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 1, 2, 3}
	if err := call(c, rpc.MethodImageSave, rpc.ImageSaveParams{DeviceID: d.ID, Channel: 1, Data: jpeg}, &is); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(is.Path); err != nil || string(b) != string(jpeg) || filepath.Ext(is.Path) != ".jpg" {
		t.Fatalf("image %q %v", is.Path, err)
	}
	if sum := sha256.Sum256(jpeg); is.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("image sha %q", is.SHA256)
	}
	wantCode(t, call(c, rpc.MethodImageSave, rpc.ImageSaveParams{DeviceID: d.ID, Channel: 1, Data: []byte("<svg")}, nil), rpc.CodeInvalid)
}

func TestDeviceCapabilities(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	// The fake driver has PTZ but no recordings.
	if strings.Join(d.Capabilities, ",") != model.CapPTZ+","+model.CapTalk+","+model.CapEvents {
		t.Fatalf("add: %v", d.Capabilities)
	}
	var l rpc.DevicesListResult
	if err := call(c, rpc.MethodDevicesList, struct{}{}, &l); err != nil || len(l.Devices) != 1 || strings.Join(l.Devices[0].Capabilities, ",") != model.CapPTZ+","+model.CapTalk+","+model.CapEvents {
		t.Fatalf("list: %+v %v", l, err)
	}
}
