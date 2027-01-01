package app_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func TestPictureFolder(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	var f rpc.StorageFolder
	if err := call(c, rpc.MethodStorageFolderGet, nil, &f); err != nil || f.Dir != "" || f.InUse != f.DefaultDir || f.Total == 0 {
		t.Fatalf("%+v %v", f, err)
	}
	dir := t.TempDir()
	var chk rpc.RecordingFolderCheck
	if err := call(c, rpc.MethodStorageFolderCheck, rpc.RecordingFolderCheckParams{Dir: dir}, &chk); err != nil || chk.Free == 0 || chk.Speed == 0 {
		t.Fatalf("%+v %v", chk, err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Fatalf("checking left %v", ents)
	}
	if err := call(c, rpc.MethodStorageFolderSet, rpc.StorageFolderSetParams{Dir: dir}, &f); err != nil || f.Dir != dir || f.Offline || filepath.Dir(f.InUse) != dir {
		t.Fatalf("%+v %v", f, err)
	}
	file := filepath.Join(dir, "file")
	_ = os.WriteFile(file, nil, 0o600)
	wantCode(t, call(c, rpc.MethodStorageFolderSet, rpc.StorageFolderSetParams{Dir: file}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodStorageFolderSet, rpc.StorageFolderSetParams{Dir: "x"}, nil), rpc.CodeInvalid)
	if err := call(c, rpc.MethodStorageFolderSet, rpc.StorageFolderSetParams{}, &f); err != nil || f.Dir != "" || f.InUse != f.DefaultDir {
		t.Fatalf("%+v %v", f, err)
	}
}
