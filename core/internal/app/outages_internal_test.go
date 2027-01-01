package app

import (
	"context"
	"net"
	"path/filepath"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

func TestLook(t *testing.T) {
	st, err := store.OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hik := &fakes.Driver{VendorName: model.VendorHikvision, Username: "admin", Password: "right"}
	a := New(Deps{Store: st, Vault: fakes.NewMemVault(), Drivers: fakes.NewRegistry(hik), Knock: fakes.Knock})
	defer a.Close()
	d := model.Device{ID: "d1", Name: "Shop", Host: "192.168.1.64", Port: 80, Info: model.DeviceInfo{Vendor: model.VendorHikvision}}
	w := &watcher{a: a, refused: map[string]refusedLogin{}, deaf: map[string]int{}}
	look := func(states bool) (up, refused, known bool) {
		r := w.look(context.Background(), d, states)
		return r.Up, r.Refused, r.States != nil
	}

	_ = a.putCreds(d.ID, model.Credentials{Username: "admin", Password: "wrong"})
	for range 20 {
		if up, refused, _ := look(true); !up || !refused {
			t.Fatal("a device that refuses the login still answers")
		}
	}
	if n := hik.StateReads(); n != 1 {
		t.Fatalf("a refused login was sent %d times", n)
	}
	// A new password is tried at once.
	_ = a.putCreds(d.ID, model.Credentials{Username: "admin", Password: "right"})
	if up, refused, known := look(true); !up || refused || !known {
		t.Fatal("the new login was not used")
	}
	n := hik.StateReads()
	look(false)
	if hik.StateReads() != n {
		t.Fatal("asked about the cameras without being told to")
	}

	// Its ports open but it answers nothing: down after a few tries.
	hik.SetOnlyHosts([]string{"elsewhere"})
	for i := 1; i <= deafAfter; i++ {
		if up, _, _ := look(true); up != (i < deafAfter) {
			t.Fatalf("try %d: up %v", i, up)
		}
	}
	d.Host = "unreachable"
	if up, _, _ := look(true); up {
		t.Fatal("up")
	}
	d.Info.Vendor = model.VendorWebcam
	if !w.look(context.Background(), d, true).Skip {
		t.Fatal("a webcam is not watched")
	}
}

func TestKnock(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	d := &model.Device{Info: model.DeviceInfo{Vendor: model.VendorRTSP}, RTSPURL: "rtsp://" + l.Addr().String() + "/live"}
	if up, first := knock(context.Background(), d, drivers.Target{}); !up || !first {
		t.Fatal("an open port is an answer")
	}
	l.Close()
	if up, _ := knock(context.Background(), d, drivers.Target{}); up {
		t.Fatalf("port %d is closed", port)
	}
}

// A recorder whose web page is off still gives video: it is not lost, and is
// not asked about its cameras.
func TestLookWebOff(t *testing.T) {
	st, err := store.OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	l, err := net.Listen("tcp", "127.0.0.1:554")
	if err != nil {
		if l, err = net.Listen("tcp", "127.0.0.1:8000"); err != nil {
			t.Skip("no port of a recorder is free here")
		}
	}
	defer l.Close()
	hik := &fakes.Driver{VendorName: model.VendorHikvision, Username: "admin", Password: "right"}
	a := New(Deps{Store: st, Vault: fakes.NewMemVault(), Drivers: fakes.NewRegistry(hik)})
	defer a.Close()
	_ = a.putCreds("d1", model.Credentials{Username: "admin", Password: "right"})
	d := model.Device{ID: "d1", Name: "Shop", Host: "127.0.0.1", Port: 1, Info: model.DeviceInfo{Vendor: model.VendorHikvision}}
	w := &watcher{a: a, refused: map[string]refusedLogin{}, deaf: map[string]int{}}
	for range deafAfter + 2 {
		if r := w.look(context.Background(), d, true); !r.Up || r.States != nil {
			t.Fatalf("%+v", r)
		}
	}
	if n := hik.StateReads(); n != 0 {
		t.Fatalf("asked %d times at a closed port", n)
	}
}
