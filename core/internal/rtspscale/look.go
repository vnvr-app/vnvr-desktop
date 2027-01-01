package rtspscale

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// soundWait is how long Look goes on for the sound once the pictures are known.
const soundWait = 400 * time.Millisecond

// Look plays upstream for a moment to see whether its video is encrypted and,
// with a key, whether the key opens it. It returns as soon as that is known;
// when ctx ends first, what was seen up to then (which may be nothing).
func (p *Proxy) Look(ctx context.Context, upstream, key string) (Seal, error) {
	var b [8]byte
	_, _ = rand.Read(b[:])
	name := "look-" + hex.EncodeToString(b[:])
	local, err := p.Register(name, upstream, Options{Key: key, look: true})
	if err != nil {
		return Seal{}, err
	}
	defer p.Drop(name)
	seen := func() Seal {
		p.mu.Lock()
		defer p.mu.Unlock()
		if r := p.names[name]; r != nil {
			return r.seen
		}
		return Seal{}
	}

	u, err := url.Parse(local)
	if err != nil {
		return Seal{}, err
	}
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", u.Host)
	if err != nil {
		return Seal{}, err
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { _ = c.SetDeadline(time.Unix(1, 0)) })
	defer stop()

	r := bufio.NewReaderSize(c, 64<<10)
	n, session := 0, ""
	ask := func(method, uri string, hdr ...[2]string) (*message, error) {
		n++
		m := &message{first: method + " " + uri + " RTSP/1.0", hdr: append([][2]string{{"CSeq", strconv.Itoa(n)}}, hdr...)}
		if session != "" {
			m.set("Session", session)
		}
		if _, err := c.Write(m.bytes()); err != nil {
			return nil, err
		}
		for {
			v, err := read(r)
			if err != nil {
				return nil, err
			}
			if a, ok := v.(*message); ok && a.isResponse() {
				if a.status() != 200 {
					return nil, fmt.Errorf("rtspscale: %s answered %d", method, a.status())
				}
				return a, nil
			}
		}
	}

	res, err := ask("DESCRIBE", local, [2]string{"Accept", "application/sdp"})
	if err != nil {
		return seen(), err
	}
	if s := seen(); s.Foreign {
		return s, nil
	}
	base := local
	if b := res.get("Content-Base"); b != "" {
		base = b
	}
	ch, sound := 0, false
	for _, tr := range controls(string(res.body)) {
		a, err := ask("SETUP", join(base, tr.control), [2]string{"Transport", fmt.Sprintf("RTP/AVP/TCP;unicast;interleaved=%d-%d", ch, ch+1)})
		if err != nil {
			if tr.audio {
				continue
			}
			return seen(), err
		}
		session, _, _ = strings.Cut(a.get("Session"), ";")
		sound = sound || tr.audio
		ch += 2
	}
	if ch == 0 {
		return seen(), errors.New("rtspscale: no video in the stream")
	}
	if _, err := ask("PLAY", base, [2]string{"Range", "npt=0.000-"}); err != nil {
		return seen(), err
	}
	known := false
	for {
		s := seen()
		if !known && (s.Video && (key == "" || s.Key != KeyUnknown) || s.Clear && !s.Video) {
			known = true
			if !sound || !s.Video || s.Audio {
				break
			}
			_ = c.SetReadDeadline(time.Now().Add(soundWait))
		}
		if known && s.Audio {
			break
		}
		if _, err := read(r); err != nil {
			break
		}
	}
	return seen(), nil
}

type control struct {
	audio   bool
	control string
}

// controls lists the first video and the first audio track of an SDP.
func controls(sdp string) (out []control) {
	kind, had := "", map[string]bool{}
	for _, l := range strings.Split(sdp, "\n") {
		l = strings.TrimSpace(l)
		if r, ok := strings.CutPrefix(l, "m="); ok {
			kind, _, _ = strings.Cut(r, " ")
			continue
		}
		if r, ok := strings.CutPrefix(l, "a=control:"); ok && (kind == "video" || kind == "audio") && !had[kind] {
			had[kind] = true
			out = append(out, control{kind == "audio", r})
		}
	}
	return out
}

func join(base, ctl string) string {
	switch {
	case strings.HasPrefix(ctl, "rtsp://"):
		return ctl
	case ctl == "" || ctl == "*":
		return base
	}
	return strings.TrimSuffix(base, "/") + "/" + ctl
}
