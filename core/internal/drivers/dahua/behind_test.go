package dahua

import (
	"reflect"
	"testing"
)

func TestCameraHosts(t *testing.T) {
	const p = "table.RemoteDevice.uuid:System_CONFIG_NETCAMERA_INFO_"
	got := cameraHosts(map[string]string{
		p + "0.Address": "192.168.1.20", p + "0.Enable": "true", p + "0.UserName": "admin",
		p + "4.Address": "192.168.1.249", p + "4.ProtocolType": "Onvif", p + "4.DeviceType": "IPC",
		p + "5.Address": "192.168.1.30", p + "5.Enable": "false",
		p + "6.Address":                         "0.0.0.0",
		p + "x.Address":                         "192.168.1.31",
		"table.RemoteDevice.uuid:other.Address": "192.168.1.32",
	})
	if want := (map[int]Behind{1: {Host: "192.168.1.20"}, 5: {Host: "192.168.1.249", Protocol: "Onvif", Model: "IPC"}}); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}
