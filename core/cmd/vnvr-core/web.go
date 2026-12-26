package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/audit"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ipc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
	"github.com/vnvr-app/vnvr-desktop/core/internal/web"
)

// webConfig is the web interface (docs/reference/server.md), off unless --web is set.
type webConfig struct {
	Addr      string
	Cert, Key string
	PlainHTTP bool
	Hosts     []string
	Allow     []netip.Prefix
	Proxies   []netip.Prefix
	Roots     []string
	Dir       string // serve the interface from this folder, not the built-in one
}

// register adds the flags; the returned function reads them after parsing.
func (w *webConfig) register(f *flag.FlagSet) func() error {
	f.StringVar(&w.Addr, "web", "", "serve the web interface on this address, e.g. :8480 (off by default)")
	f.StringVar(&w.Cert, "web-cert", "", "TLS certificate of the web interface (default: self-signed, kept in the data directory)")
	f.StringVar(&w.Key, "web-key", "", "private key of --web-cert")
	f.BoolVar(&w.PlainHTTP, "web-http", false, "serve the web interface without TLS, to this computer and --web-trusted-proxy only")
	hosts := f.String("web-host", "", "comma-separated names this server is opened by, besides its IP addresses and host name")
	allow := f.String("web-allow", "", "comma-separated networks allowed besides the private ones, e.g. 100.64.0.0/10")
	proxies := f.String("web-trusted-proxy", "", "comma-separated addresses or networks of reverse proxies whose X-Forwarded-For is believed")
	roots := f.String("web-root", "", "comma-separated folders, besides --media-dir, that the web interface may use for recordings and backups")
	f.StringVar(&w.Dir, "web-dir", "", "folder with the built web interface (default: the one built into vnvr-core)")
	return func() error {
		w.Hosts = list(*hosts)
		var err error
		if w.Allow, err = prefixes(*allow); err != nil {
			return fmt.Errorf("--web-allow: %w", err)
		}
		if w.Proxies, err = prefixes(*proxies); err != nil {
			return fmt.Errorf("--web-trusted-proxy: %w", err)
		}
		for _, r := range list(*roots) {
			abs, err := filepath.Abs(r)
			if err != nil {
				return err
			}
			w.Roots = append(w.Roots, abs)
		}
		if (w.Cert == "") != (w.Key == "") {
			return errors.New("--web-cert and --web-key go together")
		}
		return nil
	}
}

func list(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func prefixes(s string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, v := range list(s) {
		if a, err := netip.ParseAddr(v); err == nil {
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
			continue
		}
		p, err := netip.ParsePrefix(v)
		if err != nil {
			return nil, err
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

// startWeb serves the web interface when --web is set.
func startWeb(c config, log *slog.Logger, srv *rpc.Server, gateway stream.Gateway, auditLog *audit.Log) (func(), error) {
	if c.Web.Addr == "" {
		return func() {}, nil
	}
	if err := os.MkdirAll(c.MediaDir, 0o755); err != nil {
		return nil, err
	}
	var assets fs.FS = web.Embedded()
	if c.Web.Dir != "" {
		assets = os.DirFS(c.Web.Dir)
	}
	media := ""
	if gateway != nil {
		media = gateway.Addr()
	}
	s, err := web.New(web.Options{Addr: c.Web.Addr, DataDir: c.DataDir, Version: version, Logger: log,
		CertFile: c.Web.Cert, KeyFile: c.Web.Key, PlainHTTP: c.Web.PlainHTTP, TrustedProxies: c.Web.Proxies,
		Hosts: c.Web.Hosts, Allow: c.Web.Allow, RPC: srv, MediaAddr: media,
		Roots: append([]string{c.MediaDir}, c.Web.Roots...), Assets: assets, Audit: auditLog.Record})
	if err != nil {
		return nil, err
	}
	return s.Close, nil
}

// webReset is `vnvr-core web-reset [--data-dir dir]`: forget the web password.
func webReset(args []string) int {
	f := flag.NewFlagSet("vnvr-core web-reset", flag.ContinueOnError)
	dir := f.String("data-dir", "", "data directory of the server")
	if err := f.Parse(args); err != nil {
		return 2
	}
	if *dir == "" {
		d, err := ipc.DefaultDataDir()
		if err != nil {
			fmt.Fprintln(os.Stderr, "vnvr-core:", err)
			return 1
		}
		*dir = d
	}
	if _, err := os.Stat(*dir); err != nil {
		fmt.Fprintln(os.Stderr, "vnvr-core:", err)
		return 1
	}
	code, err := web.Reset(*dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "vnvr-core:", err)
		return 1
	}
	fmt.Println("The web password is cleared. Setup code:", code)
	return 0
}
