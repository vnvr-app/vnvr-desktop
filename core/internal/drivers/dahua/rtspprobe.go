package dahua

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"sync/atomic"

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
	rtspWindow = 8 // channels asked for in one go; none there ends the list
	rtspWidth  = 4 // at the same time
)

// rtspChannels lists the channels that give video over RTSP. A recorder
// refuses the numbers it has no camera for, so the list ends after a whole
// window of refusals; one skipped before that is kept, offline. A camera that
// answers to any number has one channel. So has a device behind a tunnel,
// where each question takes seconds.
func rtspChannels(ctx context.Context, t drivers.Target) ([]model.Channel, error) {
	main, sub, err := rtspStreams(ctx, t)
	if err != nil {
		return nil, err
	}
	out := []model.Channel{{Index: 1, Name: "Channel 1", Online: true, Main: main, Sub: sub}}
	if t.RTSPPort > 0 {
		return out, nil
	}
	if _, err := rtspDescribe(ctx, t, maxChannel, "0"); err == nil || !refused(err) {
		return out, nil
	}
	for first := 2; first+rtspWindow <= maxChannel; first += rtspWindow {
		var got [rtspWindow]model.Channel
		var stop atomic.Bool // the device stopped answering, or refuses the login
		drivers.Each(rtspWindow, rtspWidth, func(i int) {
			if stop.Load() {
				return
			}
			n := first + i
			codec, err := rtspDescribe(ctx, t, n, "0")
			if err != nil || codec == "" {
				if err != nil && !refused(err) {
					stop.Store(true)
				}
				return
			}
			got[i] = model.Channel{Index: n, Name: "Channel " + strconv.Itoa(n), Online: true, Main: model.StreamInfo{Codec: codec}}
			if sc, err := rtspDescribe(ctx, t, n, "1"); err == nil {
				got[i].Sub.Codec = sc
			}
		})
		last := len(out)
		for i, c := range got {
			if c.Index == 0 {
				continue
			}
			for n := len(out) + 1; n < first+i; n++ {
				out = append(out, model.Channel{Index: n, Name: "Channel " + strconv.Itoa(n)})
			}
			out = append(out, c)
		}
		if len(out) == last || stop.Load() {
			break
		}
	}
	return out, nil
}

// refused: the device answered that it has no such video.
func refused(err error) bool {
	return errorsIs(err, drivers.ErrNoChannel) || errorsIs(err, drivers.ErrUnsupported)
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
