package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"os/exec"
	"slices"
	"sync"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/peer"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// library is what the test Hub lists: the recorder, a group of two cameras
// and a camera on its own, arranged by hand.
type library struct {
	mu     sync.Mutex
	devs   []model.Device
	groups []model.Group
	order  map[string][]string
	noOpen bool
}

func newLibrary(nvr model.Device) *library {
	cam := func(id, name, group string) model.Device {
		return model.Device{ID: id, Name: name, Host: "192.0.2.20", GroupID: group, Info: model.DeviceInfo{Vendor: "rtsp", ChannelCount: 1}, Capabilities: []string{},
			Channels: []model.Channel{{Index: 1, Name: name, Online: true, Main: model.StreamInfo{Codec: "h264", Width: 1280, Height: 720}, Sub: model.StreamInfo{Codec: "h264", Width: 640, Height: 360}}}}
	}
	return &library{
		devs:   []model.Device{cam("cam1", "Hành lang", "g1"), nvr, cam("cam2", "Bãi xe", "g1"), cam("cam3", "Cổng sau", "")},
		groups: []model.Group{{ID: "g1", Name: "Nhà kho"}},
		order:  map[string][]string{nvr.ID: {nvr.ID + ":3", nvr.ID + ":1"}, "g:g1": {"cam2:1", "cam1:1"}},
	}
}

func (l *library) list() rpc.DevicesListResult {
	l.mu.Lock()
	defer l.mu.Unlock()
	return rpc.DevicesListResult{Devices: slices.Clone(l.devs), Groups: slices.Clone(l.groups), Order: l.order}
}

func (l *library) deaf() bool { l.mu.Lock(); defer l.mu.Unlock(); return l.noOpen }

// serveControl lets a test change the Hub while a phone watches:
//
//	/stop /start       the Hub leaves the relay and comes back
//	/revoke            unpairs every phone
//	/role?r=viewer     changes the role of every phone
//	/only?d=cam1       phones see only channel 1 of that device ("" : all)
//	/rename?n=Name     renames the group; /drop?d=cam3 removes a device
//	/order             reverses the recorder's order
//	/deaf?on=1         every live.open fails
//	/cut               ends every open track
func serveControl(addr string, lib *library, srv *rpc.Server, mgr *peer.Manager, st *store.SQLite, start func()) {
	if h, _, err := net.SplitHostPort(addr); err != nil || !net.ParseIP(h).IsLoopback() {
		log.Fatal("-control must be a loopback address")
	}
	mux := http.NewServeMux()
	on := func(path string, f func(r *http.Request) error) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if err := f(r); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			log.Printf("control %s", r.URL)
			fmt.Fprintln(w, "ok")
		})
	}
	change := func(f func(r *http.Request)) func(*http.Request) error {
		return func(r *http.Request) error {
			lib.mu.Lock()
			f(r)
			lib.mu.Unlock()
			srv.Notify(rpc.NotifyDevicesChanged, nil)
			return nil
		}
	}
	clients := func(f func(r *http.Request, c store.HubClient) error) func(*http.Request) error {
		return func(r *http.Request) error {
			l, err := st.ListHubClients(r.Context())
			for _, c := range l {
				if err == nil {
					err = f(r, c)
				}
			}
			return err
		}
	}
	on("/stop", func(*http.Request) error { mgr.Stop(proto.ReasonClosed); return nil })
	on("/start", func(*http.Request) error { start(); return nil })
	on("/revoke", clients(func(r *http.Request, c store.HubClient) error {
		err := st.DeleteHubClient(r.Context(), c.ID)
		mgr.CloseClient(c.ID, proto.ReasonRevoked)
		return err
	}))
	on("/role", clients(func(r *http.Request, c store.HubClient) error {
		if !proto.Role(r.FormValue("r")).Valid() {
			return fmt.Errorf("bad role")
		}
		c.Role = r.FormValue("r")
		mgr.UpdateClient(c)
		return st.PutHubClient(r.Context(), c)
	}))
	on("/only", clients(func(r *http.Request, c store.HubClient) error {
		c.Channels = nil
		if d := r.FormValue("d"); d != "" {
			c.Channels = []store.HubChan{{DeviceID: d, Channel: 1}}
		}
		mgr.UpdateClient(c)
		return st.PutHubClient(r.Context(), c)
	}))
	on("/rename", change(func(r *http.Request) { lib.groups = []model.Group{{ID: "g1", Name: r.FormValue("n")}} }))
	on("/drop", change(func(r *http.Request) {
		lib.devs = slices.DeleteFunc(slices.Clone(lib.devs), func(d model.Device) bool { return d.ID == r.FormValue("d") })
	}))
	on("/order", change(func(*http.Request) { lib.order = map[string][]string{"nvr1": {"nvr1:4", "nvr1:3", "nvr1:2", "nvr1:1"}} }))
	on("/deaf", change(func(r *http.Request) { lib.noOpen = r.FormValue("on") == "1" }))
	on("/cut", func(*http.Request) error {
		running.Range(func(k, _ any) bool { _ = k.(*exec.Cmd).Process.Kill(); return true })
		return nil
	})
	log.Print(http.ListenAndServe(addr, mux))
}
