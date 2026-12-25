import { describe, expect, it } from 'vitest';
import { ErrorCode } from '../types.ts';
import { MockStats } from './stats.ts';

const day = Date.parse('2026-12-20T00:00:00+07:00');

function make() {
  const s = new MockStats({ channelOk: (id, ch) => id === 'dev1' && ch === 1 });
  s.now = () => day + 24 * 3600e3;
  return s;
}

describe('mock ai.stats', () => {
  const q = { channels: [{ deviceId: 'dev1', channel: 1 }], from: new Date(day).toISOString(), to: new Date(day + 24 * 3600e3).toISOString(), utcOffsetMin: 420 };

  it('counts by hour with a rush in the afternoon', () => {
    const r = make().stats(q);
    const hours = (cls: string) => r.series.filter((p) => p.class === cls);
    expect(hours('motorbike')).toHaveLength(24);
    const at = (h: number) => hours('motorbike').find((p) => new Date(p.t).getTime() === day + h * 3600e3)!;
    const n = (h: number) => at(h).in + at(h).out + at(h).pass;
    expect(n(17)).toBeGreaterThan(n(3) * 5);
    expect(r.totals.motorbike.in).toBeGreaterThan(0);
  });

  it('adds hours into the viewer’s days', () => {
    const r = make().stats({ ...q, bucket: 'day' });
    expect(new Set(r.series.map((p) => p.t))).toEqual(new Set([new Date(day).toISOString()]));
    const byHour = make().stats(q);
    expect(r.totals).toEqual(byHour.totals);
  });

  it('is the same every time and keeps only the classes asked for', () => {
    expect(make().stats(q)).toEqual(make().stats(q));
    const r = make().stats({ ...q, classes: ['motorcycle'] });
    expect(Object.keys(r.totals)).toEqual(['motorbike']);
  });

  it('refuses bad queries and unknown cameras', () => {
    const s = make();
    expect(() => s.stats({ ...q, channels: [] })).toThrow(expect.objectContaining({ code: ErrorCode.Invalid }));
    expect(() => s.stats({ ...q, to: q.from })).toThrow(expect.objectContaining({ code: ErrorCode.Invalid }));
    expect(() => s.stats({ ...q, channels: [{ deviceId: 'x', channel: 1 }] })).toThrow(expect.objectContaining({ code: ErrorCode.NotFound }));
  });
});
