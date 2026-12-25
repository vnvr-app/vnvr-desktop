// Mock core only: an in-page stand-in for the gateway's MSE WebSocket. It speaks
// the same protocol as the real one ({"type":"mse"} handshake, then binary fMP4),
// so the real MsePlayer runs end to end. The fragmented test video is sent one
// fragment per fragment duration and loops by shifting each fragment's decode time.

import type { MseSocket } from '../../lib/video/mse.ts';

interface Clip {
  mime: string;
  init: ArrayBuffer;
  fragments: { data: Uint8Array; tfdt: number }[];
  /** Length of one loop, in track timescale units. */
  span: number;
  /** Real time between fragments, in ms. */
  stepMs: number;
}

const clips = new Map<string, Promise<Clip>>();

function boxes(d: Uint8Array, start: number, end: number): { type: string; at: number; size: number }[] {
  const out: { type: string; at: number; size: number }[] = [];
  const v = new DataView(d.buffer, d.byteOffset, d.byteLength);
  for (let i = start; i + 8 <= end; ) {
    const size = v.getUint32(i);
    if (size < 8) break;
    out.push({ type: String.fromCharCode(d[i + 4], d[i + 5], d[i + 6], d[i + 7]), at: i, size });
    i += size;
  }
  return out;
}

function child(d: Uint8Array, parent: { at: number; size: number }, type: string, skip = 8) {
  return boxes(d, parent.at + skip, parent.at + parent.size).find((b) => b.type === type);
}

/** Offset of the tfdt box inside a moof, or -1. */
function tfdtAt(d: Uint8Array, moof: { at: number; size: number }): number {
  const traf = child(d, moof, 'traf');
  const tfdt = traf && child(d, traf, 'tfdt');
  return tfdt ? tfdt.at : -1;
}

function readTfdt(d: Uint8Array, at: number): number {
  const v = new DataView(d.buffer, d.byteOffset, d.byteLength);
  return d[at + 8] === 1 ? Number(v.getBigUint64(at + 12)) : v.getUint32(at + 12);
}

function writeTfdt(d: Uint8Array, at: number, value: number): void {
  const v = new DataView(d.buffer, d.byteOffset, d.byteLength);
  if (d[at + 8] === 1) v.setBigUint64(at + 12, BigInt(value));
  else v.setUint32(at + 12, value >>> 0);
}

function findBytes(d: Uint8Array, s: string): number {
  outer: for (let i = 0; i + s.length <= d.length; i++) {
    for (let j = 0; j < s.length; j++) if (d[i + j] !== s.charCodeAt(j)) continue outer;
    return i;
  }
  return -1;
}

/** Track timescale from moov/trak/mdia/mdhd. */
function timescale(d: Uint8Array): number {
  const at = findBytes(d, 'mdhd');
  if (at < 0) return 1000;
  const v = new DataView(d.buffer, d.byteOffset, d.byteLength);
  return d[at + 4] === 1 ? v.getUint32(at + 4 + 20) : v.getUint32(at + 4 + 12);
}

export function parseClip(buf: ArrayBuffer): Clip {
  const d = new Uint8Array(buf);
  const top = boxes(d, 0, d.length);
  const moov = top.find((b) => b.type === 'moov');
  if (!moov) throw new Error('not a fragmented MP4');
  const init = buf.slice(0, moov.at + moov.size);
  const avcc = findBytes(d, 'avcC');
  const hex = (n: number) => n.toString(16).padStart(2, '0').toUpperCase();
  const codec = avcc > 0 ? `avc1.${hex(d[avcc + 5])}${hex(d[avcc + 6])}${hex(d[avcc + 7])}` : 'avc1.640029';
  const fragments: Clip['fragments'] = [];
  for (let i = 0; i < top.length; i++) {
    const b = top[i];
    const next = top[i + 1];
    if (b.type !== 'moof' || next?.type !== 'mdat') continue;
    const data = d.slice(b.at, next.at + next.size);
    fragments.push({ data, tfdt: readTfdt(data, tfdtAt(data, { at: 0, size: b.size })) });
  }
  if (!fragments.length) throw new Error('no fragments');
  const step = fragments.length > 1 ? fragments[1].tfdt - fragments[0].tfdt : timescale(d);
  return {
    mime: `video/mp4; codecs="${codec}"`,
    init,
    fragments,
    span: fragments[fragments.length - 1].tfdt + step,
    stepMs: (step / timescale(d)) * 1000,
  };
}

function loadClip(url: string): Promise<Clip> {
  let clip = clips.get(url);
  if (!clip) {
    clip = fetch(url)
      .then((r) => r.arrayBuffer())
      .then(parseClip);
    clips.set(url, clip);
  }
  return clip;
}

/** The mock's mseUrl is `mock:<video url>`; the player adds `?token=`. */
export class MockMseSocket implements MseSocket {
  binaryType: BinaryType = 'arraybuffer';
  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;
  private timer: ReturnType<typeof setInterval> | undefined;
  private closed = false;
  private readonly videoUrl: string;

  constructor(url: string) {
    this.videoUrl = url.replace(/^mock:/, '').replace(/[?&]token=[^&]*$/, '');
    setTimeout(() => !this.closed && this.onopen?.(new Event('open')), 0);
  }

  send(data: string): void {
    const msg = JSON.parse(data) as { type?: string };
    if (msg.type !== 'mse' || this.closed) return;
    loadClip(this.videoUrl).then(
      (clip) => this.stream(clip),
      () => this.emit({ type: 'error', value: 'The test video could not be loaded.' }),
    );
  }

  private emit(msg: object): void {
    this.deliver(JSON.stringify(msg));
  }

  private emitBinary(data: ArrayBuffer): void {
    this.deliver(data);
  }

  private deliver(data: string | ArrayBuffer): void {
    if (!this.closed) this.onmessage?.(new MessageEvent('message', { data }));
  }

  private stream(clip: Clip): void {
    this.emit({ type: 'mse', value: clip.mime });
    this.emitBinary(clip.init.slice(0));
    // Start at a random fragment so tiles differ; decode times are rebased to 0.
    const first = Math.floor(Math.random() * clip.fragments.length);
    let n = 0;
    const sendNext = () => {
      const index = (first + n) % clip.fragments.length;
      const frag = clip.fragments[index];
      const loops = Math.floor((first + n) / clip.fragments.length);
      const data = frag.data.slice();
      const base = clip.fragments[first].tfdt;
      writeTfdt(data, tfdtAt(data, { at: 0, size: new DataView(data.buffer).getUint32(0) }), frag.tfdt + loops * clip.span - base);
      n++;
      this.emitBinary(data.buffer);
    };
    sendNext();
    this.timer = setInterval(sendNext, clip.stepMs);
  }

  close(): void {
    this.closed = true;
    clearInterval(this.timer);
  }
}
