// Command vnvr-relay is the VNVR Relay signaling server
// (docs/reference/hub-protocol.md). Configuration comes from the environment
// (see .env.example); TLS is terminated by Caddy in docker-compose.yml.
//
// For development on one machine, DEV_TURN=0.0.0.0:3478 also runs a TURN
// server checking the same credentials as coturn, so the TURN path can be
// tested without Docker:
//
//	TURN_SECRET=dev DEV_TURN=0.0.0.0:3478 go run ./cmd/vnvr-relay
//
// TURN usage per Hub (docs/reference/relay-licence.md) comes from the dev TURN,
// or from coturn's Redis statsdb (TURN_STATS_REDIS), and is kept in
// USAGE_FILE.
//
// CF_TURN_KEY_ID and CF_TURN_KEY_SECRET give sessions Cloudflare's TURN
// instead, with TURN_URLS as the fallback (docs/reference/relay-licence.md).
// "vnvr-relay check-cloudflare" tests those settings and exits.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vnvr-app/vnvr-desktop/relay/internal/coturnstats"
	"github.com/vnvr-app/vnvr-desktop/relay/internal/devturn"
	"github.com/vnvr-app/vnvr-desktop/relay/internal/licence"
	"github.com/vnvr-app/vnvr-desktop/relay/internal/server"
	"github.com/vnvr-app/vnvr-desktop/relay/internal/usage"
)

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	v := env(k, "")
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		fmt.Fprintf(os.Stderr, "vnvr-relay: %s must be a number\n", k)
		os.Exit(2)
	}
	return n
}

// parseBytes reads "5000000000", "5GB", "500MB" or "1.5TB" (powers of 10).
func parseBytes(v string) (int64, error) {
	v = strings.ToUpper(strings.TrimSpace(v))
	mult := 1.0
	for _, u := range []struct {
		s string
		m float64
	}{{"TB", 1e12}, {"GB", 1e9}, {"MB", 1e6}, {"KB", 1e3}, {"B", 1}} {
		if strings.HasSuffix(v, u.s) {
			v, mult = strings.TrimSpace(strings.TrimSuffix(v, u.s)), u.m
			break
		}
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 0 {
		return 0, errors.New("not a byte count")
	}
	return int64(f * mult), nil
}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if len(os.Args) > 1 {
		if os.Args[1] != "check-cloudflare" {
			fmt.Fprintln(os.Stderr, "usage: vnvr-relay [check-cloudflare]")
			os.Exit(2)
		}
		if !checkCloudflare(os.Stdout) {
			os.Exit(1)
		}
		return
	}
	if err := run(log); err != nil {
		log.Error("relay stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	addr := env("LISTEN_ADDR", "127.0.0.1:8090")
	secret := env("TURN_SECRET", "")
	var urls []string
	for _, u := range strings.Split(env("TURN_URLS", ""), ",") {
		if u = strings.TrimSpace(u); u != "" {
			urls = append(urls, u)
		}
	}
	byteCap, err := parseBytes(env("LIMIT_TURN_BYTES_PER_GW_PER_MONTH", "0"))
	if err != nil {
		return fmt.Errorf("LIMIT_TURN_BYTES_PER_GW_PER_MONTH: %w", err)
	}
	keys, err := licence.ParsePublicKeys(env("LICENCE_PUBLIC_KEY", ""))
	if err != nil {
		return fmt.Errorf("LICENCE_PUBLIC_KEY: %w", err)
	}
	freeKeys, err := licence.ParsePublicKeys(env("FREE_LICENCE_PUBLIC_KEY", ""))
	if err != nil {
		return fmt.Errorf("FREE_LICENCE_PUBLIC_KEY: %w", err)
	}
	// The account page's API reads an account's usage with this token.
	usageToken := env("USAGE_API_TOKEN", "")
	if usageToken != "" && len(usageToken) < 32 {
		return errors.New("USAGE_API_TOKEN must be at least 32 characters (openssl rand -hex 32)")
	}
	requireLicence := env("TURN_REQUIRE_LICENCE", "") == "1"
	if requireLicence && len(keys)+len(freeKeys) == 0 {
		return errors.New("TURN_REQUIRE_LICENCE needs LICENCE_PUBLIC_KEY or FREE_LICENCE_PUBLIC_KEY, else no Hub gets TURN")
	}
	signalLicence := env("SIGNAL_REQUIRE_LICENCE", "") == "1"
	if signalLicence && len(keys)+len(freeKeys) == 0 {
		return errors.New("SIGNAL_REQUIRE_LICENCE needs LICENCE_PUBLIC_KEY or FREE_LICENCE_PUBLIC_KEY, else no Hub can connect")
	}
	revoked := map[string]bool{}
	for _, id := range strings.Split(env("LICENCE_REVOKED", ""), ",") {
		if id = strings.TrimSpace(id); id != "" {
			revoked[id] = true
		}
	}
	store, err := usage.Open(env("USAGE_FILE", ""), nil)
	if err != nil {
		return err
	}
	count := func(user string, n int64) { store.Add(server.HubOf(user), n) }
	metered := false
	devTurn := env("DEV_TURN", "")
	if devTurn != "" {
		ip, err := devRelayIP()
		if err != nil {
			return err
		}
		if secret == "" {
			return errors.New("DEV_TURN needs TURN_SECRET")
		}
		ts, err := devturn.Start(devTurn, ip, secret, devturn.Options{OnUsage: count})
		if err != nil {
			return fmt.Errorf("dev TURN: %w", err)
		}
		defer ts.Close()
		_, port, _ := net.SplitHostPort(devTurn)
		if len(urls) == 0 {
			urls = []string{
				"stun:" + net.JoinHostPort(ip.String(), port),
				"turn:" + net.JoinHostPort(ip.String(), port) + "?transport=udp",
				"turn:" + net.JoinHostPort(ip.String(), port) + "?transport=tcp",
			}
		}
		metered = true
		log.Warn("development TURN server running; use coturn in production", "addr", devTurn, "relay_ip", ip.String())
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if addr := env("TURN_STATS_REDIS", ""); addr != "" {
		r := &coturnstats.Reader{Addr: addr, Password: env("TURN_STATS_REDIS_PASSWORD", ""), OnUsage: count, Logger: log,
			OnState: func(up bool) {
				if up {
					log.Info("TURN usage feed connected", "redis", addr)
				}
			}}
		go r.Run(ctx)
		metered = true
	}
	cf, err := cloudflareFromEnv()
	if err != nil {
		return err
	}
	var provider server.TURNProvider
	if cf != nil {
		if cf.turn.Budget > 0 && len(urls) == 0 {
			return errors.New("CF_TURN_BYTES_PER_MONTH needs TURN_URLS to fall back to")
		}
		cf.turn.Logger, cf.turn.Used = log, store.CloudflareUsed
		provider = cf.turn
		// Without Cloudflare's numbers most of the traffic is not counted.
		metered = cf.meter != nil
		if cf.meter != nil {
			cf.meter.Logger, cf.meter.OnDay = log, store.SetCloudflareDay
			go cf.meter.Run(ctx)
		}
		log.Info("TURN by Cloudflare", "own_turn_as_fallback", len(urls) > 0, "budget", cf.turn.Budget, "metered", metered)
	}
	if byteCap > 0 && !metered {
		log.Warn("LIMIT_TURN_BYTES_PER_GW_PER_MONTH is set but nothing counts TURN bytes (set TURN_STATS_REDIS, or CF_ACCOUNT_ID and CF_ANALYTICS_TOKEN with Cloudflare); the cap is ignored")
	}
	if requireLicence && !metered {
		log.Warn("TURN_REQUIRE_LICENCE is set but nothing counts TURN bytes; the free plan has no byte cap")
	}
	if byteCap > 0 && store.Path == "" {
		log.Warn("USAGE_FILE is not set; TURN usage is forgotten on restart")
	}
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				if err := store.Save(); err != nil {
					log.Error("cannot save TURN usage", "err", err)
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	defer func() {
		if err := store.Save(); err != nil {
			log.Error("cannot save TURN usage", "err", err)
		}
	}()
	for _, u := range urls {
		if !strings.HasPrefix(u, "stun:") && secret == "" {
			return server.ErrNoSecret
		}
	}
	s := server.New(server.Options{
		TURN: server.TURNConfig{Secret: secret, URLs: urls,
			TTL: time.Duration(envInt("TURN_TTL_SECONDS", 600)) * time.Second},
		TURNProvider:            provider,
		SignalPerIPPerMin:       envInt("LIMIT_SIGNAL_PER_IP_PER_MIN", 30),
		SignalPerHubPerMin:      envInt("LIMIT_SIGNAL_PER_GW_PER_MIN", 120),
		TURNSessionsPerHub:      envInt("LIMIT_TURN_SESSIONS_PER_GW", 4),
		TURNBytesPerHubPerMonth: byteCap,
		Usage:                   store,
		UsageToken:              usageToken,
		Metered:                 metered,
		LicenceKeys:             keys,
		FreeLicenceKeys:         freeKeys,
		TURNRequireLicence:      requireLicence,
		SignalRequireLicence:    signalLicence,
		RevokedLicences:         revoked,
		ConnPerIPPerMin:         envInt("LIMIT_CONN_PER_IP_PER_MIN", 60),
		TrustProxy:              env("TRUST_PROXY", "") == "1",
		Logger:                  log,
	})
	hs := &http.Server{Addr: addr, Handler: s, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- hs.ListenAndServe() }()
	log.Info("relay listening", "addr", addr, "version", server.Version, "ice_urls", len(urls),
		"turn_bytes_cap", byteCap, "metered", metered, "licence_keys", len(keys),
		"free_licence_keys", len(freeKeys), "turn_require_licence", requireLicence, "signal_require_licence", signalLicence)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	s.Close()
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return hs.Shutdown(sctx)
}

// devRelayIP is DEV_TURN_IP, or the first private IPv4 address.
func devRelayIP() (net.IP, error) {
	if v := env("DEV_TURN_IP", ""); v != "" {
		ip := net.ParseIP(v)
		if ip == nil {
			return nil, errors.New("DEV_TURN_IP is not an IP address")
		}
		return ip, nil
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			return n.IP.To4(), nil
		}
	}
	return net.IPv4(127, 0, 0, 1), nil
}
