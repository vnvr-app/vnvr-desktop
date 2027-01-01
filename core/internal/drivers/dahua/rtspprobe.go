package dahua

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/rtsp"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Many Dahua and Imou firmwares turn their HTTP CGI off (404 or no answer)
// while RTSP keeps working with the device's main accounts. When CGI is not
// available, the driver checks the credentials and reads the codecs with an
// RTSP DESCRIBE on port 554, and counts the channels the same way.

// rtspPort is the device RTSP port; tests point it at a local server.
var rtspPort = rtsp.DefaultPort

// rtspPortFor is the RTSP port to dial for t.
func rtspPortFor(t drivers.Target) int {
	if t.RTSPPort > 0 {
		return t.RTSPPort
	}
	return rtspPort
}

// cgiOff reports whether err means the CGI interface is not usable.
func cgiOff(err error) bool {
	return errorsIs(err, drivers.ErrUnsupported) || errorsIs(err, drivers.ErrUnreachable)
}

// rtspStreams describes the main and sub stream of channel 1 over RTSP.
func rtspStreams(ctx context.Context, t drivers.Target) (main, sub model.StreamInfo, err error) {
	mc, err := rtspDescribe(ctx, t, 1, "0")
	if err != nil {
		return main, sub, err
	}
	main.Codec = mc
	if sc, err := rtspDescribe(ctx, t, 1, "1"); err == nil {
		sub.Codec = sc
	}
	return main, sub, nil
}

const (
	rtspWindow = 8 // channels asked for in one go; no video there ends the list
	rtspWidth  = 4 // at the same time
)

// rtspSilence is how long a channel may take to answer. A recorder says
// nothing at all for a camera that is offline. Tests shorten it.
var rtspSilence = 3 * time.Second

// What the device answered for one channel.
type rtspAnswer int

const (
	rtspUnasked rtspAnswer = iota
	rtspSilent             // nothing: an offline camera, or the device went away
	rtspVideo              // a stream
	rtspRefused            // there is no such channel
	rtspStop               // the login is refused: ask no more
)

// rtspAsk asks for the main stream of channel n, after channel 1 took the
// login. A DHI-NVR2108HS-4KS2 (8 channels, 2 offline) answers 404 for channel
// 9 and 403 for 10 and up, so 403 is not a locked account here.
func rtspAsk(ctx context.Context, t drivers.Target, n int) (string, rtspAnswer) {
	codec, err := rtspDescribe(ctx, t, n, "0")
	switch {
	case err == nil && codec != "":
		return codec, rtspVideo
	case err == nil, errorsIs(err, drivers.ErrNoChannel), errorsIs(err, drivers.ErrUnsupported), errorsIs(err, drivers.ErrLocked):
		return "", rtspRefused
	case errorsIs(err, drivers.ErrUnreachable):
		return "", rtspSilent
	}
	return "", rtspStop
}

// rtspChannels lists the channels over RTSP: those that give video, and as
// offline those before them, or before a refused number, that do not. The list
// ends after a whole window without video. A camera that answers to any number
// has one channel. So has a device behind a tunnel, where each question takes
// seconds.
func rtspChannels(ctx context.Context, t drivers.Target) ([]model.Channel, error) {
	main, sub, err := rtspStreams(ctx, t)
	if err != nil {
		return nil, err
	}
	out := []model.Channel{{Index: 1, Name: "Channel 1", Online: true, Main: main, Sub: sub}}
	if t.RTSPPort > 0 {
		return out, nil
	}
	if t.Timeout == 0 {
		t.Timeout = rtspSilence
	}
	if _, a := rtspAsk(ctx, t, maxChannel); a != rtspRefused {
		return out, nil
	}
	// Channels up to n that are not listed yet are offline.
	fill := func(n int) {
		for len(out) < n {
			i := len(out) + 1
			out = append(out, model.Channel{Index: i, Name: "Channel " + strconv.Itoa(i)})
		}
	}
	silent := 0 // the last channel that did not answer, until one after it does
	for first := 2; first+rtspWindow <= maxChannel; first += rtspWindow {
		var got [rtspWindow]model.Channel
		var said [rtspWindow]rtspAnswer
		var stop atomic.Bool
		drivers.Each(rtspWindow, rtspWidth, func(i int) {
			if stop.Load() {
				return
			}
			n := first + i
			codec, a := rtspAsk(ctx, t, n)
			said[i] = a
			if a == rtspStop {
				stop.Store(true)
			}
			if a != rtspVideo {
				return
			}
			got[i] = model.Channel{Index: n, Name: "Channel " + strconv.Itoa(n), Online: true, Main: model.StreamInfo{Codec: codec}}
			if sc, err := rtspDescribe(ctx, t, n, "1"); err == nil {
				got[i].Sub.Codec = sc
			}
		})
		video := false
		for i, a := range said {
			switch a {
			case rtspVideo:
				fill(first + i - 1)
				out = append(out, got[i])
				video, silent = true, 0
			case rtspSilent:
				silent = first + i
			case rtspRefused:
				// The device still answers, so the silent ones before are offline cameras.
				if silent > 0 {
					fill(silent)
					silent = 0
				}
			}
		}
		if !video || stop.Load() {
			break
		}
	}
	return out, nil
}

// rtspDescribe sends DESCRIBE (answering one Digest or Basic challenge) and
// returns the video codec found in the SDP ("h264", "h265" or "").
func rtspDescribe(ctx context.Context, t drivers.Target, channel int, subtype string) (string, error) {
	u := rtsp.URL(t.Host, rtspPortFor(t), "/cam/realmonitor", url.Values{"channel": {strconv.Itoa(channel)}, "subtype": {subtype}}).String()
	return describeURL(ctx, t, u)
}

// describeURL sends DESCRIBE for u (no credentials in u) on the device's RTSP port.
func describeURL(ctx context.Context, t drivers.Target, u string) (string, error) {
	return rtsp.Describe(ctx, t, rtspPortFor(t), u)
}

// sdpCodec returns the codec of the first video rtpmap in an SDP.
func sdpCodec(sdp string) string { return rtsp.SDPCodec(sdp) }

// streamURL reads the host, the RTSP port and the channel of a Dahua stream address.
func streamURL(raw string) (host string, port, channel int, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "rtsp" || (u.Path != "/cam/realmonitor" && u.Path != "/cam/playback") {
		return "", 0, 0, false
	}
	port, channel = rtsp.DefaultPort, 1
	if p := u.Port(); p != "" {
		port, _ = strconv.Atoi(p)
	}
	if c := u.Query().Get("channel"); c != "" {
		channel, err = strconv.Atoi(c)
	}
	return u.Hostname(), port, channel, err == nil && channel >= 1 && channel <= maxChannel
}

func errorsIs(err, target error) bool { return err != nil && errors.Is(err, target) }
