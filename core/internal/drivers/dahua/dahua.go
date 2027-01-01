// Package dahua is the driver for Dahua, KBVision and Imou (with LAN access)
// recorders and cameras, over the HTTP CGI API and RTSP.
package dahua

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/rtsp"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func init() { drivers.Register(Driver{}) }

const maxChannel = 1024

// Driver implements drivers.Driver for Dahua CGI devices.
type Driver struct{}

// Vendor implements drivers.Driver.
func (Driver) Vendor() model.Vendor { return model.VendorDahua }

// Probe reads magicBox.cgi (which checks the credentials) and counts channels.
func (Driver) Probe(ctx context.Context, t drivers.Target) (*model.DeviceInfo, error) {
	c := httpauth.Client(t)
	sys, err := getKV(ctx, c, t, "/cgi-bin/magicBox.cgi?action=getSystemInfo")
	if cgiOff(err) {
		if _, _, rerr := rtspStreams(ctx, t); rerr != nil {
			return nil, rerr
		}
		info := &model.DeviceInfo{Vendor: model.VendorDahua, ChannelCount: 1, NoAPI: true}
		octx, cancel := context.WithTimeout(ctx, ownPortWait)
		defer cancel()
		ownPortInfo(octx, t, info)
		return info, nil
	}
	if err != nil {
		return nil, err
	}
	info := &model.DeviceInfo{Vendor: model.VendorDahua, Serial: sys["serialNumber"], Model: sys["deviceType"]}
	if kv, err := getKV(ctx, c, t, "/cgi-bin/magicBox.cgi?action=getDeviceType"); err == nil && kv["type"] != "" {
		info.Model = kv["type"]
	} else if err != nil && !errors.Is(err, drivers.ErrUnsupported) {
		return nil, err
	}
	if kv, err := getKV(ctx, c, t, "/cgi-bin/magicBox.cgi?action=getSoftwareVersion"); err == nil {
		info.Firmware = kv["version"]
	} else if !errors.Is(err, drivers.ErrUnsupported) {
		return nil, err
	}
	chans, err := channels(ctx, cgiAsker(c, t))
	if err != nil && !errors.Is(err, drivers.ErrUnsupported) {
		return nil, err
	}
	info.ChannelCount = max(len(chans), 1)
	return info, nil
}

// Channels implements drivers.Driver.
func (Driver) Channels(ctx context.Context, t drivers.Target) ([]model.Channel, error) {
	out, err := channels(ctx, cgiAsker(httpauth.Client(t), t))
	if cgiOff(err) {
		if hasOwnPort(t) {
			if list, oerr := ownPortChannels(ctx, t); oerr == nil {
				return list, nil
			}
		}
		list, rerr := rtspChannels(ctx, t)
		if rerr != nil && errors.Is(err, drivers.ErrUnsupported) && !errors.Is(rerr, drivers.ErrAuth) {
			return nil, err // it answers HTTP: the caller goes by the count
		}
		if rerr == nil {
			ownPortPTZ(ctx, t, list)
		}
		return list, rerr
	}
	return out, err
}

func channels(ctx context.Context, ask asker) ([]model.Channel, error) {
	count, recorder, err := channelCount(ctx, ask)
	if err != nil {
		return nil, err
	}

	titles, err := ask(ctx, "/cgi-bin/configManager.cgi?action=getConfig&name=ChannelTitle")
	if err != nil && !errors.Is(err, drivers.ErrUnsupported) {
		return nil, err
	}
	names := map[int]string{}
	for k, v := range titles {
		// table.ChannelTitle[3].Name=Lobby
		if i, field, ok := indexed(k, "table.ChannelTitle["); ok && field == "Name" {
			names[i] = v
		}
	}
	if count == 0 {
		for i := range names {
			count = max(count, i+1)
		}
	}
	none := count == 0
	if none {
		count = 1 // a camera that answers none of the above
	}
	// Codecs and resolutions from the encode config.
	enc, err := ask(ctx, "/cgi-bin/configManager.cgi?action=getConfig&name=Encode")
	if err != nil && !errors.Is(err, drivers.ErrUnsupported) {
		return nil, err
	}
	if none && len(enc) == 0 {
		return nil, fmt.Errorf("%w: nothing about its channels", drivers.ErrUnsupported)
	}
	// A hybrid recorder counts its network and its analog inputs apart, so
	// the count can leave some out: every channel with video set up counts.
	counted := count
	video := withVideo(enc)
	if recorder {
		for i := range video {
			count = max(count, i+1)
		}
		if len(video) == 0 {
			for i := range names {
				count = max(count, i+1)
			}
		}
	}
	count = min(count, maxChannel)

	out := make([]model.Channel, count)
	for i := range out {
		name := strings.TrimSpace(names[i])
		if name == "" {
			name = fmt.Sprintf("Channel %d", i+1)
		}
		out[i] = model.Channel{Index: i + 1, Name: name, Online: true}
	}

	// Connection state of remote channels (recorders only). [CẦN KIỂM CHỨNG]
	states, err := ask(ctx, "/cgi-bin/LogicDeviceManager.cgi?action=getCameraState&uniqueChannels[0]=-1")
	if err != nil && !errors.Is(err, drivers.ErrUnsupported) {
		return nil, err
	}
	stateCh := map[int]int{} // states[i] -> 0-based channel
	stated := map[int]bool{} // channels whose state is known
	for k, v := range states {
		if i, field, ok := indexed(k, "states["); ok && field == "channel" {
			if n, err := strconv.Atoi(v); err == nil {
				stateCh[i] = n
			}
		}
	}
	for k, v := range states {
		if i, field, ok := indexed(k, "states["); ok && field == "connectionState" {
			n, ok := stateCh[i]
			if !ok {
				if count > counted {
					continue // of a network input, but not which channel that is
				}
				n = i
			}
			if n >= 0 && n < len(out) {
				out[n].Online = strings.EqualFold(v, "Connected")
				stated[n] = true
			}
		}
	}

	for k, v := range enc {
		// table.Encode[0].MainFormat[0].Video.Compression=H.265
		i, field, ok := indexed(k, "table.Encode[")
		if !ok || i >= len(out) {
			continue
		}
		ch := &out[i]
		var si *model.StreamInfo
		switch {
		case strings.HasPrefix(field, "MainFormat[0]."):
			si, field = &ch.Main, strings.TrimPrefix(field, "MainFormat[0].")
			if field == "AudioEnable" {
				ch.HasAudio = strings.EqualFold(v, "true")
			}
		case strings.HasPrefix(field, "ExtraFormat[0]."):
			si, field = &ch.Sub, strings.TrimPrefix(field, "ExtraFormat[0].")
		default:
			continue
		}
		switch field {
		case "Video.Compression":
			si.Codec = codec(v)
		case "Video.Width":
			si.Width, _ = strconv.Atoi(v)
		case "Video.Height":
			si.Height, _ = strconv.Atoi(v)
		}
	}

	// PTZ capability per channel with a camera. [CẦN KIỂM CHỨNG] on recorders
	// whose cameras are not Dahua: the caps then reflect the recorder's
	// own PTZ protocol setting for that input.
	for i := range out {
		if out[i].Main.Codec == "" && out[i].Sub.Codec == "" {
			continue
		}
		caps, err := ask(ctx, "/cgi-bin/ptz.cgi?action=getCurrentProtocolCaps&channel="+strconv.Itoa(i+1))
		if err != nil {
			// The channels a hybrid did not count are not worth failing for.
			if errors.Is(err, drivers.ErrUnsupported) || i >= counted && errors.Is(err, drivers.ErrUnreachable) {
				continue
			}
			return nil, err
		}
		out[i].HasPTZ = hasPTZ(caps)
	}

	// Recorders whose firmware has no getCameraState (or, on a hybrid, gives
	// it for network channels only) still list every slot in the encode
	// config, but an empty slot has no video codec. When other channels do
	// report one, a channel with neither state nor codec has no camera.
	for i := range out {
		if len(video) > 0 && !stated[i] && !video[i] {
			out[i].Online = false
		}
	}
	return out, nil
}

// withVideo is the set of channels (from 0) with a video codec set up.
func withVideo(enc map[string]string) map[int]bool {
	out := map[int]bool{}
	for k, v := range enc {
		i, field, ok := indexed(k, "table.Encode[")
		if ok && i < maxChannel && v != "" && (field == "MainFormat[0].Video.Compression" || field == "ExtraFormat[0].Video.Compression") {
			out[i] = true
		}
	}
	return out
}

// channelCount asks for the number of remote (IP) inputs, then local inputs.
// It returns 0 when neither is known. A device with network inputs, or with
// several inputs, is a recorder.
func channelCount(ctx context.Context, ask asker) (n int, recorder bool, err error) {
	kv, err := ask(ctx, "/cgi-bin/magicBox.cgi?action=getProductDefinition&name=MaxRemoteInputChannels")
	if err != nil && !errors.Is(err, drivers.ErrUnsupported) {
		return 0, false, err
	}
	n, _ = strconv.Atoi(kv["table.MaxRemoteInputChannels"])
	if n > 0 {
		return n, true, nil
	}
	kv, err = ask(ctx, "/cgi-bin/devVideoInput.cgi?action=getCollect")
	if err != nil && !errors.Is(err, drivers.ErrUnsupported) {
		return 0, false, err
	}
	n, _ = strconv.Atoi(kv["result"])
	return n, n > 1, nil
}

// LiveSource returns rtsp://user:pass@host:554/cam/realmonitor?channel=N&subtype=0|1.
func (Driver) LiveSource(t drivers.Target, channel int, kind model.StreamKind) (string, error) {
	if channel < 1 || channel > maxChannel {
		return "", drivers.ErrNoChannel
	}
	sub := "0"
	switch kind {
	case model.StreamMain, "":
	case model.StreamSub:
		sub = "1"
	default:
		return "", fmt.Errorf("dahua: unknown stream kind %q", kind)
	}
	u := rtsp.URL(t.Host, rtspPortFor(t), "/cam/realmonitor", url.Values{"channel": {strconv.Itoa(channel)}, "subtype": {sub}})
	return rtsp.WithCredentials(u, t.Creds), nil
}

// Snapshot returns a JPEG from /cgi-bin/snapshot.cgi?channel=N.
func (Driver) Snapshot(ctx context.Context, t drivers.Target, channel int) ([]byte, error) {
	if channel < 1 || channel > maxChannel {
		return nil, drivers.ErrNoChannel
	}
	r, err := httpauth.Get(ctx, httpauth.Client(t), httpauth.BaseURL(t, 80)+"/cgi-bin/snapshot.cgi?channel="+strconv.Itoa(channel))
	if err != nil {
		return nil, err
	}
	if err := check(r); err != nil {
		if errors.Is(err, drivers.ErrUnsupported) && r.Status == http.StatusBadRequest {
			return nil, drivers.ErrNoChannel
		}
		return nil, err
	}
	if !bytes.HasPrefix(r.Body, []byte{0xFF, 0xD8}) {
		return nil, fmt.Errorf("dahua: snapshot is not a JPEG")
	}
	return r.Body, nil
}

// cgiAsker is getKV for one device.
func cgiAsker(c *http.Client, t drivers.Target) asker {
	return func(ctx context.Context, pathQuery string) (map[string]string, error) {
		return getKV(ctx, c, t, pathQuery)
	}
}

// getKV fetches a CGI text response of key=value lines.
func getKV(ctx context.Context, c *http.Client, t drivers.Target, pathQuery string) (map[string]string, error) {
	r, err := httpauth.Get(ctx, c, httpauth.BaseURL(t, 80)+pathQuery)
	if err != nil {
		return nil, err
	}
	if err := check(r); err != nil {
		return nil, err
	}
	return parseKV(r.Body), nil
}

func parseKV(b []byte) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), httpauth.MaxBody)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimRight(sc.Text(), "\r"), "=")
		if ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

// indexed splits "table.X[3].Rest" into 3 and "Rest" for prefix "table.X[".
func indexed(key, prefix string) (int, string, bool) {
	rest, ok := strings.CutPrefix(key, prefix)
	if !ok {
		return 0, "", false
	}
	num, field, ok := strings.Cut(rest, "].")
	if !ok {
		return 0, "", false
	}
	i, err := strconv.Atoi(num)
	if err != nil || i < 0 {
		return 0, "", false
	}
	return i, field, true
}

// check maps a CGI response to the driver errors. Dahua answers errors with a
// text body starting with "Error", sometimes with HTTP 200.
func check(r *httpauth.Response) error {
	body := strings.ToLower(string(r.Body))
	locked := strings.Contains(body, "lock")
	switch {
	case r.Status == http.StatusUnauthorized:
		if locked {
			return drivers.ErrLocked
		}
		return drivers.ErrAuth
	case r.Status == http.StatusForbidden:
		if locked {
			return drivers.ErrLocked
		}
		return fmt.Errorf("%w: user lacks permission", drivers.ErrAuth)
	case r.Status == http.StatusBadRequest, r.Status == http.StatusNotFound, r.Status == http.StatusNotImplemented:
		return drivers.ErrUnsupported
	case r.Status >= 300 && r.Status < 400:
		// The device sends everybody on from its HTTP port, mostly to HTTPS
		// ("Enable Redirect"), before it looks at the login. The client has
		// tried HTTPS by now: CGI is as good as off, while RTSP still answers.
		return fmt.Errorf("%w: its HTTP port redirects", drivers.ErrUnsupported)
	case r.Status >= 200 && r.Status < 300:
		// "<": the page of a web server that is not the device's CGI.
		if b := strings.TrimSpace(body); strings.HasPrefix(b, "error") || strings.HasPrefix(b, "<") {
			return drivers.ErrUnsupported
		}
		return nil
	}
	return fmt.Errorf("dahua: unexpected HTTP status %d", r.Status)
}

func codec(s string) string {
	s = strings.ToUpper(s)
	switch {
	case strings.Contains(s, "265") || strings.Contains(s, "HEVC"):
		return "h265"
	case strings.Contains(s, "264"):
		return "h264"
	}
	return ""
}
