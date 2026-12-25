package app

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestExportText(t *testing.T) {
	in := exportedDevice{IP: "8K00000PAJC0000", Port: exportPort, UserName: "admin", PassWord: strings.Repeat("p", 60), DeviceName: "Cam Nhà", ChannelCount: 8}
	text, err := exportText(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(text, "\n") {
		if len(l) > 64 {
			t.Fatalf("line of %d", len(l))
		}
	}
	z, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(text, "\n", ""))
	if err != nil {
		t.Fatal(err)
	}
	r, err := gzip.NewReader(bytes.NewReader(z))
	if err != nil {
		t.Fatal(err)
	}
	j, _ := io.ReadAll(r)
	var out []exportedDevice
	if err := json.Unmarshal(j, &out); err != nil || len(out) != 1 || out[0] != in {
		t.Fatalf("%v %+v", err, out)
	}
}
