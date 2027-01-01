package hikvision

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// ISAPI resources of the security check. [CẦN KIỂM CHỨNG] the UPnP port
// list on real firmware; see core/testdata/hikvision/README.md.
const (
	isapiEZVIZ     = "/ISAPI/System/Network/EZVIZ"
	isapiUPnP      = "/ISAPI/System/Network/UPnP"
	isapiUPnPPorts = "/ISAPI/System/Network/UPnP/ports/status"
)

type enabledDoc struct {
	Enabled string `xml:"enabled"`
}

// upnpPorts reads any list of port elements (portStatus, port, …) that
// carry internalPort and externalPort.
type upnpPorts struct {
	Ports []struct {
		Enabled  string `xml:"enabled"`
		Protocol string `xml:"protocol"`
		Name     string `xml:"portType"`
		Internal string `xml:"internalPort"`
		External string `xml:"externalPort"`
		Status   string `xml:"status"`
	} `xml:",any"`
}

// VideoSealed implements drivers.VideoSealer. The document also holds the
// password itself: it is neither read nor logged.
func (Driver) VideoSealed(ctx context.Context, t drivers.Target) (on, known bool) {
	var doc struct {
		On string `xml:"streamEncrypteEnabled"` // spelled so by the devices
	}
	if err := getXML(ctx, httpauth.Client(t), t, isapiEZVIZ, &doc); err != nil {
		return false, false
	}
	s := strings.TrimSpace(doc.On)
	return isTrue(s), s != ""
}

// Security implements drivers.SecurityAuditor. It only reads.
func (Driver) Security(ctx context.Context, t drivers.Target) (*drivers.SecurityReport, error) {
	c := httpauth.Client(t)
	var di deviceInfo
	if err := getXML(ctx, c, t, "/ISAPI/System/deviceInfo", &di); err != nil {
		return nil, err
	}
	rep := &drivers.SecurityReport{
		Firmware:   strings.TrimSpace(strings.TrimSpace(di.FirmwareVersion) + " " + strings.TrimSpace(di.FirmwareBuild)),
		DeviceType: deviceClass(di.DeviceType),
	}

	// The EZVIZ document also holds the device's verification code: read
	// only <enabled>, never log the body.
	var ez enabledDoc
	switch err := getXML(ctx, c, t, isapiEZVIZ, &ez); {
	case err == nil:
		if ez.Enabled != "" {
			rep.P2P = &drivers.Toggle{Service: "Hik-Connect", Enabled: isTrue(ez.Enabled)}
		}
	case !errors.Is(err, drivers.ErrUnsupported):
		return nil, err
	}

	var up enabledDoc
	switch err := getXML(ctx, c, t, isapiUPnP, &up); {
	case err == nil:
		if up.Enabled != "" {
			rep.UPnP = &drivers.UPnPState{Enabled: isTrue(up.Enabled)}
		}
	case !errors.Is(err, drivers.ErrUnsupported):
		return nil, err
	}
	if rep.UPnP != nil && rep.UPnP.Enabled {
		var ports upnpPorts
		switch err := getXML(ctx, c, t, isapiUPnPPorts, &ports); {
		case err == nil:
			rep.UPnP.Mappings = mappings(ports)
		case !errors.Is(err, drivers.ErrUnsupported):
			return nil, err
		}
	}
	return rep, nil
}

func mappings(p upnpPorts) []drivers.PortMapping {
	var out []drivers.PortMapping
	for _, x := range p.Ports {
		if x.Enabled != "" && !isTrue(x.Enabled) {
			continue
		}
		in, err := strconv.Atoi(strings.TrimSpace(x.Internal))
		name := strings.TrimSpace(x.Name)
		if err != nil {
			// Some firmware names the service instead of the port.
			if name == "" {
				name = strings.TrimSpace(x.Internal)
			}
			in = 0
		}
		ex, _ := strconv.Atoi(strings.TrimSpace(x.External))
		if in == 0 && ex == 0 {
			continue
		}
		if in == 0 {
			in = ex
		}
		st := strings.ToLower(strings.TrimSpace(x.Status))
		out = append(out, drivers.PortMapping{
			Service:  strings.ToUpper(name),
			Protocol: strings.ToUpper(strings.TrimSpace(x.Protocol)),
			Internal: in,
			External: ex,
			Active:   st == "valid" || st == "success" || st == "effective",
		})
	}
	return out
}

func deviceClass(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	switch {
	case strings.Contains(s, "NVR"):
		return "nvr"
	case strings.Contains(s, "DVR"):
		return "dvr"
	case strings.HasPrefix(s, "IP"):
		return "ipc"
	}
	return ""
}

var enabledTrue = regexp.MustCompile(`<enabled>\s*true\s*</enabled>`)

// SecurityFix implements drivers.SecurityFixer: it reads the UPnP or EZVIZ
// document, sets its top-level <enabled> to false and PUTs it back, so the
// other fields stay as they are. Called only after the user confirmed it.
func (Driver) SecurityFix(ctx context.Context, t drivers.Target, action model.SecurityAction) error {
	var path string
	switch action {
	case model.ActionUPnPOff:
		path = isapiUPnP
	case model.ActionP2POff:
		path = isapiEZVIZ
	default:
		return drivers.ErrUnsupported
	}
	c := httpauth.Client(t)
	r, err := httpauth.Get(ctx, c, httpauth.BaseURL(t, 80)+path)
	if err != nil {
		return err
	}
	if err := check(r); err != nil {
		return err
	}
	loc := enabledTrue.FindIndex(r.Body)
	if loc == nil {
		return nil // already off
	}
	body := make([]byte, 0, len(r.Body)+1)
	body = append(body, r.Body[:loc[0]]...)
	body = append(body, "<enabled>false</enabled>"...)
	body = append(body, r.Body[loc[1]:]...)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, httpauth.BaseURL(t, 80)+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/xml")
	pr, err := httpauth.Do(c, req)
	if err != nil {
		return err
	}
	if err := check(pr); err != nil {
		return err
	}
	var rs responseStatus
	if xml.Unmarshal(pr.Body, &rs) == nil && rs.StatusCode != 0 && rs.StatusCode != 1 && rs.StatusCode != 7 {
		// 1 OK, 7 reboot required (the change is saved).
		return fmt.Errorf("hikvision: %s not accepted (status %d)", path, rs.StatusCode)
	}
	return nil
}
