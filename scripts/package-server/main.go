// Command package-server turns the output of scripts/build-server.sh into the
// files a release offers: per architecture a .deb and a .tar.gz, and
// SHA256SUMS-server.txt over all of them. It needs no Debian tools, so it runs anywhere.
//
//	go -C scripts/package-server run . -version 0.5.1 [-arch amd64,arm64]
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type file struct {
	name string // path inside the archive, without a leading "./"
	data []byte
	mode int64
}

func main() {
	root := flag.String("root", "../..", "repository root")
	version := flag.String("version", "", "version of the packages")
	arches := flag.String("arch", "amd64,arm64", "architectures, comma separated")
	flag.Parse()
	if err := run(*root, *version, strings.Split(*arches, ",")); err != nil {
		fmt.Fprintln(os.Stderr, "package-server:", err)
		os.Exit(1)
	}
}

func run(root, version string, arches []string) error {
	if version == "" || version[0] < '0' || version[0] > '9' {
		return fmt.Errorf("-version must start with a digit, got %q", version)
	}
	out := filepath.Join(root, "dist", "server", "packages")
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	var made []string
	for _, arch := range arches {
		program, err := readTree(filepath.Join(root, "dist", "server", "linux_"+arch))
		if err != nil {
			return err
		}
		for _, need := range []string{"vnvr-core", "go2rtc"} {
			if !has(program, need) {
				return fmt.Errorf("linux_%s has no %s: run scripts/build-server.sh first", arch, need)
			}
		}
		pkg := filepath.Join(root, "packaging", "linux")
		deb, err := debPackage(pkg, version, arch, program)
		if err != nil {
			return err
		}
		tgz, err := tarball(pkg, version, arch, program)
		if err != nil {
			return err
		}
		for name, data := range map[string][]byte{
			fmt.Sprintf("vnvr-server_%s_%s.deb", version, arch):          deb,
			fmt.Sprintf("vnvr-server_%s_linux_%s.tar.gz", version, arch): tgz,
		} {
			if err := os.WriteFile(filepath.Join(out, name), data, 0o644); err != nil {
				return err
			}
			made = append(made, name)
		}
	}
	sort.Strings(made)
	var sums strings.Builder
	for _, name := range made {
		data, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			return err
		}
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(data), name)
	}
	fmt.Print(sums.String())
	return os.WriteFile(filepath.Join(out, "SHA256SUMS-server.txt"), []byte(sums.String()), 0o644)
}

// readTree reads the built program; the binaries are executable whatever
// the file system they were built on says.
func readTree(dir string) ([]file, error) {
	var files []file
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		f := file{name: filepath.ToSlash(rel), data: data, mode: 0o644}
		if f.name == "vnvr-core" || f.name == "go2rtc" || f.name == "vnvr-ai" || f.name == "ffmpeg" {
			f.mode = 0o755
		}
		files = append(files, f)
		return nil
	})
	return files, err
}

func has(files []file, name string) bool {
	for _, f := range files {
		if f.name == name {
			return true
		}
	}
	return false
}

// text reads a packaging file with LF line ends.
func text(dir, name string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(dir, name))
	return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")), err
}

func debPackage(pkg, version, arch string, program []file) ([]byte, error) {
	var data []file
	size := 0
	for _, f := range program {
		data = append(data, file{"opt/vnvr/" + f.name, f.data, f.mode})
		size += len(f.data)
	}
	for src, dst := range map[string]string{"vnvr.service": "lib/systemd/system/vnvr.service", "vnvr.default": "etc/default/vnvr"} {
		b, err := text(pkg, src)
		if err != nil {
			return nil, err
		}
		data = append(data, file{dst, b, 0o644})
	}
	if b, err := text(pkg, "vnvr-vm.conf"); err == nil {
		data = append(data, file{"usr/share/doc/vnvr-server/vnvr-vm.conf", b, 0o644})
	}
	control := []file{
		{name: "control", mode: 0o644, data: []byte(fmt.Sprintf(`Package: vnvr-server
Version: %s
Architecture: %s
Maintainer: VNVR <support@vnvr.app>
Installed-Size: %d
Depends: passwd, ca-certificates, tzdata, libc6, libstdc++6
Section: video
Priority: optional
Homepage: https://vnvr.app
Description: VNVR Server: camera recording managed in the browser
 Records and shows IP cameras on the local network, and is the Hub for
 VNVR on phones. Managed in a web browser on port 8480.
`, version, arch, (size+1023)/1024))},
		// The user's flags survive upgrades.
		{name: "conffiles", mode: 0o644, data: []byte("/etc/default/vnvr\n")},
	}
	for _, script := range []string{"postinst", "prerm", "postrm"} {
		b, err := text(pkg, script)
		if err != nil {
			return nil, err
		}
		control = append(control, file{script, b, 0o755})
	}
	controlTar, err := archive(control)
	if err != nil {
		return nil, err
	}
	dataTar, err := archive(data)
	if err != nil {
		return nil, err
	}
	// A .deb is an ar archive of these three, in this order.
	var deb bytes.Buffer
	deb.WriteString("!<arch>\n")
	for _, m := range []file{
		{name: "debian-binary", data: []byte("2.0\n")},
		{name: "control.tar.gz", data: controlTar},
		{name: "data.tar.gz", data: dataTar},
	} {
		fmt.Fprintf(&deb, "%-16s%-12d%-6d%-6d%-8s%-10d`\n", m.name, 0, 0, 0, "100644", len(m.data))
		deb.Write(m.data)
		if len(m.data)%2 == 1 {
			deb.WriteByte('\n')
		}
	}
	return deb.Bytes(), nil
}

func tarball(pkg, version, arch string, program []file) ([]byte, error) {
	top := fmt.Sprintf("vnvr-server_%s_linux_%s/", version, arch)
	var files []file
	for _, f := range program {
		files = append(files, file{top + f.name, f.data, f.mode})
	}
	for _, name := range []string{"vnvr.service", "vnvr.default"} {
		b, err := text(pkg, name)
		if err != nil {
			return nil, err
		}
		files = append(files, file{top + name, b, 0o644})
	}
	if b, err := text(pkg, "vnvr-vm.conf"); err == nil {
		files = append(files, file{top + "vnvr-vm.conf", b, 0o644})
	}
	return archive(files)
}

// archive writes files and their parent folders as a .tar.gz owned by root,
// the same bytes for the same input.
func archive(files []file) ([]byte, error) {
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	tw := tar.NewWriter(zw)
	epoch := time.Unix(0, 0)
	dirs := map[string]bool{}
	var folder func(string) error
	folder = func(d string) error {
		if d == "." || dirs[d] {
			return nil
		}
		if err := folder(path.Dir(d)); err != nil {
			return err
		}
		dirs[d] = true
		return tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: "./" + d + "/", Mode: 0o755, ModTime: epoch, Uname: "root", Gname: "root"})
	}
	for _, f := range files {
		if err := folder(path.Dir(f.name)); err != nil {
			return nil, err
		}
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "./" + f.name, Mode: f.mode, Size: int64(len(f.data)), ModTime: epoch, Uname: "root", Gname: "root"}); err != nil {
			return nil, err
		}
		if _, err := io.Copy(tw, bytes.NewReader(f.data)); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
