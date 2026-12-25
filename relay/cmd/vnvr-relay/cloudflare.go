package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"github.com/pion/turn/v4"

	"github.com/vnvr-app/vnvr-desktop/relay/internal/cfturn"
	"github.com/vnvr-app/vnvr-desktop/relay/internal/wire"
)

type cloudflare struct {
	turn  *cfturn.Client
	meter *cfturn.Meter // nil: usage is not read
}

// cloudflareFromEnv is nil when CF_TURN_* is not set. Half a configuration is
// an error: it would silently send the video through this server.
func cloudflareFromEnv() (*cloudflare, error) {
	id, secret := env("CF_TURN_KEY_ID", ""), env("CF_TURN_KEY_SECRET", "")
	account, token := env("CF_ACCOUNT_ID", ""), env("CF_ANALYTICS_TOKEN", "")
	if id == "" && secret == "" {
		return nil, nil
	}
	if id == "" || secret == "" {
		return nil, errors.New("CF_TURN_KEY_ID and CF_TURN_KEY_SECRET go together")
	}
	if !cfturn.ValidKeyID(id) {
		return nil, errors.New("CF_TURN_KEY_ID must be 32 characters 0-9 a-f")
	}
	budget, err := parseBytes(env("CF_TURN_BYTES_PER_MONTH", "0"))
	if err != nil {
		return nil, fmt.Errorf("CF_TURN_BYTES_PER_MONTH: %w", err)
	}
	cf := &cloudflare{turn: &cfturn.Client{KeyID: id, Secret: secret, Budget: budget,
		TTL: time.Duration(envInt("CF_TURN_TTL_SECONDS", int(cfturn.MaxTTL/time.Second))) * time.Second}}
	switch {
	case account == "" && token == "":
		if budget > 0 {
			return nil, errors.New("CF_TURN_BYTES_PER_MONTH needs CF_ACCOUNT_ID and CF_ANALYTICS_TOKEN to count bytes")
		}
	case account == "" || token == "":
		return nil, errors.New("CF_ACCOUNT_ID and CF_ANALYTICS_TOKEN go together")
	case !cfturn.ValidAccountID(account):
		return nil, errors.New("CF_ACCOUNT_ID must be 32 characters 0-9 a-f")
	default:
		cf.meter = &cfturn.Meter{AccountID: account, KeyID: id, Token: token}
	}
	return cf, nil
}

// checkCloudflare tests the settings from this machine. It prints no secret.
func checkCloudflare(w io.Writer) bool {
	cf, err := cloudflareFromEnv()
	if err == nil && cf == nil {
		err = errors.New("CF_TURN_KEY_ID / CF_TURN_KEY_SECRET chưa điền")
	}
	if err != nil {
		fmt.Fprintln(w, "  FAIL  cấu hình:", err)
		return false
	}
	return cf.check(w)
}

func (cf *cloudflare) check(w io.Writer) bool {
	good := true
	report := func(name string, err error, detail string) {
		if err != nil {
			good = false
			fmt.Fprintf(w, "  FAIL  %s: %v\n", name, err)
			return
		}
		fmt.Fprintf(w, "  PASS  %s  %s\n", name, detail)
	}
	start := time.Now()
	ice, err := cf.turn.Generate(context.Background(), "check")
	report("xin thông tin TURN từ Cloudflare", err, time.Since(start).Round(time.Millisecond).String())
	for _, s := range ice {
		if s.Username == "" {
			continue
		}
		for _, u := range s.URLs {
			start := time.Now()
			err := tryTURN(u, s, 5*time.Second)
			report(u, err, time.Since(start).Round(time.Millisecond).String())
		}
	}
	if cf.meter == nil {
		fmt.Fprintln(w, "  CHÚ Ý chưa đếm lưu lượng: hạn mức theo Hub và trần tháng không có tác dụng (CF_ACCOUNT_ID, CF_ANALYTICS_TOKEN)")
		return good
	}
	totals, err := cf.meter.Day(context.Background(), time.Now())
	var sum int64
	for _, n := range totals {
		sum += n
	}
	report("đọc lưu lượng hôm nay", err, fmt.Sprintf("%.3f GB", float64(sum)/1e9))
	return good
}

// tryTURN allocates on u and, over UDP, passes a datagram through the relay.
func tryTURN(u string, s wire.ICEServer, timeout time.Duration) error {
	scheme, rest, _ := strings.Cut(u, ":")
	addr, query, _ := strings.Cut(rest, "?")
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	udp := scheme == "turn" && query != "transport=tcp"
	var pc net.PacketConn
	switch {
	case udp:
		pc, err = net.ListenPacket("udp4", "0.0.0.0:0")
	default:
		d := &net.Dialer{Timeout: timeout}
		var c net.Conn
		if scheme == "turns" {
			c, err = tls.DialWithDialer(d, "tcp", addr, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
		} else {
			c, err = d.Dial("tcp", addr)
		}
		if err == nil {
			pc = turn.NewSTUNConn(c)
		}
	}
	if err != nil {
		return err
	}
	defer pc.Close()
	c, err := turn.NewClient(&turn.ClientConfig{STUNServerAddr: addr, TURNServerAddr: addr, Conn: pc,
		Username: s.Username, Password: s.Credential, RTO: timeout / 5})
	if err != nil {
		return err
	}
	defer c.Close()
	if err := c.Listen(); err != nil {
		return err
	}
	relay, err := c.Allocate()
	if err != nil {
		return fmt.Errorf("allocate: %w", err)
	}
	defer relay.Close()
	if !udp {
		return nil
	}
	mapped, err := c.SendBindingRequest()
	if err != nil {
		return fmt.Errorf("stun: %w", err)
	}
	if _, err := relay.WriteTo([]byte("perm"), mapped); err != nil {
		return fmt.Errorf("permission: %w", err)
	}
	peer, err := net.ListenPacket("udp4", "0.0.0.0:0")
	if err != nil {
		return err
	}
	defer peer.Close()
	buf := make([]byte, 1500)
	for end := time.Now().Add(timeout); time.Now().Before(end); {
		if _, err := peer.WriteTo([]byte("vnvr-check"), relay.LocalAddr()); err != nil {
			return err
		}
		_ = relay.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		if n, _, err := relay.ReadFrom(buf); err == nil && string(buf[:n]) == "vnvr-check" {
			return nil
		}
	}
	return errors.New("gói không đi qua được máy TURN")
}
