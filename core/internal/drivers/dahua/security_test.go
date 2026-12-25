package dahua_test

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/dahua"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth/authtest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

const (
	cfgUPnP    = "/cgi-bin/configManager.cgi?action=getConfig&name=UPnP"
	cfgT2U     = "/cgi-bin/configManager.cgi?action=getConfig&name=T2UServer"
	upnpStatus = "/cgi-bin/netApp.cgi?action=getUPnPStatus"
)

var (
	_ drivers.SecurityAuditor = dahua.Driver{}
	_ drivers.SecurityFixer   = dahua.Driver{}
)

func secFiles(t *testing.T, upnp, t2u string) authtest.Files {
	f := nvrFiles(t)
	f[cfgUPnP] = fx(t, upnp)
	f[cfgT2U] = fx(t, t2u)
	f[upnpStatus] = fx(t, "sec_upnp_status.txt")
	return f
}

func TestSecurityReport(t *testing.T) {
	h := &authtest.Handler{User: user, Pass: pass, Next: secFiles(t, "sec_upnp_on.txt", "sec_t2userver_on.txt")}
	rep, err := dahua.Driver{}.Security(context.Background(), serve(t, h))
	if err != nil {
		t.Fatal(err)
	}
	if rep.Firmware != "4.001.0000000.4.R,build:2021-03-10" || rep.DeviceType != "nvr" {
		t.Errorf("firmware %q type %q", rep.Firmware, rep.DeviceType)
	}
	if rep.P2P == nil || !rep.P2P.Enabled || rep.P2P.Service != "Easy4IP" {
		t.Errorf("p2p %+v", rep.P2P)
	}
	if rep.UPnP == nil || !rep.UPnP.Enabled {
		t.Fatalf("upnp %+v", rep.UPnP)
	}
	want := []drivers.PortMapping{
		{Service: "HTTP", Protocol: "TCP", Internal: 80, External: 8080, Active: true},
		{Service: "RTSP", Protocol: "TCP", Internal: 554, External: 554, Active: false},
	}
	if len(rep.UPnP.Mappings) != len(want) {
		t.Fatalf("mappings %+v", rep.UPnP.Mappings)
	}
	for i := range want {
		if rep.UPnP.Mappings[i] != want[i] {
			t.Errorf("mapping %d: %+v, want %+v", i, rep.UPnP.Mappings[i], want[i])
		}
	}
}

func TestSecurityReportAllOff(t *testing.T) {
	f := secFiles(t, "sec_upnp_off.txt", "sec_t2userver_off.txt")
	delete(f, upnpStatus)
	h := &authtest.Handler{User: user, Pass: pass, Next: f}
	rep, err := dahua.Driver{}.Security(context.Background(), serve(t, h))
	if err != nil {
		t.Fatal(err)
	}
	if rep.P2P == nil || rep.P2P.Enabled || rep.UPnP == nil || rep.UPnP.Enabled {
		t.Errorf("p2p %+v upnp %+v", rep.P2P, rep.UPnP)
	}
}

func TestSecurityOldFirmwareWithoutTables(t *testing.T) {
	// Firmware without T2UServer/UPnP answers 400: the report has only
	// the firmware.
	h := &authtest.Handler{User: user, Pass: pass, Next: nvrFiles(t)}
	rep, err := dahua.Driver{}.Security(context.Background(), serve(t, h))
	if err != nil {
		t.Fatal(err)
	}
	if rep.P2P != nil || rep.UPnP != nil || rep.Firmware == "" {
		t.Errorf("%+v", rep)
	}
}

func TestSecurityCGIOff(t *testing.T) {
	h := &authtest.Handler{User: user, Pass: pass, Next: authtest.Files{}}
	_, err := dahua.Driver{}.Security(context.Background(), serve(t, h))
	if !errors.Is(err, drivers.ErrUnsupported) {
		t.Fatalf("err %v", err)
	}
}

func TestSecurityWrongPassword(t *testing.T) {
	h := &authtest.Handler{User: user, Pass: "other", Next: nvrFiles(t)}
	_, err := dahua.Driver{}.Security(context.Background(), serve(t, h))
	if !errors.Is(err, drivers.ErrAuth) {
		t.Fatalf("err %v", err)
	}
}

type reqLog struct {
	mu   sync.Mutex
	uris []string
	next http.Handler
}

func (l *reqLog) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	l.uris = append(l.uris, r.URL.RequestURI())
	l.mu.Unlock()
	l.next.ServeHTTP(w, r)
}

func TestSecurityFix(t *testing.T) {
	ok := fx(t, "sec_setconfig_ok.txt")
	files := authtest.Files{
		"/cgi-bin/configManager.cgi?action=setConfig&UPnP.Enable=false":      ok,
		"/cgi-bin/configManager.cgi?action=setConfig&T2UServer.Enable=false": ok,
	}
	log := &reqLog{next: files}
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Next: log})
	d := dahua.Driver{}
	for _, a := range []model.SecurityAction{model.ActionUPnPOff, model.ActionP2POff} {
		if err := d.SecurityFix(context.Background(), tg, a); err != nil {
			t.Fatalf("%s: %v", a, err)
		}
	}
	if err := d.SecurityFix(context.Background(), tg, "reboot"); !errors.Is(err, drivers.ErrUnsupported) {
		t.Errorf("unknown action: %v", err)
	}
	want := []string{
		"/cgi-bin/configManager.cgi?action=setConfig&UPnP.Enable=false",
		"/cgi-bin/configManager.cgi?action=setConfig&T2UServer.Enable=false",
	}
	if len(log.uris) != len(want) || log.uris[0] != want[0] || log.uris[1] != want[1] {
		t.Errorf("requests %v", log.uris)
	}
}

func TestSecurityFixRefused(t *testing.T) {
	files := authtest.Files{
		"/cgi-bin/configManager.cgi?action=setConfig&UPnP.Enable=false": fx(t, "bad_request.txt"),
	}
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Next: files})
	if err := (dahua.Driver{}).SecurityFix(context.Background(), tg, model.ActionUPnPOff); err == nil {
		t.Fatal("want an error")
	}
}
