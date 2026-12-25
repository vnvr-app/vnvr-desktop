package dahua

import (
	"context"
	"errors"
	"net/url"
	"strconv"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/rtsp"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Many Dahua and Imou firmwares turn their HTTP CGI off (404 or no answer)
// while RTSP keeps working with the device's main accounts. When CGI is not
// available, the driver checks the credentials and reads the codecs with an
// RTSP DESCRIBE on port 554 and reports a single-channel camera.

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

func errorsIs(err, target error) bool { return err != nil && errors.Is(err, target) }
