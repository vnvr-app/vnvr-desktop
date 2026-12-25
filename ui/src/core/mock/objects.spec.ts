import { describe, expect, it } from 'vitest';
import { ErrorCode } from '../types.ts';
import { MockObjects, swatch } from './objects.ts';

const day = Date.parse('2026-12-20T00:00:00+07:00');

function make() {
  const s = new MockObjects({ channelOk: (id, ch) => id === 'dev1' && ch <= 2 });
  s.now = () => day + 24 * 3600e3;
  return s;
}

describe('mock ai.objects.list', () => {
  const q = {
    channels: [{ deviceId: 'dev1', channel: 1 }, { deviceId: 'dev1', channel: 2 }],
    from: new Date(day).toISOString(),
    to: new Date(day + 24 * 3600e3).toISOString(),
  };

  it('lists newest first, page by page, without repeats', () => {
    const s = make();
    const seen = new Set<number>();
    let cursor: string | undefined;
    let last = Infinity;
    for (let n = 0; n < 4; n++) {
      const p = s.list({ ...q, limit: 20, cursor });
      expect(p.objects.length).toBe(20);
      for (const o of p.objects) {
        expect(seen.has(o.id)).toBe(false);
        seen.add(o.id);
        expect(Date.parse(o.first)).toBeLessThanOrEqual(last);
        last = Date.parse(o.first);
      }
      cursor = p.next;
      expect(cursor).toBeTruthy();
    }
    expect(s.list(q)).toEqual(make().list(q));
  });

  it('filters by colour, lower clothes, class and confidence', () => {
    const s = make();
    const red = s.list({ ...q, colors: ['red'], classes: ['car'], limit: 100 }).objects;
    expect(red.length).toBeGreaterThan(0);
    expect(red.every((o) => o.color === 'red' && o.class === 'car' && o.thumb)).toBe(true);
    const outfit = s.list({ ...q, colors: ['white'], colors2: ['black'], limit: 100 }).objects;
    expect(outfit.length).toBeGreaterThan(0);
    expect(outfit.every((o) => o.kind === 'person' && o.color === 'white' && o.color2 === 'black')).toBe(true);
    const high = s.list({ ...q, confidence: 'high', classes: ['motorcycle'], limit: 100 }).objects;
    expect(high).toHaveLength(0); // a motorbike's colour is never sure
  });

  it('gives unknown at night on infrared cameras, never a guess', () => {
    const night = make().list({ ...q, from: new Date(day + 1 * 3600e3).toISOString(), to: new Date(day + 4 * 3600e3).toISOString(), limit: 100 }).objects;
    const ir = night.filter((o) => o.color === 'unknown');
    for (const o of ir) expect(o.confidence).toBe('low');
    const day2 = make().list({ ...q, from: new Date(day + 9 * 3600e3).toISOString(), to: new Date(day + 11 * 3600e3).toISOString(), limit: 100 }).objects;
    expect(day2.some((o) => o.color === 'unknown')).toBe(false);
  });

  it('refuses bad queries and unknown cameras', () => {
    const s = make();
    const code = (f: () => unknown) => {
      try {
        f();
      } catch (e) {
        return (e as { code: number }).code;
      }
      return 0;
    };
    expect(code(() => s.list({ ...q, colors: ['silver' as never] }))).toBe(ErrorCode.Invalid);
    expect(code(() => s.list({ ...q, limit: 500 }))).toBe(ErrorCode.Invalid);
    expect(code(() => s.list({ ...q, from: new Date(day - 40 * 24 * 3600e3).toISOString() }))).toBe(ErrorCode.Invalid);
    expect(code(() => s.list({ ...q, channels: [{ deviceId: 'x', channel: 1 }] }))).toBe(ErrorCode.NotFound);
  });

  it('paints a two-colour GIF thumb', () => {
    const b = atob(swatch('white', 'black'));
    expect(b.slice(0, 6)).toBe('GIF89a');
    expect([...b.slice(13, 19)].map((c) => c.charCodeAt(0))).toEqual([236, 236, 236, 30, 30, 32]);
  });
});
