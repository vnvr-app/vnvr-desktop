package talk

import (
	"context"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/aac"
	"github.com/AlexxIT/go2rtc/pkg/pcm"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Dahua's own talk protocol on TCP 37777, for cameras (many Imou ones) whose
// RTSP offers no speaker. Unofficial; the wire format was worked out in
// https://github.com/AlexxIT/go2rtc/pull/2431 (go2rtc is MIT).
//
// Every frame is a 32-byte header (command at 0, body length at 4, little
// endian) and a body. A control connection logs in and starts the talk; the
// sound goes over a second connection tied to it.

// DahuaPort is where Dahua devices serve their own protocol.
const DahuaPort = 37777

const (
	dhHeader  = 32
	dhMaxBody = 64 << 10

	dhLogin     = 0xA0
	dhKeepAlive = 0xA1
	dhLoginAck  = 0xB0
	dhText      = 0xF4
	dhAudio     = 0x1D

	dhFrame   = SampleRate / 25 // 40 ms of A-law, the piece Dahua's client sends
	dhTimeout = 5 * time.Second
	dhReply   = 1500 * time.Millisecond // for the answer to "start talking", which some devices do not give
)

// errLogin: not tried again another way, or the device may lock the account.
var errLogin = errors.New("login refused")

// errNoWay: the device answers a plain "Error" to every format: it cannot pass
// sound on to that camera ("Busy" and the like may work later).
var errNoWay = errors.New("start talking")

// Dahua is a device reached with Dahua's own protocol.
type Dahua struct {
	Addr  string // host:port
	Creds model.Credentials
	// Channel is the talk channel from 0. One the device does not have can
	// make it restart: give only channels it has listed.
	Channel int
	// Recorder: the sound is for the camera on Channel, not for the recorder's
	// own speaker; the recorder passes it on.
	Recorder bool
	// First: its RTSP has no speaker, as known: do not lose time asking.
	First bool
	// Timeout bounds one step; 0 means dhTimeout. Longer through a tunnel.
	Timeout time.Duration
}

func (d Dahua) timeout() time.Duration {
	if d.Timeout > 0 {
		return d.Timeout
	}
	return dhTimeout
}

// dhBye bounds the wait for a device to close after the talk.
const dhBye = time.Second

type dahuaTalk struct {
	d         Dahua
	at        func(step string)
	ctrl, sub net.Conn
	session   uint32
	connID    string
	dhKind    // what the device agreed to

	mu   sync.Mutex // writes to ctrl
	buf  []byte
	last int16 // for upsampling
	pcm  []int16
	enc  *aac.Encoder
	adts []byte
}

func openDahua(ctx context.Context, d Dahua, at func(string)) (*Session, error) {
	if d.Channel < 0 {
		return nil, ErrUnsupported
	}
	t := &dahuaTalk{d: d, at: at}
	if err := t.open(ctx); err != nil {
		t.hangUp()
		return nil, fmt.Errorf("dahua: %w", err)
	}
	path, law := "dahua PCMA/"+strconv.Itoa(t.rate), pcm.PCMtoPCMA
	switch t.format {
	case dhMuLaw:
		path, law = "dahua PCMU/8000", pcm.PCMtoPCMU
	case dhAAC:
		path = "dahua AAC/" + strconv.Itoa(t.rate)
	}
	if d.Recorder {
		path = fmt.Sprintf("%s, recorder, format %d", path, t.format)
	}
	s := &Session{Path: path, encode: law, done: make(chan struct{})}
	var once sync.Once
	end := func() { once.Do(func() { close(s.done) }) }
	s.out = func(b []byte) {
		if err := t.write(b); err != nil {
			end()
		}
	}
	read := make(chan struct{}) // closed when the device is done talking
	s.stop = func() {
		end()
		t.stopTalk()
		t.bye(read)
		t.hangUp()
	}
	go func() { drain(t.sub); end() }()
	go func() { drain(t.ctrl); close(read); end() }()
	go t.keepAlive(s.done)
	go s.pace()
	return s, nil
}

func (t *dahuaTalk) open(ctx context.Context) error {
	var err error
	t.at("connect")
	if t.ctrl, err = t.dial(ctx); err != nil {
		return err
	}
	t.at("login")
	// One login try only: devices lock an account after a few refused ones.
	if err := t.login(); err != nil {
		return err
	}
	t.at("add object")
	if err := t.text(t.ctrl, "TransactionID:6", "Method:AddObject",
		"ParameterName:Dahua.Device.Network.ControlConnection.Passive", "ConnectProtocol:0"); err != nil {
		return err
	}
	kv, err := await(t.ctrl, "AddObjectResponse")
	if err != nil {
		return fmt.Errorf("add object: %w", err)
	}
	if t.connID = kv["ConnectionID"]; t.connID == "" {
		return fmt.Errorf("add object: %q, no connection id", kv["FaultCode"])
	}
	t.at("sound connection")
	if t.sub, err = t.dial(ctx); err != nil {
		return err
	}
	if err := t.text(t.sub, "TransactionID:0", "Method:GetParameterNames",
		"ParameterName:Dahua.Device.Network.ControlConnection.AckSubChannel",
		"SessionID:"+strconv.FormatUint(uint64(t.session), 10), "ConnectionID:"+t.connID, "Encrypt:0"); err != nil {
		return err
	}
	if kv, err = await(t.sub, "AckSubChannel"); err != nil {
		return fmt.Errorf("sound connection: %w", err)
	}
	if kv["FaultCode"] != "OK" {
		return fmt.Errorf("sound connection: %q", kv["FaultCode"])
	}
	if _, err := t.sub.Write(dhFrameOf(dhKeepAlive, nil)); err != nil {
		return err
	}
	if err := t.start(); err != nil {
		return err
	}
	_ = t.ctrl.SetDeadline(time.Time{})
	_ = t.sub.SetDeadline(time.Time{})
	return nil
}

// Values of EncodeFormat (NetSDK's DH_TALK_CODING_TYPE).
const (
	dhPCM   = 1 // what Dahua's own client asks for; A-law is taken with it too
	dhALaw  = 2
	dhMuLaw = 4
	dhAAC   = 8
)

// dhKind is a way to ask for the talk. Devices differ in the rate they take
// and in whether they want the Type line.
type dhKind struct {
	format, rate int
	typed        bool
}

func (k dhKind) String() string {
	s := fmt.Sprintf("format %d/%d", k.format, k.rate)
	if k.typed {
		s += " typed"
	}
	return s
}

// Only A-law and AAC are sent at 16 kHz.
var dhRecorderKinds = []dhKind{
	{dhPCM, 8000, false}, {dhPCM, 8000, true}, {dhALaw, 8000, true}, {dhAAC, 16000, true},
	{dhALaw, 16000, true}, {dhPCM, 16000, true}, {dhMuLaw, 8000, true}, {dhAAC, 8000, true},
}

// start asks for the talk. A recorder passes on only what the camera behind it
// takes, so it is offered one format after the other; the errors say what it
// answered to each.
func (t *dahuaTalk) start() error {
	kinds := []dhKind{{dhPCM, SampleRate, false}}
	if t.d.Recorder {
		kinds = dhRecorderKinds
	}
	var refused []string
	noWay := true
	for _, f := range kinds {
		t.at("start")
		t.dhKind = f
		_ = t.ctrl.SetDeadline(time.Now().Add(t.d.timeout()))
		if err := t.talkState(true); err != nil {
			return err
		}
		reply := dhReply
		if t.d.Timeout > dhTimeout {
			reply *= 2
		}
		_ = t.ctrl.SetReadDeadline(time.Now().Add(reply))
		kv, err := await(t.ctrl, "Talk.General")
		var ne net.Error
		if err != nil && !(errors.As(err, &ne) && ne.Timeout()) {
			return fmt.Errorf("start talking: %w", err)
		}
		if code := kv["FaultCode"]; err == nil && code != "" && code != "OK" {
			refused = append(refused, fmt.Sprintf("%v %q", f, strings.TrimSpace(code+" "+kv["ErrorReason"])))
			noWay = noWay && code == "Error"
			continue
		}
		if f.format == dhAAC {
			if t.enc, err = aac.NewEncoder(uint32(f.rate), 1, 2*f.rate); err != nil {
				return err
			}
			t.adts = aac.CodecToADTS(aac.ConfigToCodec(t.enc.Config()))
		}
		return nil
	}
	if noWay {
		return fmt.Errorf("%w: %s", errNoWay, strings.Join(refused, ", "))
	}
	return fmt.Errorf("start talking: %s", strings.Join(refused, ", "))
}

func (t *dahuaTalk) dial(ctx context.Context) (net.Conn, error) {
	c, err := (&net.Dialer{Timeout: t.d.timeout()}).DialContext(ctx, "tcp", t.d.Addr)
	if err != nil {
		return nil, fmt.Errorf("port not open: %w", err)
	}
	_ = c.SetDeadline(time.Now().Add(t.d.timeout()))
	return c, nil
}

func (t *dahuaTalk) login() error {
	hello := dhFrameOf(dhLogin, nil)
	copy(hello[24:], []byte{0x05, 0x02, 0x00, 0x01, 0x00, 0x00, 0xA1, 0xAA})
	if _, err := t.ctrl.Write(hello); err != nil {
		return err
	}
	h, body, err := readDahua(t.ctrl)
	if err != nil {
		return fmt.Errorf("login: %w", err)
	}
	kv := parseDahua(body)
	if h[0] != dhLoginAck || kv["Realm"] == "" || kv["Random"] == "" {
		return errors.New("login: the device asks for another kind of login")
	}
	c := t.d.Creds
	req := dhFrameOf(dhLogin, []byte(c.Username+"&&"+dahuaDigest(c, kv["Realm"], kv["Random"])))
	copy(req[24:], []byte{0x05, 0x02, 0x00, 0x08, 0x00, 0x00, 0xA1, 0xAA})
	if _, err := t.ctrl.Write(req); err != nil {
		return err
	}
	if h, _, err = readDahua(t.ctrl); err != nil {
		return fmt.Errorf("login: %w", err)
	}
	if t.session = binary.LittleEndian.Uint32(h[16:]); t.session == 0 {
		return fmt.Errorf("%w, code %d", errLogin, h[8])
	}
	return nil
}

func (t *dahuaTalk) talkState(on bool) error {
	id, depth, freq, state := "7", "16", strconv.Itoa(t.rate), "1"
	if !on {
		id, depth, freq, state = "8", "0", "0", "0"
	}
	mode := "0"
	if t.d.Recorder {
		mode = "1"
	}
	lines := []string{"TransactionID:" + id, "Method:GetParameterNames",
		"ParameterName:Dahua.Device.Network.Talk.General", "Channel:" + strconv.Itoa(t.d.Channel),
		"EncodeFormat:" + strconv.Itoa(t.format), "Depth:" + depth, "Frequency:" + freq, "State:" + state,
		"ConnectionID:" + t.connID, "TalkMode:" + mode}
	if t.typed {
		lines = append(lines, "Type:0")
	}
	return t.text(t.ctrl, lines...)
}

func (t *dahuaTalk) stopTalk() {
	if t.talkState(false) == nil {
		_ = t.text(t.ctrl, "TransactionID:9", "Method:DeleteObject",
			"ParameterName:Dahua.Device.Network.ControlConnection.Passive", "ConnectionID:"+t.connID)
	}
}

// bye says nothing more is coming and waits a moment for the device to close,
// while its replies are still read. Closing at once would reset the connection
// when a reply comes in, and the device could lose the end of the talk.
func (t *dahuaTalk) bye(read <-chan struct{}) {
	tc, ok := t.ctrl.(*net.TCPConn)
	if !ok || tc.CloseWrite() != nil {
		return
	}
	select {
	case <-read:
	case <-time.After(dhBye):
	}
}

func (t *dahuaTalk) hangUp() {
	for _, c := range []net.Conn{t.sub, t.ctrl} {
		if c != nil {
			_ = c.Close()
		}
	}
}

func (t *dahuaTalk) keepAlive(done <-chan struct{}) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-tick.C:
			if t.control(dhFrameOf(dhKeepAlive, nil)) != nil {
				return
			}
		}
	}
}

// write sends sound (8 kHz, µ-law or A-law) in frames of 40 ms, or as AAC.
// Only the pacing goroutine calls it.
func (t *dahuaTalk) write(b []byte) error {
	if t.enc != nil {
		return t.writeAAC(b)
	}
	if t.rate == 2*SampleRate {
		up := make([]byte, 0, 2*len(b))
		for _, v := range t.wide(b) {
			up = append(up, pcm.PCMtoPCMA(v))
		}
		b = up
	}
	t.buf = append(t.buf, b...)
	for n := t.rate / 25; len(t.buf) >= n; t.buf = t.buf[n:] {
		if err := t.sound(t.buf[:n]); err != nil {
			return err
		}
	}
	return nil
}

// wide doubles the rate of A-law, filling in between the samples.
func (t *dahuaTalk) wide(alaw []byte) []int16 {
	out := make([]int16, 0, 2*len(alaw))
	for _, b := range alaw {
		v := pcm.PCMAtoPCM(b)
		out = append(out, int16((int(t.last)+int(v))/2), v)
		t.last = v
	}
	return out
}

func (t *dahuaTalk) writeAAC(alaw []byte) error {
	if t.rate == 2*SampleRate {
		t.pcm = append(t.pcm, t.wide(alaw)...)
	} else {
		for _, b := range alaw {
			t.pcm = append(t.pcm, pcm.PCMAtoPCM(b))
		}
	}
	for n := t.enc.FrameSize(); len(t.pcm) >= n; t.pcm = t.pcm[n:] {
		f, err := t.enc.Encode(append([]byte(nil), t.adts...), t.pcm[:n])
		if err != nil {
			return err
		}
		aac.WriteADTSSize(f, uint16(len(f)))
		if err := t.sound(f); err != nil {
			return err
		}
	}
	return nil
}

func (t *dahuaTalk) sound(b []byte) error {
	_ = t.sub.SetWriteDeadline(time.Now().Add(dhTimeout))
	_, err := t.sub.Write(dahuaAudio(b, t.dhKind))
	return err
}

func dahuaAudio(alaw []byte, k dhKind) []byte {
	sub := []byte{0, 0, 1, 0xF0, 0x0E /* A-law */, 2 /* 8 kHz */, 0, 0}
	switch k.format {
	case dhMuLaw:
		sub[4] = 0x0A
	case dhAAC:
		sub[4] = 0x1A
	}
	if k.rate == 16000 {
		sub[5] = 4
	}
	binary.LittleEndian.PutUint16(sub[6:], uint16(len(alaw)))
	f := dhFrameOf(dhAudio, append(sub, alaw...))
	f[8] = 2
	if k.format == dhAAC {
		f[8] = dhAAC
	}
	binary.LittleEndian.PutUint32(f[9:], 16)
	binary.LittleEndian.PutUint32(f[13:], 1)
	binary.LittleEndian.PutUint32(f[17:], uint32(k.rate))
	return f
}

func (t *dahuaTalk) text(c net.Conn, lines ...string) error {
	f := dhFrameOf(dhText, []byte(strings.Join(lines, "\r\n")+"\r\n\r\n"))
	if c == t.ctrl {
		return t.control(f)
	}
	_, err := c.Write(f)
	return err
}

func (t *dahuaTalk) control(f []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	_ = t.ctrl.SetWriteDeadline(time.Now().Add(dhTimeout))
	_, err := t.ctrl.Write(f)
	return err
}

func dhFrameOf(cmd byte, body []byte) []byte {
	f := make([]byte, dhHeader, dhHeader+len(body))
	f[0] = cmd
	if cmd == dhLogin {
		f[1], f[3] = 0x05, 0x60
	}
	binary.LittleEndian.PutUint32(f[4:], uint32(len(body)))
	return append(f, body...)
}

func readDahua(r io.Reader) (h [dhHeader]byte, body []byte, err error) {
	if _, err = io.ReadFull(r, h[:]); err != nil {
		return h, nil, err
	}
	n := binary.LittleEndian.Uint32(h[4:])
	if n > dhMaxBody {
		return h, nil, errors.New("not Dahua's protocol")
	}
	body = make([]byte, n)
	_, err = io.ReadFull(r, body)
	return h, body, err
}

// drain reads and drops what the device sends (its microphone, answers to
// keepalives): left unread, it would stop playing.
func drain(r io.Reader) {
	for {
		if _, _, err := readDahua(r); err != nil {
			return
		}
	}
}

// await reads until a text answer that mentions want.
func await(r io.Reader, want string) (map[string]string, error) {
	for range 32 {
		h, body, err := readDahua(r)
		if err != nil {
			return nil, err
		}
		if h[0] == dhText && strings.Contains(string(body), want) {
			return parseDahua(body), nil
		}
	}
	return nil, errors.New("no answer")
}

func parseDahua(body []byte) map[string]string {
	kv := map[string]string{}
	for _, line := range strings.Split(strings.TrimRight(string(body), "\x00\r\n"), "\r\n") {
		if k, v, ok := strings.Cut(line, ":"); ok {
			kv[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return kv
}

// dahuaDigest is the login's proof of the password: today's digest and the
// one of old firmware, each bound to the device's random number.
func dahuaDigest(c model.Credentials, realm, random string) string {
	md := func(s string) string {
		b := md5.Sum([]byte(s))
		return strings.ToUpper(hex.EncodeToString(b[:]))
	}
	sum := md5.Sum([]byte(c.Password))
	old := make([]byte, 8)
	for i := range old {
		old[i] = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"[(int(sum[2*i])+int(sum[2*i+1]))%62]
	}
	head := c.Username + ":" + random + ":"
	return md(head+md(c.Username+":"+realm+":"+c.Password)) + md(head+string(old))
}
