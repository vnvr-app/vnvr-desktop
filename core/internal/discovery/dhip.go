package discovery

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Dahua DHIP discovery: a 32-byte "DHIP" header followed by a JSON-RPC style
// body {"method":"DHDiscover.search",...}, sent on UDP 37810 to the group
// 239.255.255.251 and to the subnet broadcast address. Devices answer with
// method "client.notifyDevInfo", to the group or straight to the sender.
var dhipGroup = &net.UDPAddr{IP: net.IPv4(239, 255, 255, 251), Port: 37810}

const dhipPort = 37810

var dhipMagic = []byte{0x20, 0x00, 0x00, 0x00, 'D', 'H', 'I', 'P'}

const dhipHeaderLen = 32

// DHIPScanner implements Dahua DHIP discovery.
type DHIPScanner struct{}

func (DHIPScanner) Name() string { return "dhip" }

func (s DHIPScanner) Scan(ctx context.Context, iface net.Interface, out chan<- model.Found) error {
	return runProbe(ctx, iface, probeSpec{
		via: s.Name(),
		dests: func(ipnet *net.IPNet) []*net.UDPAddr {
			d := []*net.UDPAddr{dhipGroup}
			if b := broadcastAddr(ipnet); b != nil && !b.Equal(ipnet.IP) {
				d = append(d, &net.UDPAddr{IP: b, Port: dhipPort})
			}
			return d
		},
		payloads: func() [][]byte { return [][]byte{dhipSearch()} },
		group:    dhipGroup,
		parse:    parseDHIP,
	}, out)
}

// dhipPacket frames body with the DHIP header: magic, session id, request id,
// body length, 0, body length, 0 (all little-endian uint32).
func dhipPacket(session, id uint32, body []byte) []byte {
	p := make([]byte, dhipHeaderLen, dhipHeaderLen+len(body))
	copy(p, dhipMagic)
	binary.LittleEndian.PutUint32(p[8:], session)
	binary.LittleEndian.PutUint32(p[12:], id)
	binary.LittleEndian.PutUint32(p[16:], uint32(len(body)))
	binary.LittleEndian.PutUint32(p[24:], uint32(len(body)))
	return append(p, body...)
}

func dhipSearch() []byte {
	return dhipPacket(0, 2, []byte(`{"method":"DHDiscover.search","params":{"mac":"","uni":1}}`))
}

type dhipMessage struct {
	Method string `json:"method"`
	MAC    string `json:"mac"`
	Params struct {
		DeviceInfo *struct {
			DeviceType  string `json:"DeviceType"`
			DeviceClass string `json:"DeviceClass"`
			SerialNo    string `json:"SerialNo"`
			MAC         string `json:"Mac"`
			HTTPPort    int    `json:"HttpPort"`
			// Init is the setup state: low two bits 1 = not set up yet
			// (no account), 2 = set up (one unit read 405, then 406).
			Init *int `json:"Init"`
			IPv4 struct {
				IPAddress string `json:"IPAddress"`
			} `json:"IPv4Address"`
		} `json:"deviceInfo"`
	} `json:"params"`
}

// dhipBody returns the JSON body of a DHIP datagram.
func dhipBody(data []byte) ([]byte, bool) {
	if len(data) >= dhipHeaderLen && bytes.Equal(data[:len(dhipMagic)], dhipMagic) {
		n := int(binary.LittleEndian.Uint32(data[16:20]))
		body := data[dhipHeaderLen:]
		if n > 0 && n <= len(body) {
			body = body[:n]
		}
		return body, true
	}
	return nil, false
}

func parseDHIP(data []byte, src *net.UDPAddr) (model.Found, bool) {
	body, ok := dhipBody(data)
	if !ok {
		return model.Found{}, false
	}
	// Some firmware pads the body with NULs.
	body = bytes.TrimRight(body, "\x00")
	var m dhipMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return model.Found{}, false
	}
	di := m.Params.DeviceInfo
	if m.Method != "client.notifyDevInfo" || di == nil {
		// Searches from us or other PCs land on the group too.
		return model.Found{}, false
	}
	host := src.IP.To4()
	if host == nil {
		host = net.ParseIP(strings.TrimSpace(di.IPv4.IPAddress)).To4()
	}
	if host == nil || host.IsUnspecified() {
		return model.Found{}, false
	}
	f := model.Found{
		Vendor: model.VendorDahua,
		Host:   host.String(),
		MAC:    normMAC(di.MAC),
		Model:  strings.TrimSpace(di.DeviceType),
		Serial: strings.TrimSpace(di.SerialNo),
	}
	if f.MAC == "" {
		f.MAC = normMAC(m.MAC)
	}
	if f.Model == "" {
		f.Model = strings.TrimSpace(di.DeviceClass)
	}
	if di.Init != nil {
		switch *di.Init & 3 {
		case 1:
			v := false
			f.Activated = &v
		case 2:
			v := true
			f.Activated = &v
		}
	}
	if di.HTTPPort > 0 && di.HTTPPort < 65536 {
		f.Port = di.HTTPPort
	}
	return f, true
}
