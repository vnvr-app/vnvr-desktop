package security

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Vuln is one entry of the bundled list of firmware with known
// vulnerabilities (vulns.json). Matching uses only what the device reports:
// vendor, device type and firmware build date. Vendors list affected
// versions per model, so most ranges are a conservative estimate and marked
// Uncertain; the UI then says "may be affected" and links the advisory.
type Vuln struct {
	ID      string       `json:"id"` // CVE id
	Vendor  model.Vendor `json:"vendor"`
	Summary string       `json:"summary"`
	// DeviceTypes limits the match ("ipc", "nvr", "dvr"); empty: any type.
	// A device of unknown type matches, as uncertain.
	DeviceTypes []string `json:"deviceTypes,omitempty"`
	// BuildBefore (YYYY-MM-DD): builds before this date are affected.
	BuildBefore string `json:"buildBefore"`
	// BuildFrom (YYYY-MM-DD), optional: builds before this date are not.
	BuildFrom string                 `json:"buildFrom,omitempty"`
	Severity  model.SecuritySeverity `json:"severity"`
	CVSS      float64                `json:"cvss"`
	// KEV: listed in CISA's Known Exploited Vulnerabilities catalog.
	KEV       bool                 `json:"kev,omitempty"`
	Uncertain bool                 `json:"uncertain,omitempty"`
	Links     []model.SecurityLink `json:"links"`
	Note      string               `json:"note,omitempty"`
}

//go:embed vulns.json
var vulnsJSON []byte

// Vulns is the bundled list, loaded once.
var Vulns = mustVulns(vulnsJSON)

func mustVulns(b []byte) []Vuln {
	var doc struct {
		Vulns []Vuln `json:"vulns"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		panic(fmt.Sprintf("security: vulns.json: %v", err))
	}
	for _, v := range doc.Vulns {
		if _, err := time.Parse(time.DateOnly, v.BuildBefore); err != nil || v.ID == "" || len(v.Links) == 0 || v.Severity.Rank() < 2 {
			panic(fmt.Sprintf("security: vulns.json: bad entry %q", v.ID))
		}
	}
	return doc.Vulns
}

var (
	dahuaBuild = regexp.MustCompile(`(?i)build\s*[:=]?\s*(\d{4})-(\d{2})-(\d{2})`)
	hikBuild   = regexp.MustCompile(`(?i)build\s*(\d{2})(\d{2})(\d{2})\b`)
	// Dahua versions also end in ".R.210705" (YYMMDD).
	dahuaSuffix = regexp.MustCompile(`\.R\.(\d{2})(\d{2})(\d{2})\b`)
)

// BuildDate reads the build date from a firmware string: Dahua prints
// "…,build:2021-03-10" or "….R.210705", Hikvision "V5.5.0 build 170725"
// (YYMMDD).
func BuildDate(firmware string) (time.Time, bool) {
	if m := dahuaBuild.FindStringSubmatch(firmware); m != nil {
		t, err := time.Parse(time.DateOnly, m[1]+"-"+m[2]+"-"+m[3])
		return t, err == nil
	}
	m := hikBuild.FindStringSubmatch(firmware)
	if m == nil {
		m = dahuaSuffix.FindStringSubmatch(firmware)
	}
	if m != nil {
		t, err := time.Parse(time.DateOnly, "20"+m[1]+"-"+m[2]+"-"+m[3])
		return t, err == nil
	}
	return time.Time{}, false
}

// MatchVulns returns the entries that match a device. An entry matches when
// the vendor is the same, the build date is in its range and the device type
// is listed (or the entry does not say). A device of unknown type matches as
// uncertain.
func MatchVulns(list []Vuln, v model.Vendor, deviceType, firmware string) []VulnMatch {
	build, ok := BuildDate(firmware)
	if !ok {
		return nil
	}
	var out []VulnMatch
	for _, e := range list {
		if e.Vendor != v {
			continue
		}
		before, _ := time.Parse(time.DateOnly, e.BuildBefore)
		if !build.Before(before) {
			continue
		}
		if e.BuildFrom != "" {
			if from, err := time.Parse(time.DateOnly, e.BuildFrom); err == nil && build.Before(from) {
				continue
			}
		}
		uncertain := e.Uncertain
		if len(e.DeviceTypes) > 0 {
			if deviceType == "" {
				uncertain = true
			} else if !slices.Contains(e.DeviceTypes, strings.ToLower(deviceType)) {
				continue
			}
		}
		out = append(out, VulnMatch{Vuln: e, Uncertain: uncertain})
	}
	return out
}

// VulnMatch is a matching entry and whether the match is a best estimate.
type VulnMatch struct {
	Vuln
	Uncertain bool
}
