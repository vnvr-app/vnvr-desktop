import { describe, expect, it } from 'vitest';
import { axis, bars, change, crossed, rangeOf, sumClasses } from './counting.ts';

describe('counting', () => {
  const now = new Date(2026, 11, 20, 15, 30);

  it('ranges in the viewer zone, compared with the period before', () => {
    const t = rangeOf('today', now);
    expect(t.from).toEqual(new Date(2026, 11, 20));
    expect(t.to).toEqual(now);
    expect(t.bucket).toBe('hour');
    expect(t.prevFrom).toEqual(new Date(2026, 11, 19));
    expect(t.prevTo.getTime()).toBe(now.getTime() - 24 * 3600e3);
    const y = rangeOf('yesterday', now);
    expect([y.from, y.to]).toEqual([new Date(2026, 11, 19), new Date(2026, 11, 20)]);
    const w = rangeOf('7d', now);
    expect(w.from).toEqual(new Date(2026, 11, 14));
    expect(w.bucket).toBe('day');
    expect(w.prevFrom).toEqual(new Date(2026, 11, 7));
    expect(w.prevTo).toEqual(w.from);
  });

  it('adds up classes and the change', () => {
    const totals = { truck: { in: 1, out: 2, pass: 3 }, bus: { in: 4, out: 0, pass: 1 }, car: { in: 9, out: 9, pass: 9 } };
    expect(sumClasses(totals, ['truck', 'bus'])).toEqual({ in: 5, out: 2, pass: 4 });
    expect(crossed(sumClasses(totals, ['truck', 'bus']))).toBe(7);
    expect(sumClasses(undefined, ['car'])).toEqual({ in: 0, out: 0, pass: 0 });
    expect(change(120, 100)).toBe(20);
    expect(change(5, 0)).toBeNull();
  });

  it('fills empty hours and picks the classes', () => {
    const r = rangeOf('today', new Date(2026, 11, 20, 3, 10));
    const h1 = new Date(2026, 11, 20, 1).toISOString();
    const res = {
      series: [
        { t: h1, class: 'car', in: 2, out: 1, pass: 0 },
        { t: h1, class: 'person', in: 5, out: 5, pass: 0 },
        { t: h1, class: 'truck', in: 1, out: 0, pass: 0 },
      ],
      totals: {},
    };
    const b = bars(res, ['car', 'truck'], r);
    expect(b).toHaveLength(4); // 00, 01, 02, 03 (until 03:10)
    expect(b.map((x) => x.in)).toEqual([0, 3, 0, 0]);
    expect(b[1].out).toBe(1);
  });

  it('rounds the axis', () => {
    expect(axis(0).top).toBe(4);
    expect(axis(37)).toEqual({ top: 40, ticks: [10, 20, 30, 40] });
    expect(axis(130).top).toBe(200);
  });
});
