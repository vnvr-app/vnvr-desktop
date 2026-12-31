package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"vnvr.service", "vnvr.default", "vnvr-vm.conf", "postinst", "prerm", "postrm"} {
		write("packaging/linux/"+n, "x\r\n")
	}
	write("dist/server/linux_amd64/vnvr-core", "core")
	write("dist/server/linux_amd64/licenses/LICENSE", "l")
	if err := run(root, "1.2.3", []string{"amd64"}); err == nil {
		t.Fatal("packaged without go2rtc")
	}
	write("dist/server/linux_amd64/go2rtc", "g")
	if err := run(root, "v1", []string{"amd64"}); err == nil {
		t.Fatal("accepted a version that is not one")
	}
	if err := run(root, "1.2.3", []string{"amd64"}); err != nil {
		t.Fatal(err)
	}
	sums, err := os.ReadFile(filepath.Join(root, "dist/server/packages/SHA256SUMS-server.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"vnvr-server_1.2.3_amd64.deb", "vnvr-server_1.2.3_linux_amd64.tar.gz"} {
		if !strings.Contains(string(sums), "  "+name+"\n") {
			t.Errorf("the checksums lack %s:\n%s", name, sums)
		}
	}
	deb, _ := os.ReadFile(filepath.Join(root, "dist/server/packages/vnvr-server_1.2.3_amd64.deb"))
	if !strings.HasPrefix(string(deb), "!<arch>\ndebian-binary") {
		t.Error("not an ar archive")
	}
}
