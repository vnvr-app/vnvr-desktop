// Command vnvr-turncheck checks a VNVR Relay install from OUTSIDE the server:
// that its ports are really open (or really closed) through every firewall
// and NAT on the way, using a real TURN client.
//
//	go run ./cmd/vnvr-turncheck -env .env.shared          # reads the domains and TURN_SECRET
//	go run ./cmd/vnvr-turncheck -turn turn.example.com -relay relay.example.com -secret ...
//
// Checks: STUN and TURN on 3478/udp, TURN on 3478/tcp and 5349/tcp (TLS, with
// a valid certificate), that the relay port range 49152-49999/udp is reachable
// from the internet, that TCP allocations and peers in private ranges are
// refused, that the Relay answers https://RELAY_DOMAIN/healthz, and that the
// ports only meant for the server itself (8090, 6390, coturn CLI 5766) are
// closed from outside. Run it from another network (a laptop, 4G): run on
// the server itself, the "closed from outside" checks mean nothing.
//
// The TURN username uses the hub id "turncheckzzzzzz2", so the few KB it sends
// show up under that id in the Relay's usage counts.
package main

import (
	"bufio"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/pion/turn/v4"
)

// CheckHub is the hub id in the TURN username of a check (16 base32 chars).
const CheckHub = "turncheckzzzzzz2"

// Config says what to check.
type Config struct {
	TURNHost  string // host of the TURN server (TURN_DOMAIN or an IP)
	RelayHost string // RELAY_DOMAIN; empty skips the healthz check
	Secret    string // TURN_SECRET
	Port      int    // STUN/TURN port (3478)
	TLSPort   int    // TURN over TLS port (5349); 0 skips
	Insecure  bool   // accept any TLS certificate (tests only)
	Closed    []int  // TCP ports that must be closed from outside
	Timeout   time.Duration
	// NoPrivatePeers expects peers in private ranges to be refused (coturn
	// with denied-peer-ip; the development TURN server allows them).
	NoPrivatePeers bool
	HealthURL      string // overrides https://RelayHost/healthz (tests)
}

// Result is one check.
type Result struct {
	Name string
	OK   bool
	Info string
}

func main() {
	var (
		envFile  = flag.String("env", "", "read RELAY_DOMAIN, TURN_DOMAIN, TURN_SECRET from this .env file")
		turnHost = flag.String("turn", "", "TURN server host (TURN_DOMAIN)")
		relay    = flag.String("relay", "", "Relay host (RELAY_DOMAIN); empty skips the healthz check")
		secret   = flag.String("secret", "", "TURN_SECRET (or env VNVR_TURN_SECRET)")
		port     = flag.Int("port", 3478, "STUN/TURN port")
		tlsPort  = flag.Int("tls-port", 5349, "TURN over TLS port (0 skips)")
		insecure = flag.Bool("insecure", false, "accept any TLS certificate (tests with a self-signed certificate only)")
		closed   = flag.String("closed", "8090,6390,5766", "TCP ports that must be closed from outside")
		timeout  = flag.Duration("timeout", 5*time.Second, "timeout of each check")
	)
	flag.Parse()
	cfg := Config{RelayHost: *relay, TURNHost: *turnHost, Secret: *secret, Port: *port, TLSPort: *tlsPort,
		Insecure: *insecure, Timeout: *timeout, NoPrivatePeers: true}
	if *envFile != "" {
		env, err := readEnv(*envFile)
		if err != nil {
			fmt.Fprintln(os.Stderr, "vnvr-turncheck:", err)
			os.Exit(2)
		}
		if cfg.TURNHost == "" {
			cfg.TURNHost = env["TURN_DOMAIN"]
		}
		if cfg.RelayHost == "" {
			cfg.RelayHost = env["RELAY_DOMAIN"]
		}
		if cfg.Secret == "" {
			cfg.Secret = env["TURN_SECRET"]
		}
	}
	if cfg.Secret == "" {
		cfg.Secret = os.Getenv("VNVR_TURN_SECRET")
	}
	if cfg.TURNHost == "" || cfg.Secret == "" {
		fmt.Fprintln(os.Stderr, "vnvr-turncheck: need -turn and -secret (or -env FILE)")
		flag.Usage()
		os.Exit(2)
	}
	for _, p := range strings.Split(*closed, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil && n > 0 {
			cfg.Closed = append(cfg.Closed, n)
		}
	}
	fmt.Printf("VNVR Relay: kiểm tra từ bên ngoài, TURN %s", cfg.TURNHost)
	if cfg.RelayHost != "" {
		fmt.Printf(", Relay %s", cfg.RelayHost)
	}
	fmt.Println()
	failed := 0
	for _, r := range Run(cfg) {
		mark := "PASS"
		if !r.OK {
			mark = "FAIL"
			failed++
		}
		fmt.Printf("  %s  %-48s %s\n", mark, r.Name, r.Info)
	}
	if failed > 0 {
		fmt.Printf("\n%d kiểm tra không đạt.\n", failed)
		os.Exit(1)
	}
	fmt.Println("\nTất cả đạt.")
}

// Run performs every check of cfg in order.
func Run(cfg Config) []Result {
	var out []Result
	add := func(name string, err error, info string) {
		r := Result{Name: name, OK: err == nil, Info: info}
		if err != nil {
			r.Info = err.Error()
		}
		out = append(out, r)
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 5 * time.Second
	}
	server := net.JoinHostPort(cfg.TURNHost, strconv.Itoa(cfg.Port))

	// UDP: STUN, allocation, relay port reachable from outside, refusals
	c, relayConn, err := udpAllocation(cfg, server, "u")
	if err != nil {
		add("TURN qua UDP "+server, err, "")
	} else {
		mapped, err := c.SendBindingRequest()
		add("STUN qua UDP "+server, err, "địa chỉ công khai của máy này: "+addrString(mapped))
		add("TURN qua UDP "+server, nil, "relay "+relayConn.LocalAddr().String())
		if err == nil {
			add("dải cổng relay mở từ internet", relayReachable(cfg, relayConn, mapped), relayConn.LocalAddr().String())
		}
		if cfg.NoPrivatePeers {
			_, perr := relayConn.WriteTo([]byte("x"), &net.UDPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 9})
			if perr == nil {
				add("từ chối relay tới IP nội bộ (10.0.0.1)", errors.New("coturn cho phép: thiếu denied-peer-ip?"), "")
			} else {
				add("từ chối relay tới IP nội bộ (10.0.0.1)", nil, short(perr))
			}
		}
		relayConn.Close()
		c.Close()
	}

	// TCP: TURN over TCP with a UDP relay, and TCP allocations refused
	add("TURN qua TCP "+server, streamAllocation(cfg, func() (net.Conn, error) {
		return net.DialTimeout("tcp", server, cfg.Timeout)
	}, "t"), "")
	add("từ chối allocation TCP (RFC 6062)", tcpAllocationRefused(cfg, server), "")

	// TLS
	if cfg.TLSPort > 0 {
		tlsServer := net.JoinHostPort(cfg.TURNHost, strconv.Itoa(cfg.TLSPort))
		var info string
		err := streamAllocation(cfg, func() (net.Conn, error) {
			d := &net.Dialer{Timeout: cfg.Timeout}
			conn, err := tls.DialWithDialer(d, "tcp", tlsServer, &tls.Config{ServerName: cfg.TURNHost, InsecureSkipVerify: cfg.Insecure, MinVersion: tls.VersionTLS12})
			if err != nil {
				return nil, err
			}
			st := conn.ConnectionState()
			info = tls.VersionName(st.Version)
			if len(st.PeerCertificates) > 0 {
				days := int(time.Until(st.PeerCertificates[0].NotAfter).Hours() / 24)
				info += fmt.Sprintf(", chứng chỉ còn %d ngày", days)
			}
			return conn, nil
		}, "s")
		add("TURN qua TLS "+tlsServer, err, info)
	}

	// Relay signaling
	health := cfg.HealthURL
	if health == "" && cfg.RelayHost != "" {
		health = "https://" + cfg.RelayHost + "/healthz"
	}
	if health != "" {
		add("Relay "+health, healthz(cfg, health), "")
	}

	// Ports only for the server itself
	hosts := []string{cfg.TURNHost}
	if cfg.RelayHost != "" && cfg.RelayHost != cfg.TURNHost {
		hosts = append(hosts, cfg.RelayHost)
	}
	for _, h := range hosts {
		for _, p := range cfg.Closed {
			addr := net.JoinHostPort(h, strconv.Itoa(p))
			conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
			if err == nil {
				conn.Close()
				add("đóng từ bên ngoài: tcp "+addr, errors.New("ĐANG MỞ: chỉ được nghe trên 127.0.0.1"), "")
			} else {
				add("đóng từ bên ngoài: tcp "+addr, nil, short(err))
			}
		}
	}
	return out
}

// creds makes TURN REST credentials like the Relay does.
func creds(secret, session string) (string, string) {
	user := strconv.FormatInt(time.Now().Add(10*time.Minute).Unix(), 10) + ":" + CheckHub + "." + session
	m := hmac.New(sha1.New, []byte(secret))
	m.Write([]byte(user))
	return user, base64.StdEncoding.EncodeToString(m.Sum(nil))
}

func clientConfig(cfg Config, server, session string, conn net.PacketConn) *turn.ClientConfig {
	user, pass := creds(cfg.Secret, session)
	return &turn.ClientConfig{STUNServerAddr: server, TURNServerAddr: server, Conn: conn,
		Username: user, Password: pass, RTO: cfg.Timeout / 5}
}

func udpAllocation(cfg Config, server, session string) (*turn.Client, net.PacketConn, error) {
	pc, err := net.ListenPacket("udp4", "0.0.0.0:0")
	if err != nil {
		return nil, nil, err
	}
	c, err := turn.NewClient(clientConfig(cfg, server, session, pc))
	if err != nil {
		pc.Close()
		return nil, nil, err
	}
	if err := c.Listen(); err != nil {
		c.Close()
		return nil, nil, err
	}
	r, err := c.Allocate()
	if err != nil {
		c.Close()
		return nil, nil, fmt.Errorf("allocate: %w", err)
	}
	return c, r, nil
}

// relayReachable sends a datagram from a second socket straight to the
// relayed address, as a peer on the internet would, and waits for coturn to
// hand it to the TURN client: the relay port must be open on every firewall.
func relayReachable(cfg Config, relayConn net.PacketConn, mapped net.Addr) error {
	ua, ok := mapped.(*net.UDPAddr)
	if !ok {
		return fmt.Errorf("unexpected mapped address %v", mapped)
	}
	// Permission for this machine's public IP (any port)
	if _, err := relayConn.WriteTo([]byte("perm"), &net.UDPAddr{IP: ua.IP, Port: ua.Port}); err != nil {
		return fmt.Errorf("permission: %w", err)
	}
	peer, err := net.ListenPacket("udp4", "0.0.0.0:0")
	if err != nil {
		return err
	}
	defer peer.Close()
	ra, err := net.ResolveUDPAddr("udp4", relayConn.LocalAddr().String())
	if err != nil {
		return err
	}
	want := "vnvr-turncheck-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	deadline := time.Now().Add(cfg.Timeout)
	buf := make([]byte, 1500)
	for time.Now().Before(deadline) {
		if _, err := peer.WriteTo([]byte(want), ra); err != nil {
			return err
		}
		_ = relayConn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		n, _, err := relayConn.ReadFrom(buf)
		if err == nil && string(buf[:n]) == want {
			_ = relayConn.SetReadDeadline(time.Time{})
			return nil
		}
	}
	return fmt.Errorf("không nhận được gói gửi tới %s: dải 49152-49999/udp bị chặn (tường lửa máy chủ hoặc nhà cung cấp)", ra)
}

func streamAllocation(cfg Config, dial func() (net.Conn, error), session string) error {
	conn, err := dial()
	if err != nil {
		return err
	}
	server := conn.RemoteAddr().String()
	c, err := turn.NewClient(clientConfig(cfg, server, session, turn.NewSTUNConn(conn)))
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if err := c.Listen(); err != nil {
		return err
	}
	r, err := c.Allocate()
	if err != nil {
		return fmt.Errorf("allocate: %w", err)
	}
	return r.Close()
}

func tcpAllocationRefused(cfg Config, server string) error {
	conn, err := net.DialTimeout("tcp", server, cfg.Timeout)
	if err != nil {
		return err
	}
	c, err := turn.NewClient(clientConfig(cfg, server, "r", turn.NewSTUNConn(conn)))
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if err := c.Listen(); err != nil {
		return err
	}
	a, err := c.AllocateTCP()
	if err == nil {
		a.Close()
		return errors.New("máy chủ cấp allocation TCP: thiếu no-tcp-relay?")
	}
	return nil
}

func healthz(cfg Config, url string) error {
	hc := &http.Client{Timeout: cfg.Timeout * 2, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: cfg.Insecure, MinVersion: tls.VersionTLS12}}}
	resp, err := hc.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(b)) != "ok" {
		return fmt.Errorf("HTTP %d %q", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func readEnv(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	env := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		env[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
	}
	return env, sc.Err()
}

func addrString(a net.Addr) string {
	if a == nil {
		return "?"
	}
	return a.String()
}

func short(err error) string {
	s := strings.TrimSpace(err.Error())
	if len(s) > 70 {
		s = s[:70] + "…"
	}
	return s
}
