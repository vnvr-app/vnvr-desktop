package hikvision_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/hikvision"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth/authtest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

var (
	_ drivers.SecurityAuditor = hikvision.Driver{}
	_ drivers.SecurityFixer   = hikvision.Driver{}
)

func secFiles(t *testing.T, ezviz, upnp string) authtest.Files {
	f := nvrFiles(t)
	f["GET /ISAPI/System/Network/EZVIZ"] = fx(t, ezviz)
	f["GET /ISAPI/System/Network/UPnP"] = fx(t, upnp)
	f["/ISAPI/System/Network/UPnP/ports/status"] = fx(t, "sec_upnp_ports_status.xml")
	return f
}

func TestSecurityReport(t *testing.T) {
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Next: secFiles(t, "sec_ezviz_on.xml", "sec_upnp_on.xml")})
	rep, err := hikvision.Driver{}.Security(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Firmware != "V4.30.085 build 200916" || rep.DeviceType != "nvr" {
		t.Errorf("firmware %q type %q", rep.Firmware, rep.DeviceType)
	}
	if rep.P2P == nil || !rep.P2P.Enabled || rep.P2P.Service != "Hik-Connect" {
		t.Errorf("p2p %+v", rep.P2P)
	}
	if rep.UPnP == nil || !rep.UPnP.Enabled {
		t.Fatalf("upnp %+v", rep.UPnP)
	}
	want := []drivers.PortMapping{
		{Service: "HTTP", Internal: 80, External: 8080, Active: true},
		{Service: "RTSP", Internal: 554, External: 554, Active: false},
		{Service: "SERVER", Internal: 8000, External: 8000, Active: true},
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

func TestSecurityReportOffAndUnsupported(t *testing.T) {
	f := nvrFiles(t)
	f["GET /ISAPI/System/Network/EZVIZ"] = withStatus(fx(t, "notsupport.xml"), 403)
	f["GET /ISAPI/System/Network/UPnP"] = fx(t, "sec_upnp_off.xml")
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Next: f})
	rep, err := hikvision.Driver{}.Security(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	if rep.P2P != nil || rep.UPnP == nil || rep.UPnP.Enabled || rep.UPnP.Mappings != nil {
		t.Errorf("%+v %+v", rep.P2P, rep.UPnP)
	}
}

func TestSecurityWrongPassword(t *testing.T) {
	tg := serve(t, &authtest.Handler{User: user, Pass: "other", Next: nvrFiles(t)})
	if _, err := (hikvision.Driver{}).Security(context.Background(), tg); !errors.Is(err, drivers.ErrAuth) {
		t.Fatalf("err %v", err)
	}
}

// putLog serves GETs from files and records PUT bodies.
type putLog struct {
	mu    sync.Mutex
	files authtest.Files
	puts  map[string]string
	reply authtest.Reply
}

func (p *putLog) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPut {
		b, _ := io.ReadAll(r.Body)
		p.mu.Lock()
		p.puts[r.URL.Path] = string(b)
		p.mu.Unlock()
		w.Write(p.reply.Body)
		return
	}
	p.files.ServeHTTP(w, r)
}

func TestSecurityFix(t *testing.T) {
	pl := &putLog{files: secFiles(t, "sec_ezviz_on.xml", "sec_upnp_on.xml"), puts: map[string]string{}, reply: fx(t, "sec_put_ok.xml")}
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Next: pl})
	d := hikvision.Driver{}
	for _, a := range []model.SecurityAction{model.ActionUPnPOff, model.ActionP2POff} {
		if err := d.SecurityFix(context.Background(), tg, a); err != nil {
			t.Fatalf("%s: %v", a, err)
		}
	}
	for path, file := range map[string]string{"/ISAPI/System/Network/UPnP": "sec_upnp_on.xml", "/ISAPI/System/Network/EZVIZ": "sec_ezviz_on.xml"} {
		got := pl.puts[path]
		orig := string(fx(t, file).Body)
		if !strings.Contains(got, "<enabled>false</enabled>") || strings.Contains(got, "<enabled>true</enabled>") {
			t.Errorf("%s: PUT %q", path, got)
		}
		// Everything else is sent back unchanged.
		if strings.Replace(orig, "<enabled>true</enabled>", "<enabled>false</enabled>", 1) != got {
			t.Errorf("%s: other fields changed", path)
		}
	}
	if err := d.SecurityFix(context.Background(), tg, "reboot"); !errors.Is(err, drivers.ErrUnsupported) {
		t.Errorf("unknown action: %v", err)
	}
}

func TestSecurityFixAlreadyOffSendsNothing(t *testing.T) {
	pl := &putLog{files: secFiles(t, "sec_ezviz_off.xml", "sec_upnp_off.xml"), puts: map[string]string{}, reply: fx(t, "sec_put_ok.xml")}
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Next: pl})
	if err := (hikvision.Driver{}).SecurityFix(context.Background(), tg, model.ActionUPnPOff); err != nil {
		t.Fatal(err)
	}
	if len(pl.puts) != 0 {
		t.Errorf("puts %v", pl.puts)
	}
}

func TestSecurityFixRefused(t *testing.T) {
	bad := bytes.Replace(fx(t, "sec_put_ok.xml").Body, []byte("<statusCode>1<"), []byte("<statusCode>6<"), 1)
	pl := &putLog{files: secFiles(t, "sec_ezviz_on.xml", "sec_upnp_on.xml"), puts: map[string]string{}, reply: authtest.Reply{Body: bad}}
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Next: pl})
	if err := (hikvision.Driver{}).SecurityFix(context.Background(), tg, model.ActionP2POff); err == nil {
		t.Fatal("want an error")
	}
}
