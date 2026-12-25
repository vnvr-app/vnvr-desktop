// Package security turns what the drivers read from a device, plus a few
// generic checks, into plain-language findings for the security health check
// (docs/reference/local-rpc.md security.*). It informs: whether a
// device is on the internet is the user's choice, so a vendor cloud that is
// on is info, and warn/critical are kept for risks nobody chooses on purpose.
package security

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Input is everything known about one device for one check.
type Input struct {
	Vendor model.Vendor
	Creds  model.Credentials
	// CredsOK: the device accepted the stored credentials during this check.
	// The password is judged only then.
	CredsOK bool
	// Report is the driver's report; nil when the driver has none or failed.
	Report *drivers.SecurityReport
	// Firmware is the firmware string stored at probe time, used when the
	// report has none.
	Firmware string
	// Open is the port check; nil when it was not run (device behind the
	// vendor cloud, so there is no address to connect to).
	Open map[string]bool
	// HTTPS: the core reaches the device's web API over HTTPS.
	HTTPS bool
	// ONVIFAnonymous is nil when it could not be checked.
	ONVIFAnonymous *bool
	// ViaVendorCloud: VNVR itself reaches the device through the vendor's
	// P2P, so turning P2P off is never offered.
	ViaVendorCloud bool
	// CanFix lists the actions the driver can apply.
	CanFix []model.SecurityAction
}

// Audit returns the findings for in, most severe first, and what was checked.
func Audit(in Input, vulns []Vuln) (findings []model.SecurityFinding, checked []string) {
	add := func(f model.SecurityFinding) { findings = append(findings, f) }
	r := in.Report
	if r != nil && r.P2P != nil {
		checked = append(checked, "p2p")
		if r.P2P.Enabled {
			f := model.SecurityFinding{
				ID:       "p2p",
				Severity: model.SeverityInfo,
				Title:    "Vendor cloud (P2P) is on",
				Detail:   "Your device is reachable through the vendor's cloud ({service}). That's fine if you use the vendor app; choose LAN only if you don't.",
				Fix:      "To view cameras away from home without the vendor's cloud, use VNVR Hub.",
				Params:   map[string]string{"service": serviceName(r.P2P.Service)},
			}
			if in.ViaVendorCloud {
				f.Detail = "VNVR reaches this device through the vendor's cloud ({service}), so it stays on."
				f.Fix = "Nothing to do. To stop using the vendor's cloud, add the device by its address in your network and use VNVR Hub away from home."
			} else if slices.Contains(in.CanFix, model.ActionP2POff) {
				f.Action = model.ActionP2POff
			}
			add(f)
		}
	}
	if r != nil && r.UPnP != nil {
		checked = append(checked, "upnp")
		if r.UPnP.Enabled {
			f := model.SecurityFinding{
				ID:       "upnp",
				Severity: model.SeverityWarn,
				Title:    "UPnP can open ports on your router",
				Detail:   "The device can ask your router to open ports to the internet without you seeing it.",
				Fix:      "Turn UPnP off on the device. If you want a port open, forward it on the router yourself.",
			}
			if ports := mappedPorts(r.UPnP.Mappings); ports != "" {
				f.Title = "UPnP opened ports on your router"
				f.Detail = "The device asked your router to open these ports to the internet: {ports}."
				f.Params = map[string]string{"ports": ports}
			}
			if slices.Contains(in.CanFix, model.ActionUPnPOff) {
				f.Action = model.ActionUPnPOff
			}
			add(f)
		}
	}
	if in.CredsOK {
		checked = append(checked, "password")
		switch PasswordStrength(in.Vendor, in.Creds) {
		case "default":
			add(model.SecurityFinding{
				ID:       "password.default",
				Severity: model.SeverityCritical,
				Title:    "The device uses a factory default password",
				Detail:   "Default passwords are published. Anyone who can reach the device can log in with it.",
				Fix:      "Change the password on the device to a long one you don't use elsewhere, then update it in VNVR.",
			})
		case "weak":
			add(model.SecurityFinding{
				ID:       "password.weak",
				Severity: model.SeverityWarn,
				Title:    "The device password is easy to guess",
				Detail:   "It is short, common, only digits or the same as the user name.",
				Fix:      "Change the password on the device to a long one you don't use elsewhere, then update it in VNVR.",
			})
		}
	}
	fw, devType := in.Firmware, ""
	if r != nil {
		if r.Firmware != "" {
			fw = r.Firmware
		}
		devType = r.DeviceType
	}
	if build, ok := BuildDate(fw); ok {
		checked = append(checked, "firmware")
		for _, m := range MatchVulns(vulns, in.Vendor, devType, fw) {
			f := model.SecurityFinding{
				ID:        "firmware." + m.ID,
				Severity:  m.Severity,
				Title:     "Firmware with a known vulnerability",
				Detail:    "{cve} (severity score {cvss}) affects firmware built before {before}. This device's firmware was built on {build}.",
				Fix:       "Update the firmware from the vendor's support site. The advisory lists the fixed version for each model.",
				Uncertain: m.Uncertain,
				Links:     m.Links,
				Params: map[string]string{
					"cve":     m.ID,
					"cvss":    strconv.FormatFloat(m.CVSS, 'f', 1, 64),
					"before":  m.BuildBefore,
					"build":   build.Format("2006-01-02"),
					"summary": m.Summary,
				},
			}
			if m.Uncertain {
				f.Title = "Firmware may have a known vulnerability"
				f.Detail = "{cve} (severity score {cvss}) affects some models with firmware built before {before}. This device's firmware was built on {build}; check the advisory for your model."
			}
			if m.KEV {
				f.Params["kev"] = "true"
			}
			add(f)
		}
	}
	if in.Open != nil {
		checked = append(checked, "ports")
		if in.Open["telnet"] {
			add(model.SecurityFinding{
				ID:       "telnet",
				Severity: model.SeverityWarn,
				Title:    "Telnet is open",
				Detail:   "Telnet sends passwords unencrypted and is a common way for botnets to take over cameras.",
				Fix:      "Turn Telnet off in the device settings. If there is no setting for it, update the firmware.",
			})
		}
		if in.Open["ssh"] {
			add(model.SecurityFinding{
				ID:       "ssh",
				Severity: model.SeverityInfo,
				Title:    "SSH is open",
				Detail:   "SSH lets anyone with the password run commands on the device. Keep it on only if someone needs it.",
				Fix:      "Turn SSH off in the device settings if nobody uses it.",
			})
		}
		if !in.HTTPS && !in.Open["https"] {
			add(model.SecurityFinding{
				ID:       "http",
				Severity: model.SeverityInfo,
				Title:    "The device's web page uses plain HTTP",
				Detail:   "Passwords typed into it can be read by others on the same network.",
				Fix:      "Turn on HTTPS in the device's network settings if it has it.",
			})
		}
	}
	if in.ONVIFAnonymous != nil {
		checked = append(checked, "onvif")
		if *in.ONVIFAnonymous {
			add(model.SecurityFinding{
				ID:       "onvif.anonymous",
				Severity: model.SeverityWarn,
				Title:    "ONVIF works without a password",
				Detail:   "Anyone on your network can read the device's settings and video addresses through ONVIF.",
				Fix:      "Turn on ONVIF authentication in the device settings (often under Network or Security).",
			})
		}
	}
	sort.SliceStable(findings, func(i, j int) bool { return findings[i].Severity.Rank() > findings[j].Severity.Rank() })
	if findings == nil {
		findings = []model.SecurityFinding{}
	}
	if checked == nil {
		checked = []string{}
	}
	return findings, checked
}

func serviceName(s string) string {
	if s == "" {
		return "P2P"
	}
	return s
}

// mappedPorts lists the mappings the router accepted, or every enabled one
// when the device does not say: "8080→80 (HTTP), 554→554 (RTSP)".
func mappedPorts(ms []drivers.PortMapping) string {
	var active []drivers.PortMapping
	for _, m := range ms {
		if m.Active {
			active = append(active, m)
		}
	}
	if len(active) == 0 {
		active = ms
	}
	parts := make([]string, 0, len(active))
	for _, m := range active {
		p := fmt.Sprintf("%d→%d", m.External, m.Internal)
		if m.External == 0 || m.External == m.Internal {
			p = strconv.Itoa(m.Internal)
		}
		if m.Service != "" {
			p += " (" + m.Service + ")"
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, ", ")
}

// Fingerprint identifies a finding together with what it says, so "Keep as
// is" lasts until the finding changes (other ports, another CVE, …).
func Fingerprint(f model.SecurityFinding) string {
	keys := make([]string, 0, len(f.Params))
	for k := range f.Params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(f.ID)
	b.WriteString("|")
	b.WriteString(string(f.Severity))
	for _, k := range keys {
		b.WriteString("|" + k + "=" + f.Params[k])
	}
	return b.String()
}
