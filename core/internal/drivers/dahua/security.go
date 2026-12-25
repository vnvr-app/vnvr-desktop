package dahua

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// CGI endpoints of the security check. [CẦN KIỂM CHỨNG] T2UServer and
// getUPnPStatus on real firmware: the shapes follow the Dahua HTTP API
// (configManager "UPnP", "T2UServer"); see core/testdata/dahua/README.md.
const (
	cfgUPnP      = "/cgi-bin/configManager.cgi?action=getConfig&name=UPnP"
	cfgT2U       = "/cgi-bin/configManager.cgi?action=getConfig&name=T2UServer"
	upnpStatus   = "/cgi-bin/netApp.cgi?action=getUPnPStatus"
	softwareVer  = "/cgi-bin/magicBox.cgi?action=getSoftwareVersion"
	deviceTypeKV = "/cgi-bin/magicBox.cgi?action=getDeviceType"
)

// Security implements drivers.SecurityAuditor. It only reads configuration.
func (Driver) Security(ctx context.Context, t drivers.Target) (*drivers.SecurityReport, error) {
	c := httpauth.Client(t)
	rep := &drivers.SecurityReport{}

	// Firmware first: it also checks the credentials.
	kv, err := getKV(ctx, c, t, softwareVer)
	switch {
	case err == nil:
		rep.Firmware = kv["version"]
	case !errors.Is(err, drivers.ErrUnsupported):
		return nil, err
	}
	if kv, err := getKV(ctx, c, t, deviceTypeKV); err == nil {
		rep.DeviceType = deviceClass(kv["type"])
	} else if !errors.Is(err, drivers.ErrUnsupported) {
		return nil, err
	}

	t2u, err := getKV(ctx, c, t, cfgT2U)
	switch {
	case err == nil:
		if v, ok := t2u["table.T2UServer.Enable"]; ok {
			rep.P2P = &drivers.Toggle{Service: "Easy4IP", Enabled: isTrue(v)}
		}
	case !errors.Is(err, drivers.ErrUnsupported):
		return nil, err
	}

	up, err := getKV(ctx, c, t, cfgUPnP)
	switch {
	case err == nil:
		if v, ok := up["table.UPnP.Enable"]; ok {
			rep.UPnP = &drivers.UPnPState{Enabled: isTrue(v), Mappings: upnpMappings(up)}
		}
	case !errors.Is(err, drivers.ErrUnsupported):
		return nil, err
	}
	if rep.UPnP != nil && rep.UPnP.Enabled {
		// Which mappings the router accepted; optional.
		if st, err := getKV(ctx, c, t, upnpStatus); err == nil {
			markActive(rep.UPnP.Mappings, st)
		} else if !errors.Is(err, drivers.ErrUnsupported) {
			return nil, err
		}
	}
	if rep.Firmware == "" && rep.DeviceType == "" && rep.P2P == nil && rep.UPnP == nil {
		// CGI turned off: nothing was read and the credentials are unchecked.
		return nil, drivers.ErrUnsupported
	}
	return rep, nil
}

// SecurityFix implements drivers.SecurityFixer: setConfig of UPnP.Enable or
// T2UServer.Enable to false. Called only after the user confirmed it.
func (Driver) SecurityFix(ctx context.Context, t drivers.Target, action model.SecurityAction) error {
	var key string
	switch action {
	case model.ActionUPnPOff:
		key = "UPnP.Enable"
	case model.ActionP2POff:
		key = "T2UServer.Enable"
	default:
		return drivers.ErrUnsupported
	}
	q := "action=setConfig&" + url.QueryEscape(key) + "=false"
	r, err := httpauth.Get(ctx, httpauth.Client(t), httpauth.BaseURL(t, 80)+"/cgi-bin/configManager.cgi?"+q)
	if err != nil {
		return err
	}
	if err := check(r); err != nil {
		return err
	}
	if r.Status != http.StatusOK || !strings.HasPrefix(strings.TrimSpace(string(r.Body)), "OK") {
		return fmt.Errorf("dahua: setConfig %s not accepted", key)
	}
	return nil
}

func isTrue(s string) bool { return strings.EqualFold(strings.TrimSpace(s), "true") }

// deviceClass maps getDeviceType ("DHI-NVR4104HS-P-4KS2", "IPC-HDW2431T-AS")
// to ipc/nvr/dvr; "" when it is not clear.
func deviceClass(typ string) string {
	s := strings.ToUpper(typ)
	switch {
	case strings.Contains(s, "NVR"):
		return "nvr"
	case strings.Contains(s, "XVR"), strings.Contains(s, "HCVR"), strings.Contains(s, "DVR"):
		return "dvr"
	case strings.Contains(s, "IPC"), strings.Contains(s, "SD"), strings.Contains(s, "HFW"), strings.Contains(s, "HDW"), strings.Contains(s, "HDBW"):
		return "ipc"
	}
	return ""
}

// upnpMappings reads table.UPnP.MapTable[i].{Enable,InnerPort,OuterPort,Protocol,ServiceName}.
func upnpMappings(kv map[string]string) []drivers.PortMapping {
	byIdx := map[int]map[string]string{}
	for k, v := range kv {
		if i, field, ok := indexed(k, "table.UPnP.MapTable["); ok {
			if byIdx[i] == nil {
				byIdx[i] = map[string]string{}
			}
			byIdx[i][field] = v
		}
	}
	idx := make([]int, 0, len(byIdx))
	for i := range byIdx {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	var out []drivers.PortMapping
	for _, i := range idx {
		m := byIdx[i]
		if !isTrue(m["Enable"]) {
			continue
		}
		in, _ := strconv.Atoi(m["InnerPort"])
		ex, _ := strconv.Atoi(m["OuterPort"])
		if in == 0 && ex == 0 {
			continue
		}
		out = append(out, drivers.PortMapping{
			Service:  m["ServiceName"],
			Protocol: strings.ToUpper(m["Protocol"]),
			Internal: in,
			External: ex,
		})
	}
	return out
}

// markActive applies getUPnPStatus: status.PortMapStatus[i]=Success for the
// i-th enabled mapping. [CẦN KIỂM CHỨNG] whether the index counts all rows
// or only the enabled ones; when the counts differ, nothing is marked.
func markActive(ms []drivers.PortMapping, st map[string]string) {
	var states []string
	for i := 0; ; i++ {
		v, ok := st["status.PortMapStatus["+strconv.Itoa(i)+"]"]
		if !ok {
			break
		}
		states = append(states, v)
	}
	if len(states) != len(ms) {
		return
	}
	for i := range ms {
		ms[i].Active = strings.EqualFold(states[i], "Success")
	}
}
