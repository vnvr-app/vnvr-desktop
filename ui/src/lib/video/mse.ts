// MSE playback (every codec in v0.1): WebSocket to the gateway's mseUrl with
// ?token=, speaking the go2rtc /api/ws protocol: we send {"type":"mse","value":
// "<codecs we can play>"}, it answers {"type":"mse","value":"<mime>"} and then
// streams fMP4 segments as binary frames.

import type { FailHandler, Player } from './player.ts';
import { cure } from './health.ts';
import type { VideoStep } from './diag.ts';
import { HevcFilter } from './hevc.ts';
import { Keyframes } from './keyframes.ts';
import { MediaClock } from './media-clock.ts';

const CODECS = ['avc1.640029', 'avc1.64002A', 'avc1.640033', 'hvc1.1.6.L153.B0', 'mp4a.40.2', 'mp4a.40.5', 'flac', 'opus'];
/** Keep this much media behind the playhead. */
const KEEP_SECONDS = 10;

// Catching up, smoothness first. Frames reach a webview unevenly, so the
// picture runs a little behind the newest data on purpose, and only the delay
// that was there all of the last few seconds counts: a burst or a short gap
// changes nothing. Jumping skips footage, so it is the last resort.
/** How far behind the newest data the picture is meant to run. */
export const LIVE_CUSHION = 0.5;
/** Never closer than this for so long: play a little faster. */
const SPEEDUP_LAG = 0.9;
/** Never closer than this: jump. */
const JUMP_LAG = 2.5;
/** Too little to see the clock in the picture hurry. */
const CATCH_UP_RATE = 1.1;
/** How long a delay must last before it counts. */
const LAG_WINDOW_MS = 3000;

/** What to do when the picture never came closer than lag seconds to the newest data. */
export function catchUp(lag: number, rate: number): { jump: boolean; rate: number } {
  if (lag > JUMP_LAG) return { jump: true, rate: 1 };
  const fast = lag > SPEEDUP_LAG || (rate > 1 && lag > LIVE_CUSHION + 0.1);
  return { jump: false, rate: fast ? CATCH_UP_RATE : 1 };
}

/** The smallest lag of the last few seconds; null until that long was seen. */
export class LagFloor {
  private samples: Array<[number, number]> = [];
  private since = -1;

  add(lag: number, now: number): number | null {
    if (this.since < 0) this.since = now;
    while (this.samples.length && this.samples[this.samples.length - 1][1] >= lag) this.samples.pop();
    this.samples.push([now, lag]);
    while (this.samples[0][0] < now - LAG_WINDOW_MS) this.samples.shift();
    return now - this.since >= LAG_WINDOW_MS ? this.samples[0][1] : null;
  }

  reset(): void {
    this.samples = [];
    this.since = -1;
  }
}

type MediaSourceCtor = typeof MediaSource;

function mediaSourceCtor(): MediaSourceCtor | null {
  const w = globalThis as unknown as { ManagedMediaSource?: MediaSourceCtor; MediaSource?: MediaSourceCtor };
  return w.ManagedMediaSource ?? w.MediaSource ?? null;
}

/** The part of WebSocket the player uses, so the mock core can stand in for the gateway. */
export interface MseSocket {
  binaryType: BinaryType;
  onopen: ((ev: Event) => void) | null;
  onmessage: ((ev: MessageEvent) => void) | null;
  onerror: ((ev: Event) => void) | null;
  onclose: ((ev: CloseEvent) => void) | null;
  send(data: string): void;
  close(): void;
}

type SocketFactory = (url: string) => MseSocket;
let socketFactory: SocketFactory = (url) => new WebSocket(url);

/** Mock core only: serve MSE from an in-page socket instead of the gateway. */
export function setMseSocketFactory(factory: SocketFactory): void {
  socketFactory = factory;
}

// [VERIFIED-GOLDEN: vnvr-vm-mse-ws | 2026-12-31 | DO NOT MODIFY UNLESS TARGETED]
/** Resolves relative WebSocket paths against window.location for legacy/TV WebViews. */
export function resolveSocketUrl(url: string, loc?: Pick<Location, 'protocol' | 'host'>): string {
  if (!url.startsWith('/')) return url;
  const target = loc ?? (globalThis as { location?: Pick<Location, 'protocol' | 'host'> }).location;
  if (!target?.host) return url;
  const scheme = target.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${scheme}//${target.host}${url}`;
}

/** The gateway's WebSocket, or the mock's. */
export function openSocket(url: string): MseSocket {
  return socketFactory(resolveSocketUrl(url));
}
// [/VERIFIED-GOLDEN]

/**
 * go2rtc names FLAC and Opus in lower case; WebKit only knows them as fLaC and
 * Opus. Without the translation a Mac is never offered the sound of a G.711
 * camera, which go2rtc can only send as FLAC.
 */
const WEBKIT_NAMES: Record<string, string> = { flac: 'fLaC', opus: 'Opus' };

export function supportedCodecs(isTypeSupported: (mime: string) => boolean): string {
  const can = (c: string) => isTypeSupported(`video/mp4; codecs="${c}"`);
  return CODECS.filter((c) => can(c) || (c in WEBKIT_NAMES && can(WEBKIT_NAMES[c]))).join(',');
}

/** go2rtc's mime type, spelled the way this engine accepts it. */
export function playableMime(mime: string, isTypeSupported: (mime: string) => boolean): string {
  if (isTypeSupported(mime)) return mime;
  return mime.replace(/\b(flac|opus)\b/g, (c) => WEBKIT_NAMES[c]);
}

/** Whether an MSE mime type lists an audio codec. */
export function hasAudioCodec(mime: string): boolean {
  return /mp4a|flac|opus/i.test(mime);
}

/**
 * go2rtc leaves out video it cannot send with the codecs offered, without an
 * error, and sends the sound alone: the picture would never come.
 */
export function hasVideoCodec(mime: string): boolean {
  return /avc[13]|hvc1|hev1|av01|vp0?[89]|mp4v/i.test(mime);
}
/** The gateway hung up: the network or the camera, not the decoder. */
export const CLOSED = 'The video stream was closed.';
/** The webview refused the format the gateway chose. */
export const UNSUPPORTED = 'codec not supported';
export const NO_VIDEO = 'The camera sent no video this computer can play.';

/** Adds the token to the WebSocket URL, keeping any query already there. */
export function withToken(url: string, token: string): string {
  return `${url}${url.includes('?') ? '&' : '?'}token=${encodeURIComponent(token)}`;
}

/**
 * Where to jump when playback sits in a hole between buffered ranges, which
 * happens when a remote Hub drops whole GOPs on a slow link: the start of the
 * next range if t is past the end of its range (or before the first one).
 */
export function gapJump(ranges: Array<[number, number]>, t: number, slack = 0.1): number | null {
  for (let i = 0; i < ranges.length; i++) {
    const [start, end] = ranges[i];
    if (t < start - slack) return start;
    if (t <= end - slack) return null;
    if (i + 1 < ranges.length && t >= end - slack && t < ranges[i + 1][0]) return ranges[i + 1][0];
  }
  return null;
}

function rangesOf(b: TimeRanges): Array<[number, number]> {
  const out: Array<[number, number]> = [];
  for (let i = 0; i < b.length; i++) out.push([b.start(i), b.end(i)]);
  return out;
}

/** From drawing a box to seeing it, seconds (measured on screenshots). */
const PAINT_S = 0.015;

export class MsePlayer implements Player {
  private ws: MseSocket | null = null;
  private ms: MediaSource | null = null;
  private sb: SourceBuffer | null = null;
  private objectUrl = '';
  private queue: ArrayBuffer[] = [];
  private stopped = false;
  private bytes = 0;
  private audio = false;
  private readonly floor = new LagFloor();
  private readonly keys = new Keyframes();
  private readonly hevc = new HevcFilter();
  private readonly clock = new MediaClock();
  onglued?: () => void;
  /** Milliseconds a converted picture came after the camera's. */
  private behind = 0;
  private joined = false;
  /** The gateway's WebSocket opened. */
  private linked = false;
  /** The format the gateway chose; without a video codec only sound plays. */
  private mime = '';
  /** Why the core ended the video, in its words. */
  private ended = '';
  /** Up to where media was removed. Removing may free nothing, so never twice. */
  private cutAt = 0;
  /** Times in a row the next data did not fit. */
  private full = 0;
  private watch: ReturnType<typeof setInterval> | undefined;
  private lastTime = 0;
  private stillMs = 0;
  private checkedAt = 0;
  private dataAt = 0;
  private readonly live: boolean;
  private readonly onvisible = () => {
    if (!document.hidden) this.resume();
  };
  private readonly url: string;
  private readonly token: string;
  private readonly video: HTMLVideoElement;
  private readonly onfail: FailHandler;

  constructor(url: string, token: string, video: HTMLVideoElement, onfail: FailHandler, live = true) {
    this.live = live;
    this.url = url;
    this.token = token;
    this.video = video;
    this.onfail = onfail;
  }

  async start(): Promise<void> {
    const MS = mediaSourceCtor();
    if (!MS) throw new Error('MSE is not available');
    const ms = new MS();
    this.ms = ms;
    this.objectUrl = URL.createObjectURL(ms);
    this.video.disableRemotePlayback = true;
    this.video.src = this.objectUrl;
    await new Promise<void>((resolve) => ms.addEventListener('sourceopen', () => resolve(), { once: true }));
    if (this.stopped) return;

    const ws = openSocket(withToken(this.url, this.token));
    ws.binaryType = 'arraybuffer';
    this.ws = ws;

    await new Promise<void>((resolve, reject) => {
      ws.onopen = () => {
        this.linked = true;
        ws.send(JSON.stringify({ type: 'mse', value: supportedCodecs((m) => MS.isTypeSupported(m)) }));
      };
      ws.onmessage = (ev) => {
        if (typeof ev.data === 'string') {
          const msg = JSON.parse(ev.data) as { type: string; value: string };
          if (msg.type === 'mse') {
            this.audio = hasAudioCodec(msg.value);
            this.mime = msg.value;
            if (!hasVideoCodec(msg.value)) {
              reject(new Error(NO_VIDEO));
              this.onfail(NO_VIDEO);
              return;
            }
            try {
              this.sb = ms.addSourceBuffer(playableMime(msg.value, (t) => MS.isTypeSupported(t)));
              this.sb.mode = 'segments';
              this.sb.addEventListener('updateend', () => this.pump());
              resolve();
            } catch {
              reject(new Error(UNSUPPORTED));
            }
          } else if (msg.type === 'behind') {
            this.behind = Number(msg.value) || 0;
          } else if (msg.type === 'ended') {
            this.ended = msg.value;
          } else if (msg.type === 'error') {
            reject(new Error(msg.value));
            this.onfail(msg.value);
          }
          return;
        }
        const came = Date.now();
        this.bytes += (ev.data as ArrayBuffer).byteLength;
        const data = this.hevc.pass(ev.data as ArrayBuffer);
        // Waiting for a keyframe is the camera's silence, not the player's fault.
        if (!this.hevc.waiting) this.dataAt = performance.now();
        if (!data) return;
        this.keys.read(data);
        if (this.onglued && this.keys.units) {
          const tell = this.onglued;
          this.onglued = undefined;
          if (this.keys.units.includes('+') && !this.isHevc()) return tell();
        }
        if (this.keys.newest >= 0) this.clock.add(this.keys.newest, came);
        this.queue.push(data);
        this.pump();
      };
      ws.onerror = () => reject(new Error('websocket error'));
      ws.onclose = () => {
        reject(new Error('websocket closed'));
        if (!this.stopped) this.onfail(CLOSED);
      };
    });
    this.play();
    if (this.stopped) return;
    this.checkedAt = this.dataAt = performance.now();
    this.watch = setInterval(() => this.check(), 1000);
    document.addEventListener('visibilitychange', this.onvisible);
  }

  /** Plays; a system that refuses sound without a click gets the picture muted. */
  private play(): void {
    const v = this.video;
    void v.play().catch(() => {
      if (v.muted) return;
      v.muted = true;
      void v.play().catch(() => undefined);
    });
  }

  /** Once a second: brings back a picture that stands still (health.ts). */
  private check(): void {
    const v = this.video;
    const now = performance.now();
    // A page the system held up saw nothing: only time it was awake counts.
    const passed = Math.min(now - this.checkedAt, 2000);
    this.checkedAt = now;
    // A hidden window shows nothing: standing still there is not a fault.
    if (this.stopped || document.hidden || v.currentTime !== this.lastTime) {
      this.lastTime = v.currentTime;
      this.stillMs = 0;
      if (this.stopped || document.hidden) return;
    } else this.stillMs += passed;
    // The decoder gave up: the buffer is gone and nothing brings it back.
    if (v.error || this.ms?.readyState !== 'open') {
      clearInterval(this.watch);
      this.onfail('The video stream could not be decoded.');
      return;
    }
    const b = this.sb?.buffered;
    const buffered = b?.length ? { start: b.start(b.length - 1), end: b.end(b.length - 1) } : null;
    const what = cure({ live: this.live, paused: v.paused, time: v.currentTime, buffered, stillMs: this.stillMs, idleMs: now - this.dataAt });
    if (what === 'reopen') {
      clearInterval(this.watch);
      this.onfail('The picture stopped.');
    } else if (what === 'seek' && buffered) {
      v.currentTime = Math.max(buffered.start, buffered.end - LIVE_CUSHION);
      this.play();
    } else if (what === 'play') this.play();
  }

  shownAt(): number | null {
    // Not the time of the last picture shown (requestVideoFrameCallback): what
    // the page draws comes on screen with the next one.
    const at = this.clock.at(this.video.currentTime + PAINT_S);
    return at === null ? null : at - this.behind;
  }

  lag(): number {
    // After a decoding error the buffer is gone, and asking for it throws.
    if (this.ms?.readyState !== 'open') return 0;
    const b = this.sb?.buffered;
    return b?.length ? Math.max(0, b.end(b.length - 1) - this.video.currentTime) : 0;
  }

  /** The window is seen again: go to now at once instead of waiting to catch up. */
  private resume(): void {
    const v = this.video;
    const b = this.sb?.buffered;
    this.stillMs = 0;
    this.floor.reset();
    if (b?.length && this.live && b.end(b.length - 1) - v.currentTime > SPEEDUP_LAG) {
      v.currentTime = Math.max(b.start(b.length - 1), b.end(b.length - 1) - LIVE_CUSHION);
    }
    this.pump();
    this.play();
  }

  private pump(): void {
    const sb = this.sb;
    // After a decoding error the source is closed: check() reports it.
    if (!sb || sb.updating || this.stopped || this.ms?.readyState !== 'open') return;
    const v = this.video;
    if (sb.buffered.length) {
      const end = sb.buffered.end(sb.buffered.length - 1);
      const start = sb.buffered.start(0);
      // What waited before the picture started is not worth playing through.
      const join = !this.joined && end - start > 2 * LIVE_CUSHION;
      if (join) this.joined = true;
      const floor = this.floor.add(end - v.currentTime, performance.now());
      const next = floor === null ? { jump: false, rate: 1 } : catchUp(floor, v.playbackRate);
      if (v.playbackRate !== next.rate) v.playbackRate = next.rate;
      if (join || next.jump) {
        v.currentTime = Math.max(start, end - LIVE_CUSHION);
        this.floor.reset();
      } else {
        const jump = gapJump(rangesOf(sb.buffered), v.currentTime);
        if (jump !== null) v.currentTime = jump;
      }
      if (v.currentTime - start > KEEP_SECONDS + 5) {
        const cut = this.cutBefore(v.currentTime - KEEP_SECONDS);
        if (cut > Math.max(start, this.cutAt) + 1) {
          this.cutAt = cut;
          sb.remove(start, cut);
          return;
        }
      }
    }
    const next = this.queue.shift();
    if (!next) return;
    try {
      sb.appendBuffer(next);
      this.full = 0;
    } catch (e) {
      // QuotaExceeded: drop old media and keep going.
      if (e instanceof DOMException && e.name === 'QuotaExceededError' && sb.buffered.length && ++this.full <= 3) {
        this.queue.unshift(next);
        const start = sb.buffered.start(0);
        const cut = this.cutBefore(v.currentTime);
        // One group of pictures fills the whole buffer: start over from the next.
        sb.remove(start, cut > start ? cut : Math.max(start + 1, v.currentTime - 2));
      } else {
        this.onfail('The video stream could not be decoded.');
      }
    }
  }

  /**
   * Where media before `time` may be cut: just before the last keyframe up to
   * there. Removing further takes everything up to the next keyframe, which
   * can be the picture on screen and all that follows (0: nothing to cut).
   */
  private cutBefore(time: number): number {
    const key = this.keys.before(time);
    return key === null ? 0 : Math.max(0, key - 0.001);
  }

  step(): VideoStep {
    if (!this.linked) return 'gateway';
    if (!this.sb) return 'format';
    if (this.hevc.waiting) return 'keyframe';
    const v = this.video;
    if (v.getVideoPlaybackQuality?.().totalVideoFrames) return 'screen';
    // The buffer holds pictures and none came out: the decoder.
    let buffered = 0;
    try {
      buffered = this.sb.buffered.length;
    } catch {
      return 'decode';
    }
    return buffered ? 'decode' : 'data';
  }

  detail(): string {
    const v = this.video;
    let buffer = 'none';
    try {
      const b = this.sb?.buffered;
      if (b?.length) buffer = `${b.start(0).toFixed(1)}-${b.end(b.length - 1).toFixed(1)}/${b.length}`;
    } catch {
      buffer = 'closed';
    }
    const idle = this.dataAt ? `data ${((performance.now() - this.dataAt) / 1000).toFixed(1)} s ago` : 'no data yet';
    return `${this.mime || 'no format yet'}, ${idle}, keyframe gap ${this.keys.gap.toFixed(1)} s, first picture ${this.keys.units || 'none'}, at ${v.currentTime.toFixed(1)}, skipped ${this.hevc.skipped}, buffer ${buffer}, error ${v.error ? `${v.error.code} ${v.error.message}`.trim() : 0}${this.ended ? `, core: ${this.ended}` : ''}`;
  }

  isHevc(): boolean {
    return /hvc1|hev1/i.test(this.mime);
  }

  hasAudio(): boolean {
    return this.audio;
  }

  bytesReceived(): number {
    return this.bytes;
  }

  stop(): void {
    this.stopped = true;
    clearInterval(this.watch);
    if (typeof document !== 'undefined') document.removeEventListener('visibilitychange', this.onvisible);
    if (this.ws) {
      this.ws.onclose = null;
      this.ws.onmessage = null;
      this.ws.close();
      this.ws = null;
    }
    this.queue = [];
    this.sb = null;
    if (this.ms?.readyState === 'open') {
      try {
        this.ms.endOfStream();
      } catch {
        // ignore
      }
    }
    this.ms = null;
    this.video.removeAttribute('src');
    this.video.load();
    if (this.objectUrl) URL.revokeObjectURL(this.objectUrl);
  }
}
