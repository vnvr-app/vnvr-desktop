// Command p2pprobe is a probe for vendor P2P: it
// reaches a Dahua/KBVision device through the vendor's Easy4IP P2P service by
// serial number and checks how much of VNVR's existing Dahua driver works over
// the tunnel (identify, channels, snapshot, recordings, events, live and
// playback RTSP). It is a developer tool and is not shipped in releases.
//
// The serial, username and password are typed at a prompt (the password is not
// echoed) and only kept in memory. Nothing secret is printed: the output shows
// timings, counts and codecs, never the serial, channel names or URLs.
//
// With -serve it keeps the tunnel open and prints loopback RTSP URLs (without
// credentials) that VNVR, go2rtc or ffplay can open while it runs.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	dahuap2p "github.com/blackjid/dahua-p2p"
	"github.com/blackjid/dahua-p2p/dh"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/dahua"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/talk"
)

func main() {
	channel := flag.Int("channel", 1, "channel to test (1-based)")
	serve := flag.Bool("serve", false, "keep the tunnel open after the checks and serve loopback RTSP")
	debug := flag.Bool("debug", false, "print the P2P library's protocol trace (may contain the serial)")
	skipMedia := flag.Bool("skip-media", false, "skip the live/playback reads with ffmpeg")
	forceHTTP := flag.Bool("http", false, "run the CGI checks even if the raw HTTP request fails")
	realmTest := flag.Duration("realm-test", 0, "only open HTTP realms one after another at this interval and count how many the device accepts (e.g. 1s)")
	redirect := flag.Bool("redirect", false, "act as if the device sent HTTP on to HTTPS: the driver then has to use the device's port 443 (nothing is changed on the device)")
	flag.Parse()

	in := bufio.NewReader(os.Stdin)
	serial := prompt(in, "Serial number: ")
	user := prompt(in, "Device username [admin]: ")
	if user == "" {
		user = "admin"
	}
	pass := promptHidden(in, "Device password (not shown): ")
	if serial == "" || pass == "" {
		fail("serial and password are required")
	}
	creds := model.Credentials{Username: user, Password: pass}
	secrets = []string{pass, url.QueryEscape(pass), url.PathEscape(pass), serial}

	// 1. Handshake.
	step("P2P handshake via easy4ipcloud.com")
	cfg := dahuap2p.Config{Serial: serial, Username: user, Password: pass, Timeout: 10 * time.Second}
	if *debug {
		cfg.Trace = func(f string, v ...any) { fmt.Fprintf(os.Stderr, "  trace: "+f+"\n", v...) }
		cfg.Error = func(f string, v ...any) { fmt.Fprintf(os.Stderr, "  error: "+f+"\n", v...) }
	}
	// The cloud steps are single UDP request/response pairs with no retry in
	// the library, so one lost packet fails the handshake: try a few times.
	var client *dahuap2p.Client
	var err error
	t0 := time.Now()
	for attempt := 1; attempt <= 3; attempt++ {
		ta := time.Now()
		client, err = dahuap2p.ConnectWithConfig(cfg)
		if err == nil {
			ok("tunnel up in %s on attempt %d; device RTSP port %d", since(ta), attempt, client.RTSPPort())
			break
		}
		bad("attempt %d failed after %s: %v", attempt, since(ta), err)
		if errors.Is(err, dh.ErrDeviceNotFound) {
			break
		}
	}
	if err != nil {
		fail("no tunnel after %s", since(t0))
	}
	defer client.Close()

	if *realmTest > 0 {
		step(fmt.Sprintf("Realm test: one HTTP request per new realm every %s, up to 60", *realmTest))
		t0 := time.Now()
		n := 0
		for n < 60 && rawHTTPQuiet(client, 80) {
			n++
			time.Sleep(*realmTest)
		}
		if n == 60 {
			ok("60 realms accepted in %s; no limit reached", since(t0))
		} else {
			bad("realm %d refused after %s (%d accepted)", n+1, since(t0), n)
		}
		return
	}

	// 2. Loopback listeners in front of the tunnel; the driver reaches them
	// through Target.Port and Target.RTSPPort.
	httpLn := listen("127.0.0.1:0")
	rtspLn := listen("127.0.0.1:0")
	httpPort := httpLn.Addr().(*net.TCPAddr).Port
	rtspLoop := rtspLn.Addr().(*net.TCPAddr).Port
	httpsLn := listen("127.0.0.1:0")
	if *redirect {
		go func() {
			_ = http.Serve(httpLn, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "https://device"+r.URL.RequestURI(), http.StatusFound)
			}))
		}()
	} else {
		go serveHTTP(httpLn, client)
	}
	go serveTunnel(httpsLn, client, 443, false)
	ownLn := listen("127.0.0.1:0")
	go serveTunnel(ownLn, client, 37777, false)
	plainLn := listen("127.0.0.1:0") // port 80 as it is, also with -redirect
	go serveHTTP(plainLn, client)
	ownLoop := ownLn.Addr().(*net.TCPAddr).Port
	go serveTunnel(rtspLn, client, client.RTSPPort(), true)

	tgt := drivers.Target{Host: "127.0.0.1", Port: httpPort, RTSPPort: rtspLoop, HTTPSPort: httpsLn.Addr().(*net.TCPAddr).Port, DahuaPort: ownLoop, Creds: creds}
	d := dahua.Driver{}
	ctx := context.Background()

	// 3. RTSP first: it is the one path the library documents, and a device
	// that refuses another port may close the whole tunnel afterwards.
	if !*skipMedia {
		for _, kind := range []model.StreamKind{model.StreamSub, model.StreamMain} {
			step(fmt.Sprintf("Live RTSP %s, channel %d, 6 s via ffmpeg", kind, *channel))
			src, _ := d.LiveSource(tgt, *channel, kind)
			readStream(src, 6)
		}
		// Playback without CGI: build the URL by hand, 30 minutes ago in this
		// computer's time zone (assumed to match the recorder's).
		step(fmt.Sprintf("Playback RTSP (main), channel %d, from 30 min ago, 6 s", *channel))
		const layout = "2006_01_02_15_04_05"
		st := time.Now().Add(-30 * time.Minute)
		// No subtype: older firmware answers 404 to playback URLs that have one.
		q := fmt.Sprintf("channel=%d&starttime=%s&endtime=%s", *channel,
			st.Format(layout), time.Now().Format(layout))
		pu := &url.URL{Scheme: "rtsp", User: url.UserPassword(user, pass),
			Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(rtspLoop)), Path: "/cam/playback", RawQuery: q}
		readStream(pu.String(), 6)
	}

	// 4. One raw HTTP request on device port 80, to see what the device does
	// with a CGI connection over the tunnel before the driver opens several.
	step("Raw HTTP request on device port 80")
	httpOK := rawHTTP(client, 80)
	if !httpOK && !*forceHTTP {
		warn("skipping the CGI checks (probe, channels, snapshot, recordings, events); use -http to force them")
		fmt.Printf("\nTunnel realms open now: %d, bind failures: %d, HTTP realms opened: %d\n", client.ActiveRealms(), client.BindFailures(), httpRealms.Load())
		serveOrExit(*serve, rtspLoop, httpPort, *channel)
		return
	}

	checkTLS(client)
	checkOwnPort(ctx, plainLn.Addr().(*net.TCPAddr).Port, ownLoop, creds)

	// 5. Identify.
	step("Probe (magicBox over HTTP port 80 through the tunnel)")
	t0 = time.Now()
	info, err := d.Probe(timeout(ctx, 20), tgt)
	if err != nil {
		bad("probe failed after %s: %v", since(t0), err)
	} else {
		if info.NoAPI {
			warn("HTTP and HTTPS gave nothing: RTSP and the own port are used")
		}
		ok("model %q, firmware %q, %d channels (%s)", info.Model, info.Firmware, info.ChannelCount, since(t0))
	}

	// 4. Channels.
	step("Channels")
	t0 = time.Now()
	chans, err := d.Channels(timeout(ctx, 30), tgt)
	if err != nil {
		bad("channels failed: %v", err)
	} else {
		online := 0
		for _, c := range chans {
			if c.Online {
				online++
			}
		}
		ok("%d channels, %d online (%s)", len(chans), online, since(t0))
		for _, c := range chans {
			if c.Index == *channel {
				ok("channel %d: main %s %dx%d, sub %s %dx%d, ptz=%v", c.Index,
					c.Main.Codec, c.Main.Width, c.Main.Height, c.Sub.Codec, c.Sub.Width, c.Sub.Height, c.HasPTZ)
			}
		}
	}

	// 5. Snapshot (size only; the picture is not saved).
	step(fmt.Sprintf("Snapshot channel %d", *channel))
	t0 = time.Now()
	jpg, err := d.Snapshot(timeout(ctx, 20), tgt, *channel)
	switch {
	case err != nil:
		bad("snapshot failed: %v", err)
	case len(jpg) > 2 && jpg[0] == 0xFF && jpg[1] == 0xD8:
		ok("JPEG %d KB in %s (not saved)", len(jpg)/1024, since(t0))
	default:
		bad("snapshot is not a JPEG (%d bytes)", len(jpg))
	}

	// 6. Recordings in the last 24 h.
	step(fmt.Sprintf("Recordings, channel %d, last 24 h (mediaFileFind)", *channel))
	t0 = time.Now()
	now := time.Now()
	recs, err := d.Recordings(timeout(ctx, 60), tgt, *channel, now.Add(-24*time.Hour), now)
	if err != nil {
		bad("recordings failed: %v", err)
	} else {
		var total time.Duration
		for _, r := range recs {
			total += r.End.Sub(r.Start)
		}
		ok("%d stretches, %s recorded (%s)", len(recs), total.Round(time.Minute), since(t0))
	}
	if len(recs) > 0 && !*skipMedia {
		step("Playback through the driver (PlaybackSource), latest recording, 6 s")
		last := recs[len(recs)-1]
		start := last.End.Add(-2 * time.Minute)
		if start.Before(last.Start) {
			start = last.Start
		}
		src, err := d.PlaybackSource(timeout(ctx, 20), tgt, *channel, start, model.StreamSub)
		if err != nil {
			bad("playback source failed: %v", err)
		} else {
			readStream(src, 6)
		}
	}

	// 7. Event stream for a few seconds.
	step("Event stream (eventManager attach) for 8 s")
	evCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	n := 0
	err = d.Events(evCtx, tgt, func(model.Event) { n++ })
	cancel()
	if err != nil && !errors.Is(err, context.DeadlineExceeded) {
		bad("event stream failed: %v", err)
	} else {
		ok("subscription held for 8 s, %d events", n)
	}

	fmt.Printf("\nTunnel realms open now: %d, bind failures: %d, HTTP realms opened: %d\n", client.ActiveRealms(), client.BindFailures(), httpRealms.Load())

	serveOrExit(*serve, rtspLoop, httpPort, *channel)
}

// checkTLS says how port 443 answers, apart from the driver.
func checkTLS(c *dahuap2p.Client) {
	step("HTTPS on device port 443")
	t0 := time.Now()
	conn, err := c.Dial(443)
	if err != nil {
		bad("no realm to port 443 after %s: %v", since(t0), err)
		return
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	tc := tls.Client(conn, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS10})
	if err := tc.Handshake(); err != nil {
		bad("port 443 opened, but no TLS after %s: %v", since(t0), err)
		return
	}
	ok("%s in %s", tls.VersionName(tc.ConnectionState().Version), since(t0))
}

// checkOwnPort says which calls the device's own port takes, and whether its
// HTTPS is on. It prints sizes, never names.
func checkOwnPort(ctx context.Context, httpPort, port int, creds model.Credentials) {
	step("Device settings: HTTPS")
	c := httpauth.Client(drivers.Target{Creds: creds, Timeout: 15 * time.Second})
	r, err := httpauth.Get(ctx, c, fmt.Sprintf("http://127.0.0.1:%d/cgi-bin/configManager.cgi?action=getConfig&name=HTTPS", httpPort))
	switch {
	case err != nil:
		bad("not read: %v", err)
	case r.Status != http.StatusOK:
		bad("not read: HTTP %d", r.Status)
	default:
		for _, l := range strings.Split(string(r.Body), "\n") {
			l = strings.TrimSpace(l)
			if k, _, _ := strings.Cut(l, "="); strings.HasSuffix(k, ".Enable") || strings.HasSuffix(k, ".Port") {
				ok("%s", l)
			}
		}
	}
	step("Own port 37777")
	t0 := time.Now()
	rpc, err := talk.DialDahuaRPC(ctx, talk.Dahua{Addr: net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), Creds: creds, Timeout: 15 * time.Second})
	if err != nil {
		bad("no login after %s: %v", since(t0), err)
		return
	}
	defer rpc.Close()
	ok("logged in, %s", since(t0))
	call := func(method string, obj int64, params any) *talk.DahuaReply {
		t0 := time.Now()
		res, err := rpc.Call(ctx, method, obj, params)
		if err != nil {
			bad("%s %v: %v", method, params, err)
			return nil
		}
		ok("%s %v: %d bytes, %s", method, params, len(res.Params), since(t0))
		return res
	}
	call("global.getCurrentTime", 0, nil)
	call("magicBox.getDeviceType", 0, nil)
	call("magicBox.getSoftwareVersion", 0, nil)
	call("magicBox.getProductDefinition", 0, map[string]any{"name": "MaxRemoteInputChannels"})
	for _, n := range []string{"ChannelTitle", "Encode"} {
		call("configManager.getConfig", 0, map[string]any{"name": n})
	}
	if res := call("LogicDeviceManager.factory.instance", 0, nil); res != nil {
		if obj, err := strconv.ParseInt(string(res.Result), 10, 64); err == nil {
			call("LogicDeviceManager.getCameraState", obj, map[string]any{"uniqueChannels": []int{-1}})
		}
	}
}

func serveOrExit(serve bool, rtspLoop, httpPort, channel int) {
	if !serve {
		return
	}
	fmt.Printf("\nServing. Open these in VNVR (Add device › RTSP, same username/password) or ffplay -rtsp_transport tcp:\n")
	fmt.Printf("  rtsp://127.0.0.1:%d/cam/realmonitor?channel=%d&subtype=1\n", rtspLoop, channel)
	fmt.Printf("  rtsp://127.0.0.1:%d/cam/realmonitor?channel=%d&subtype=0\n", rtspLoop, channel)
	fmt.Printf("Device web/CGI: http://127.0.0.1:%d/\nPress Ctrl+C to stop.\n", httpPort)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	<-sig
}

// rawHTTP opens one realm to port and sends an unauthenticated CGI request.
// A healthy device answers 401 (digest challenge) or 200.
func rawHTTP(c *dahuap2p.Client, port uint32) bool {
	t0 := time.Now()
	conn, err := c.Dial(port)
	if err != nil {
		bad("realm to port %d failed: %v", port, err)
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	req := "GET /cgi-bin/magicBox.cgi?action=getDeviceType HTTP/1.1\r\nHost: 127.0.0.1\r\nConnection: close\r\n\r\n"
	if _, err := io.WriteString(conn, req); err != nil {
		bad("write failed after %s: %v", since(t0), err)
		return false
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		bad("no answer after %s: %v (read %d bytes)", since(t0), err, len(line))
		return false
	}
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "HTTP/") {
		bad("not HTTP: %q", truncate(line, 40))
		return false
	}
	ok("%s in %s", line, since(t0))
	return true
}

// rawHTTPQuiet is rawHTTP without output, for the realm test.
func rawHTTPQuiet(c *dahuap2p.Client, port uint32) bool {
	conn, err := c.Dial(port)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(conn, "GET /cgi-bin/magicBox.cgi?action=getDeviceType HTTP/1.1\r\nHost: 127.0.0.1\r\nConnection: close\r\n\r\n"); err != nil {
		return false
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	return err == nil && strings.HasPrefix(line, "HTTP/")
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// serveTunnel accepts loopback connections and joins each to a new realm on
// the device port. RTSP negotiation must be serialised per tunnel (the device
// cannot handle concurrent DESCRIBE/SETUP), so RTSP connections hold the
// client's negotiate lock until the device answers PLAY, or for 15 s at most.
func serveTunnel(ln net.Listener, c *dahuap2p.Client, port uint32, rtsp bool) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer conn.Close()
			release := func() {}
			if rtsp {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				err := c.LockNegotiate(ctx)
				cancel()
				if err != nil {
					return
				}
				c.WaitSettle()
				var once sync.Once
				release = func() { once.Do(func() { c.DoneNegotiate(); c.UnlockNegotiate() }) }
				defer release()
				time.AfterFunc(15*time.Second, release)
			}
			dev, err := c.Dial(port)
			if err != nil {
				warn("realm to port %d failed: %v", port, err)
				return
			}
			defer dev.Close()
			var sawPlay sync.Once
			playSent := make(chan struct{})
			go func() {
				w := io.Writer(dev)
				if rtsp {
					w = &sniff{w: dev, on: func(b []byte) {
						if bytes.HasPrefix(b, []byte("PLAY ")) || bytes.Contains(b, []byte("\nPLAY ")) {
							sawPlay.Do(func() { close(playSent) })
						}
					}}
				}
				io.Copy(w, conn)
				dev.Close()
			}()
			var r io.Writer = conn
			if rtsp {
				r = &sniff{w: conn, on: func([]byte) {
					select {
					case <-playSent:
						release()
					default:
					}
				}}
			}
			io.Copy(r, dev)
		}()
	}
}

// httpRealms counts realms opened to the device's HTTP port.
var httpRealms atomic.Int64

// serveHTTP is a reverse proxy on loopback whose upstream connections are
// realms to device port 80. Keep-alive and at most two connections mean the
// driver's many CGI calls reuse one or two realms instead of opening one per
// request: the device answered a run of fresh HTTP realms with an unknown
// 0x0a command and then stopped acknowledging.
func serveHTTP(ln net.Listener, c *dahuap2p.Client) {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			if err := c.LockNegotiate(ctx); err != nil {
				return nil, err
			}
			c.WaitSettle()
			conn, err := c.Dial(80)
			c.DoneNegotiate()
			c.UnlockNegotiate()
			if err == nil {
				httpRealms.Add(1)
			}
			return conn, err
		},
		MaxConnsPerHost:     2,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     2 * time.Minute,
		DisableCompression:  true,
	}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme = "http"
			r.Out.URL.Host = "127.0.0.1"
			r.Out.Host = r.In.Host
		},
		Transport:     tr,
		FlushInterval: -1, // event streams are long-lived multipart responses
		ErrorLog:      log.New(io.Discard, "", 0),
	}
	_ = http.Serve(ln, proxy)
}

type sniff struct {
	w  io.Writer
	on func([]byte)
}

func (s *sniff) Write(b []byte) (int, error) { s.on(b); return s.w.Write(b) }

var frameRe = regexp.MustCompile(`frame=\s*(\d+)`)
var sizeRe = regexp.MustCompile(`size=\s*(\d+)\s*KiB`)
var streamRe = regexp.MustCompile(`Stream #\d+:\d+.*?: (Video|Audio): (\w+)[^,\n]*(?:, [^,\n]*)*?(?:, (\d{2,5}x\d{2,5}))?`)

// readStream reads src for secs seconds with ffmpeg (copy, no decode) and
// prints codecs, frames and size. ffmpeg's output is parsed, never echoed,
// because it repeats the URL with credentials.
func readStream(src string, secs int) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		warn("ffmpeg not found; skipped")
		return
	}
	t0 := time.Now()
	cmd := exec.Command("ffmpeg", "-hide_banner", "-nostdin", "-rtsp_transport", "tcp",
		"-timeout", "15000000", "-i", src, "-t", strconv.Itoa(secs), "-c", "copy", "-f", "null", "-")
	out, err := cmd.CombinedOutput()
	text := string(out)
	var streams []string
	seen := map[string]bool{}
	for _, m := range streamRe.FindAllStringSubmatch(text, -1) {
		s := strings.ToLower(m[1]) + " " + m[2]
		if m[3] != "" {
			s += " " + m[3]
		}
		if !seen[s] {
			seen[s] = true
			streams = append(streams, s)
		}
	}
	frames := lastMatch(frameRe, text)
	size := lastMatch(sizeRe, text)
	if err != nil && frames == "" {
		bad("no media after %s (%s)", since(t0), lastLine(text))
		return
	}
	if size != "" {
		size = ", " + size + " KiB"
	}
	ok("%s; %s frames in %d s of media%s, %s total", strings.Join(streams, ", "), frames, secs, size, since(t0))
}

func lastMatch(re *regexp.Regexp, s string) string {
	m := re.FindAllStringSubmatch(s, -1)
	if len(m) == 0 {
		return ""
	}
	return m[len(m)-1][1]
}

// lastLine returns ffmpeg's last line with anything URL-like removed.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	l := lines[len(lines)-1]
	return regexp.MustCompile(`rtsp://\S+`).ReplaceAllString(l, "rtsp://…")
}

func prompt(in *bufio.Reader, label string) string {
	fmt.Print(label)
	s, _ := in.ReadString('\n')
	return strings.TrimSpace(s)
}

func promptHidden(in *bufio.Reader, label string) string {
	fmt.Print(label)
	stty := func(arg string) {
		c := exec.Command("stty", arg)
		c.Stdin = os.Stdin
		_ = c.Run()
	}
	stty("-echo")
	s, _ := in.ReadString('\n')
	stty("echo")
	fmt.Println()
	return strings.TrimRight(s, "\r\n")
}

func listen(addr string) net.Listener {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		fail("listen %s: %v", addr, err)
	}
	return ln
}

// timeout bounds one check. The timer is left to fire on its own: the tool
// runs a dozen checks and exits.
func timeout(ctx context.Context, s int) context.Context {
	c, cancel := context.WithTimeout(ctx, time.Duration(s)*time.Second)
	time.AfterFunc(time.Duration(s)*time.Second, cancel)
	return c
}

func since(t time.Time) string { return time.Since(t).Round(10 * time.Millisecond).String() }

// secrets are scrubbed from everything printed, as a last line of defence
// (driver errors should never carry them, but this is run on a real device).
var secrets []string

func scrub(s string) string {
	for _, x := range secrets {
		if len(x) >= 3 {
			s = strings.ReplaceAll(s, x, "•••")
		}
	}
	return s
}

func say(prefix, f string, v ...any) { fmt.Println(scrub(prefix + fmt.Sprintf(f, v...))) }

func step(s string)           { fmt.Printf("\n== %s\n", s) }
func ok(f string, v ...any)   { say("  OK   ", f, v...) }
func bad(f string, v ...any)  { say("  FAIL ", f, v...) }
func warn(f string, v ...any) { say("  NOTE ", f, v...) }
func fail(f string, v ...any) { say("FATAL ", f, v...); os.Exit(1) }
