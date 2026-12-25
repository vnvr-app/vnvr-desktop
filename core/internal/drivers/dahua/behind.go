package dahua

import (
	"context"
	"net"
	"strconv"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
)

// Behind is a network camera as its recorder has it set up.
type Behind struct {
	Host     string
	Protocol string // how the recorder talks to it: Dahua2, Private3, Onvif
	Model    string
}

// CameraHosts returns the network camera behind each channel
// (from 1) of a recorder, as the recorder has it set up. It only reads.
func CameraHosts(ctx context.Context, t drivers.Target) (map[int]Behind, error) {
	kv, err := getKV(ctx, httpauth.Client(t), t, "/cgi-bin/configManager.cgi?action=getConfig&name=RemoteDevice")
	if err != nil {
		return nil, err
	}
	return cameraHosts(kv), nil
}

// The keys end in the channel from 0:
// table.RemoteDevice.uuid:System_CONFIG_NETCAMERA_INFO_4.Address=192.168.1.9
func cameraHosts(kv map[string]string) map[int]Behind {
	out := map[int]Behind{}
	for k, v := range kv {
		id, ok := strings.CutSuffix(k, ".Address")
		if !ok || !strings.HasPrefix(id, "table.RemoteDevice.") || strings.EqualFold(kv[id+".Enable"], "false") {
			continue
		}
		at := strings.LastIndex(id, "_INFO_")
		if at < 0 {
			continue
		}
		n, err := strconv.Atoi(id[at+len("_INFO_"):])
		ip := net.ParseIP(strings.TrimSpace(v))
		if err != nil || n < 0 || n >= maxChannel || ip == nil || ip.IsUnspecified() {
			continue
		}
		out[n+1] = Behind{Host: ip.String(), Protocol: kv[id+".ProtocolType"], Model: kv[id+".DeviceType"]}
	}
	return out
}
