package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/pairing"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// The Dahua / KBVision phone apps add a device from an "export" code: base64
// (lines of 64) of a gzipped JSON list. The field names are theirs. The
// login is in it, readable by anyone who sees the code, so the code is only
// drawn here and never sent to another computer.

type exportedDevice struct {
	IP            string `json:"ip"` // the serial number, for P2P
	Port          int    `json:"port"`
	UserName      string `json:"userName"`
	PassWord      string `json:"passWord"`
	DeviceName    string `json:"deviceName"`
	DeviceType    int    `json:"deviceType"`
	ChannelCount  int    `json:"channelCount"`
	PreviewType   int    `json:"previewType"`
	PlaybackType  int    `json:"playbackType"`
	ModuleType    int    `json:"moduleType"`
	IsSupportZero bool   `json:"isSupportZero"`
}

// exportPort is the recorder's port for the vendor's own protocol.
const exportPort = 37777

var errNoExport = rpc.NewError(rpc.CodeUnsupported, "Only Dahua and KBVision devices with a known serial number can be exported")

func exportText(d exportedDevice) (string, error) {
	j, err := json.Marshal([]exportedDevice{d})
	if err != nil {
		return "", err
	}
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	if _, err := w.Write(j); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	b := base64.StdEncoding.EncodeToString(z.Bytes())
	var lines []string
	for ; len(b) > 64; b = b[64:] {
		lines = append(lines, b[:64])
	}
	return strings.Join(append(lines, b), "\n"), nil
}

func (a *App) devicesExportQR(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.DeviceIDParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.DeviceID == "" {
		return nil, invalid("Invalid parameters")
	}
	d, err := a.d.Store.GetDevice(ctx, p.DeviceID)
	if err != nil {
		return nil, mapErr(err)
	}
	serial := d.CloudSerial
	if serial == "" {
		serial = d.Info.Serial
	}
	if d.Info.Vendor != model.VendorDahua || serial == "" {
		return nil, errNoExport
	}
	c, err := a.creds(d.ID)
	if err != nil {
		return nil, mapErr(err)
	}
	text, err := exportText(exportedDevice{IP: serial, Port: exportPort, UserName: c.Username, PassWord: c.Password, DeviceName: d.Name,
		ChannelCount: max(len(d.Channels), d.Info.ChannelCount, 1), PreviewType: 1, PlaybackType: 1})
	if err != nil {
		return nil, err
	}
	path, size, err := pairing.QRPath(text)
	if err != nil {
		return nil, err
	}
	return rpc.DeviceExportQR{QR: path, QRSize: size, Serial: serial, Name: d.Name}, nil
}
