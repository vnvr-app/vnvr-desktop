import { describe, expect, it } from 'vitest';
import { Keyframes } from './keyframes.ts';

type Part = number[];
const u32 = (n: number): Part => [(n >>> 24) & 255, (n >>> 16) & 255, (n >>> 8) & 255, n & 255];
const box = (type: string, ...parts: Part[]): Part => {
  const body = parts.flat();
  return [...u32(body.length + 8), ...[...type].map((c) => c.charCodeAt(0)), ...body];
};
const buf = (...parts: Part[]) => new Uint8Array(parts.flat()).buffer;

const trak = (id: number, kind: string, scale: number) =>
  box(
    'trak',
    box('tkhd', u32(0), u32(0), u32(0), u32(id)),
    box('mdia', box('mdhd', u32(0), u32(0), u32(0), u32(scale)), box('hdlr', u32(0), u32(0), [...kind].map((c) => c.charCodeAt(0)))),
  );
const init = buf(box('ftyp', u32(0)), box('moov', trak(1, 'vide', 90_000), trak(2, 'soun', 16_000)));

/** One sample, its flags in tfhd as go2rtc writes them. */
const frag = (track: number, dts: number, key: boolean) =>
  buf(
    box(
      'moof',
      box('traf', box('tfhd', u32(0x20038), u32(track), u32(6000), u32(100), u32(key ? 0x2000000 : 0x1010000)), box('tfdt', u32(0x1000000), u32(0), u32(dts)), box('trun', u32(0x1), u32(1), u32(0))),
    ),
    box('mdat', u32(0)),
  );

describe('Keyframes', () => {
  it('finds the last keyframe before a time and forgets older ones', () => {
    const k = new Keyframes();
    k.read(init);
    for (const s of [0, 1, 25, 26, 50]) k.read(frag(1, s * 90_000, s % 25 === 0));
    expect(k.gap).toBe(25);
    expect(k.before(24)).toBe(0);
    expect(k.before(30)).toBe(25);
    expect(k.before(10)).toBeNull();
    expect(k.before(60)).toBe(50);
  });
  it('ignores sound, whose every sample is a sync sample', () => {
    const k = new Keyframes();
    k.read(init);
    k.read(frag(2, 16_000, true));
    expect(k.before(100)).toBeNull();
  });
  it('knows nothing of a stream it cannot read', () => {
    const k = new Keyframes();
    k.read(new ArrayBuffer(3));
    k.read(frag(1, 0, true));
    expect(k.before(100)).toBeNull();
  });
});
