package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/talk"
)

// talkIdle ends a talk that receives no sound, so a lost UI connection never
// leaves a device's speaker taken.
const talkIdle = 5 * time.Second

type talkSession struct {
	id      string
	device  string
	channel int
	owner   uint64 // rpc session
	s       *talk.Session
	timer   *time.Timer
}

// talks holds the open talks, one per device: a device has one speaker path.
type talks struct {
	mu     sync.Mutex
	byID   map[string]*talkSession
	opened map[string]bool // devices with a talk open or opening
}

func (a *App) talkOpen(ctx context.Context, s *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.PTZChannelParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	d, drv, t, err := a.loadDevice(ctx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	if _, err := findChannel(d, p.Channel); err != nil {
		return nil, err
	}
	src, err := drv.LiveSource(t, p.Channel, model.StreamMain)
	if err != nil {
		return nil, mapErr(err)
	}
	second, _ := drv.LiveSource(t, p.Channel, model.StreamSub)

	a.talk.mu.Lock()
	if a.talk.opened[d.ID] {
		a.talk.mu.Unlock()
		return nil, errTalkBusy
	}
	if a.talk.opened == nil {
		a.talk.opened, a.talk.byID = map[string]bool{}, map[string]*talkSession{}
	}
	a.talk.opened[d.ID] = true
	a.talk.mu.Unlock()

	octx, cancel := context.WithTimeout(ctx, a.probeTimeout(d))
	defer cancel()
	ses, err := talk.Open(octx, talk.SourceFor(d.Info.Vendor, len(d.Channels), p.Channel, t, src, second))
	if err != nil {
		a.talk.mu.Lock()
		delete(a.talk.opened, d.ID)
		a.talk.mu.Unlock()
		a.log.Info("talk not opened", "device", d.ID, "err", rpc.Redact(err.Error()))
		if errors.Is(err, talk.ErrUnsupported) {
			return nil, errUnsupported
		}
		return nil, errTalkFailed
	}
	var rnd [6]byte
	_, _ = rand.Read(rnd[:])
	tk := &talkSession{id: "t" + hex.EncodeToString(rnd[:]), device: d.ID, channel: p.Channel, owner: s.ID, s: ses}
	a.talk.mu.Lock()
	a.talk.byID[tk.id] = tk
	tk.timer = time.AfterFunc(talkIdle, func() { a.endTalk(tk.id) })
	a.talk.mu.Unlock()
	s.OnClose(func() { a.endTalk(tk.id) })
	// The device may hang up on its own.
	go func() {
		<-ses.Done()
		a.endTalk(tk.id)
	}()
	return rpc.TalkOpenResult{TalkID: tk.id, SampleRate: talk.SampleRate, Path: ses.Path}, nil
}

func (a *App) talkData(_ context.Context, s *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.TalkDataParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	a.talk.mu.Lock()
	tk := a.talk.byID[p.TalkID]
	if tk == nil || tk.owner != s.ID {
		a.talk.mu.Unlock()
		return nil, errTalkClosed
	}
	tk.timer.Reset(talkIdle)
	a.talk.mu.Unlock()
	if err := tk.s.Write(p.Data); err != nil {
		a.endTalk(tk.id)
		return nil, errTalkClosed
	}
	return struct{}{}, nil
}

func (a *App) talkClose(_ context.Context, s *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.TalkCloseParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	a.talk.mu.Lock()
	tk := a.talk.byID[p.TalkID]
	a.talk.mu.Unlock()
	if tk != nil && tk.owner == s.ID {
		a.endTalk(tk.id)
	}
	return struct{}{}, nil
}

func (a *App) endTalk(id string) {
	a.talk.mu.Lock()
	tk := a.talk.byID[id]
	if tk != nil {
		delete(a.talk.byID, id)
		delete(a.talk.opened, tk.device)
		tk.timer.Stop()
	}
	a.talk.mu.Unlock()
	if tk != nil {
		tk.s.Close()
	}
}

// endTalks ends the talks of a device ("" = all).
func (a *App) endTalks(deviceID string) {
	a.talk.mu.Lock()
	var ids []string
	for id, tk := range a.talk.byID {
		if deviceID == "" || tk.device == deviceID {
			ids = append(ids, id)
		}
	}
	a.talk.mu.Unlock()
	for _, id := range ids {
		a.endTalk(id)
	}
}
