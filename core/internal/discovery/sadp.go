package discovery

import (
	"bytes"
	"context"
	"encoding/xml"
	"net"
	"strconv"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Hikvision SADP (Search Active Devices Protocol), XML flavour: an inquiry
// goes to 239.255.255.250:37020 and devices answer to the same group and
// port, so a factory-new camera still on 192.168.1.64 is heard even when the
// PC is on another subnet. Older firmware also speaks a binary SADP on raw
// Ethernet (ethertype 0x8033); that needs raw sockets and is not used here.
var sadpGroup = &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 37020}

// SADPScanner implements Hikvision SADP.
type SADPScanner struct{}

func (SADPScanner) Name() string { return "sadp" }

func (s SADPScanner) Scan(ctx context.Context, iface net.Interface, out chan<- model.Found) error {
	return runProbe(ctx, iface, probeSpec{
		via:      s.Name(),
		dests:    func(*net.IPNet) []*net.UDPAddr { return []*net.UDPAddr{sadpGroup} },
		payloads: func() [][]byte { return [][]byte{sadpInquiry(strings.ToUpper(newUUID()))} },
		group:    sadpGroup,
		parse:    parseSADP,
	}, out)
}

func sadpInquiry(id string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<Probe><Uuid>` + id + `</Uuid><Types>inquiry</Types></Probe>`)
}

type sadpMatch struct {
	XMLName     xml.Name `xml:"ProbeMatch"`
	Types       string   `xml:"Types"`
	DeviceType  string   `xml:"DeviceType"`
	Description string   `xml:"DeviceDescription"`
	SerialNo    string   `xml:"DeviceSN"`
	CommandPort string   `xml:"CommandPort"`
	HTTPPort    string   `xml:"HttpPort"`
	MAC         string   `xml:"MAC"`
	IPv4        string   `xml:"IPv4Address"`
	Activated   string   `xml:"Activated"`
}

func parseSADP(data []byte, src *net.UDPAddr) (model.Found, bool) {
	// Our own inquiry (and other PCs' inquiries) arrive on the group too:
	// only ProbeMatch is an answer.
	if !bytes.Contains(data, []byte("<ProbeMatch")) {
		return model.Found{}, false
	}
	var m sadpMatch
	if err := xml.Unmarshal(data, &m); err != nil {
		return model.Found{}, false
	}
	if t := strings.ToLower(strings.TrimSpace(m.Types)); t != "" && t != "inquiry" && t != "hello" {
		// "update"/"reboot"… answers to other tools' commands are not
		// discovery results.
		return model.Found{}, false
	}
	// The datagram's source is the address we can actually reach; the
	// IPv4Address in the body is only a fallback.
	host := src.IP.To4()
	if host == nil {
		host = net.ParseIP(strings.TrimSpace(m.IPv4)).To4()
	}
	if host == nil || host.IsUnspecified() {
		return model.Found{}, false
	}
	f := model.Found{
		Vendor: model.VendorHikvision,
		Host:   host.String(),
		MAC:    normMAC(strings.TrimSpace(m.MAC)),
		Model:  strings.TrimSpace(m.Description),
		Serial: strings.TrimSpace(m.SerialNo),
	}
	if f.Model == "" {
		f.Model = strings.TrimSpace(m.DeviceType)
	}
	if p, err := strconv.Atoi(strings.TrimSpace(m.HTTPPort)); err == nil && p > 0 && p < 65536 {
		f.Port = p
	}
	switch strings.ToLower(strings.TrimSpace(m.Activated)) {
	case "true":
		t := true
		f.Activated = &t
	case "false":
		v := false
		f.Activated = &v
	}
	return f, true
}
