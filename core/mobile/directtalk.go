package vnvrmobile

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/dahua"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/talk"
)

// talkIdle ends a talk that receives no sound.
const talkIdle = 5 * time.Second

// directTalk is the phone's one open talk (it has one microphone).
type directTalk struct {
	id     string
	device string
	s      *talk.Session
	timer  *time.Timer
}

// talkOpen opens a device's speaker ({deviceId, channel}); PCM then goes in
// with talk.data, one call at a time.
func (d *Direct) talkOpen(raw json.RawMessage) (any, error) {
	var p rpc.PTZChannelParams
	if err := decode(raw, &p); err != nil {
		return nil, err
	}
	dd, err := d.device(p.DeviceID)
	if err != nil {
		return nil, err
	}
	if _, err := findChannel(&dd.dev, p.Channel); err != nil {
		return nil, err
	}
	t, err := d.target(dd)
	if err != nil {
		return nil, directErr(err)
	}
	d.endTalk("", "")
	// A camera behind a recorder that was also added by its own address is
	// spoken to there: many recorders take the sound and drop it.
	if own := d.cameraBehind(dd, t, p.Channel); own != nil {
		s, err := d.talkTo(own)
		if err != nil {
			d.log.Info("talk not opened", "channel", p.Channel, "to", "the camera itself", "err", rpc.Redact(err.Error()))
			return nil, directErr(err)
		}
		return d.talkOpened(p, s)
	}
	live, err := dd.drv.LiveSource(t, p.Channel, model.StreamMain)
	if err != nil {
		return nil, directErr(err)
	}
	second, _ := dd.drv.LiveSource(t, p.Channel, model.StreamSub)
	timeout := probeTimeout
	if dd.dev.Link == model.LinkDahuaP2P {
		timeout = probeTimeoutP2P
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	s, err := talk.Open(ctx, talk.SourceFor(dd.dev.Info.Vendor, len(dd.dev.Channels), p.Channel, t, withRTSPPort(live, t), withRTSPPort(second, t)))
	if err != nil {
		d.log.Info("talk not opened", "channel", p.Channel, "err", rpc.Redact(err.Error()))
		if errors.Is(err, talk.ErrUnsupported) {
			if dd.dev.Info.Vendor == model.VendorDahua && len(dd.dev.Channels) > 1 {
				return nil, ErrTalkOwn
			}
			return nil, ErrUnsupported
		}
		return nil, directErr(err)
	}
	if s.Silent {
		s.Close()
		d.log.Info("talk not opened", "channel", p.Channel, "err", "the recorder takes the sound but does not pass it on", "medias", s.Offers)
		return nil, ErrTalkOwn
	}
	return d.talkOpened(p, s)
}

// methodTalkWhere is the phone's own: after ErrTalkOwn, where the camera is.
const methodTalkWhere = "talk.where"

// talkWhere returns the address the recorder has for a channel's camera, or
// an empty one when it does not say.
func (d *Direct) talkWhere(raw json.RawMessage) (any, error) {
	var p rpc.PTZChannelParams
	if err := decode(raw, &p); err != nil {
		return nil, err
	}
	dd, err := d.device(p.DeviceID)
	if err != nil {
		return nil, err
	}
	t, err := d.target(dd)
	if err != nil {
		return nil, directErr(err)
	}
	return map[string]string{"host": d.cameraHosts(dd, t)[p.Channel].Host}, nil
}

// readCameras asks a recorder for its cameras ahead of the first talk.
func (d *Direct) readCameras(rec *directDevice) {
	if rec.dev.Info.Vendor != model.VendorDahua || len(rec.dev.Channels) < 2 {
		return
	}
	if t, err := d.target(rec); err == nil {
		d.cameraHosts(rec, t)
	}
}

// cameraHosts asks a recorder once where its cameras are.
func (d *Direct) cameraHosts(rec *directDevice, t drivers.Target) map[int]dahua.Behind {
	d.mu.Lock()
	hosts := rec.hosts
	d.mu.Unlock()
	if hosts != nil || rec.dev.Info.Vendor != model.VendorDahua || len(rec.dev.Channels) < 2 {
		return hosts
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	hosts, err := dahua.CameraHosts(ctx, t)
	if err != nil {
		d.log.Info("recorder does not say where its cameras are", "err", rpc.Redact(err.Error()))
		return nil
	}
	for ch, b := range hosts {
		d.log.Info("recorder's camera", "channel", ch, "protocol", b.Protocol, "model", b.Model)
	}
	if len(hosts) == 0 {
		d.log.Info("recorder lists no network cameras")
	}
	d.mu.Lock()
	rec.hosts = hosts
	d.mu.Unlock()
	return hosts
}

func (d *Direct) talkOpened(p rpc.PTZChannelParams, s *talk.Session) (any, error) {
	d.log.Info("talk open", "channel", p.Channel, "path", s.Path, "medias", s.Offers)
	tk := &directTalk{id: "t" + newTrackID(), device: p.DeviceID, s: s}
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		s.Close()
		return nil, errors.New("vnvr: closed")
	}
	tk.timer = time.AfterFunc(talkIdle, func() { d.endTalk("", tk.id) })
	d.talking = tk
	d.mu.Unlock()
	return rpc.TalkOpenResult{TalkID: tk.id, SampleRate: talk.SampleRate, Path: s.Path}, nil
}

// cameraBehind finds the camera of a Dahua recorder's channel among the
// devices added by address: by the address the recorder has for it or, when
// the recorder does not say, by the same name, if only one has it.
func (d *Direct) cameraBehind(rec *directDevice, t drivers.Target, channel int) *directDevice {
	if rec.dev.Info.Vendor != model.VendorDahua || len(rec.dev.Channels) < 2 {
		return nil
	}
	var single []*directDevice
	d.mu.Lock()
	for _, o := range d.devices {
		if o != rec && o.dev.Link == model.LinkDirect && o.dev.Info.Vendor == model.VendorDahua && len(o.dev.Channels) == 1 {
			single = append(single, o)
		}
	}
	d.mu.Unlock()
	if len(single) == 0 {
		return nil
	}
	hosts := d.cameraHosts(rec, t)
	if host := hosts[channel].Host; host != "" {
		for _, o := range single {
			if o.dev.Host == host {
				return o
			}
		}
		return nil
	}
	ch, err := findChannel(&rec.dev, channel)
	if err != nil {
		return nil
	}
	same := func(a string) bool {
		return strings.TrimSpace(a) != "" && strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(ch.Name))
	}
	var found *directDevice
	for _, o := range single {
		if same(o.dev.Name) || same(o.dev.Channels[0].Name) {
			if found != nil {
				return nil
			}
			found = o
		}
	}
	return found
}

// talkTo opens the speaker of a single Dahua camera, its own protocol first.
func (d *Direct) talkTo(cam *directDevice) (*talk.Session, error) {
	t, err := d.target(cam)
	if err != nil {
		return nil, err
	}
	ch := cam.dev.Channels[0].Index
	live, err := cam.drv.LiveSource(t, ch, model.StreamMain)
	if err != nil {
		return nil, err
	}
	src := talk.SourceFor(model.VendorDahua, 1, 1, t, withRTSPPort(live, t), "")
	if src.Dahua != nil {
		src.Dahua.First = true
	}
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	return talk.Open(ctx, src)
}

func (d *Direct) talkData(raw json.RawMessage) (any, error) {
	var p rpc.TalkDataParams
	if err := decode(raw, &p); err != nil {
		return nil, err
	}
	d.mu.Lock()
	tk := d.talking
	if tk == nil || tk.id != p.TalkID {
		d.mu.Unlock()
		return nil, ErrTrackNotFound
	}
	tk.timer.Reset(talkIdle)
	d.mu.Unlock()
	if err := tk.s.Write(p.Data); err != nil {
		d.endTalk("", tk.id)
		return nil, ErrTrackNotFound
	}
	return struct{}{}, nil
}

func (d *Direct) talkClose(raw json.RawMessage) (any, error) {
	var p rpc.TalkCloseParams
	if err := decode(raw, &p); err != nil {
		return nil, err
	}
	d.endTalk("", p.TalkID)
	return struct{}{}, nil
}

// endTalk closes the open talk if it matches device and id ("" matches any).
func (d *Direct) endTalk(device, id string) {
	d.mu.Lock()
	tk := d.talking
	if tk == nil || (device != "" && tk.device != device) || (id != "" && tk.id != id) {
		d.mu.Unlock()
		return
	}
	d.talking = nil
	tk.timer.Stop()
	d.mu.Unlock()
	tk.s.Close()
	d.log.Info("talk ended", "bytes", tk.s.Sent())
}
