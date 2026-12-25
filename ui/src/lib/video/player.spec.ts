import { describe, expect, it } from 'vitest';
import { PLAYER_WEBRTC_ENABLED, pickPlayer } from './player.ts';
import { catchUp, gapJump, LagFloor, LIVE_CUSHION, supportedCodecs, withToken, hasAudioCodec, playableMime } from './mse.ts';

describe('player selection', () => {
  it('plays every codec over MSE in v0.1', () => {
    expect(PLAYER_WEBRTC_ENABLED).toBe(false);
    expect(pickPlayer({ codec: 'h264' })).toBe('mse');
    expect(pickPlayer({ codec: 'h265' })).toBe('mse');
    expect(pickPlayer({ codec: '' })).toBe('mse');
  });

  it('uses WebRTC for everything but H.265 when the switch is on', () => {
    expect(pickPlayer({ codec: 'h264' }, true)).toBe('webrtc');
    expect(pickPlayer({ codec: '' }, true)).toBe('webrtc');
    expect(pickPlayer({ codec: 'h265' }, true)).toBe('mse');
  });

  it('adds the token to the MSE URL', () => {
    expect(withToken('ws://127.0.0.1:1/api/ws?src=a', 'a b')).toBe('ws://127.0.0.1:1/api/ws?src=a&token=a%20b');
    expect(withToken('ws://127.0.0.1:1/m', 'x')).toBe('ws://127.0.0.1:1/m?token=x');
  });

  it('offers only codecs the browser can play', () => {
    expect(supportedCodecs((m) => m.includes('avc1'))).toBe('avc1.640029,avc1.64002A,avc1.640033');
  });

  it('plays a remote camera over MSE even with WebRTC on', () => {
    expect(pickPlayer({ codec: 'h264', webrtcUrl: '' }, true)).toBe('mse');
    expect(pickPlayer({ codec: 'h264', webrtcUrl: 'http://127.0.0.1:1/w' }, true)).toBe('webrtc');
  });

  it('jumps over holes left by dropped GOPs', () => {
    const r: Array<[number, number]> = [[0, 4], [6.5, 9]];
    expect(gapJump(r, 2)).toBeNull();
    expect(gapJump(r, 3.95)).toBe(6.5);
    expect(gapJump(r, 5)).toBe(6.5);
    expect(gapJump(r, 7)).toBeNull();
    expect(gapJump(r, 9)).toBeNull();
    expect(gapJump([[1, 3]], 0)).toBe(1);
    expect(gapJump([], 0)).toBeNull();
  });

  it('speeds up gently for a lasting delay and jumps only when far behind', () => {
    expect(catchUp(0.5, 1)).toEqual({ jump: false, rate: 1 });
    expect(catchUp(0.8, 1)).toEqual({ jump: false, rate: 1 });
    expect(catchUp(1.2, 1)).toEqual({ jump: false, rate: 1.1 });
    expect(catchUp(0.7, 1.1)).toEqual({ jump: false, rate: 1.1 });
    expect(catchUp(0.55, 1.1)).toEqual({ jump: false, rate: 1 });
    expect(catchUp(3, 1)).toEqual({ jump: true, rate: 1 });
  });

  it('ignores the delay of data that arrives in bursts', () => {
    const floor = new LagFloor();
    let seen = 0;
    // A second of video at once, every second: the lag swings 0.5 to 1.5 s.
    for (let ms = 0; ms < 20_000; ms += 100) {
      const lag = LIVE_CUSHION + 1 - (ms % 1000) / 1000;
      const f = floor.add(lag, ms);
      if (f === null) continue;
      seen++;
      expect(catchUp(f, 1)).toEqual({ jump: false, rate: 1 });
    }
    expect(seen).toBeGreaterThan(100);
  });
});

describe('hasAudioCodec', () => {
  it('finds the audio track in an MSE mime type', () => {
    expect(hasAudioCodec('video/mp4; codecs="avc1.640029,mp4a.40.2"')).toBe(true);
    expect(hasAudioCodec('video/mp4; codecs="hvc1.1.6.L153.B0,flac"')).toBe(true);
    expect(hasAudioCodec('video/mp4; codecs="avc1.640029"')).toBe(false);
  });
});

// WKWebView on macOS: FLAC and Opus only under these spellings.
const webkit = (mime: string) => !/\b(flac|opus)\b/.test(mime);

describe('WebKit codec names', () => {
  it('still offers go2rtc FLAC and Opus', () => {
    const offered = supportedCodecs(webkit).split(',');
    expect(offered).toContain('flac');
    expect(offered).toContain('opus');
  });
  it('spells the returned mime type the way the engine accepts it', () => {
    expect(playableMime('video/mp4; codecs="avc1.640029,flac"', webkit)).toBe('video/mp4; codecs="avc1.640029,fLaC"');
    expect(playableMime('video/mp4; codecs="avc1.640029,flac"', () => true)).toContain('flac');
  });
});
