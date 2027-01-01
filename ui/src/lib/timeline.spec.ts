import { describe, expect, it } from 'vitest';
import { addDays, clampView, dayStart, seekTarget, spans, ticks, zoomView, DAY_MS, MIN_VIEW_MS, afterStop } from './timeline.ts';

const day = dayStart('2026-12-17');
const iso = (h: number) => new Date(day + h * 3600e3).toISOString();
const recs = [
  { start: iso(0), end: iso(3), event: false },
  { start: iso(4), end: iso(10), event: false },
  { start: iso(8), end: iso(8.1), event: true },
];

describe('timeline', () => {
  it('maps recordings to fractions of the day', () => {
    const s = spans(recs, day);
    expect(s[0]).toEqual({ left: 0, width: 3 / 24, event: false });
    expect(s[1].left).toBeCloseTo(4 / 24);
    expect(s[2].event).toBe(true);
  });
  it('clips recordings that cross midnight', () => {
    const s = spans([{ start: new Date(day - 3600e3).toISOString(), end: iso(1), event: false }], day);
    expect(s[0]).toEqual({ left: 0, width: 1 / 24, event: false });
  });
  it('seeks inside a recording, to the next one in a gap, or nowhere after the end', () => {
    expect(seekTarget(recs, day + 3600e3)).toBe(day + 3600e3);
    expect(seekTarget(recs, day + 3.5 * 3600e3)).toBe(day + 4 * 3600e3);
    expect(seekTarget(recs, day + 11 * 3600e3)).toBeNull();
  });
  it('steps days', () => {
    expect(addDays('2026-12-31', 1)).toBe('2027-01-01');
    expect(dayStart(addDays('2026-12-17', 1)) - day).toBe(DAY_MS);
  });
  it('zooms around the pointer and stays inside the day', () => {
    const v = zoomView({ start: day, len: DAY_MS }, 0.25, 0.5, day);
    expect(v.len).toBe(6 * 3600e3);
    expect(v.start).toBe(day + 9 * 3600e3);
    expect(zoomView(v, 0.0001, 0, day).len).toBe(MIN_VIEW_MS);
    expect(clampView({ start: day - 3600e3, len: 3600e3 }, day).start).toBe(day);
    expect(clampView({ start: day + DAY_MS, len: 3600e3 }, day).start).toBe(day + 23 * 3600e3);
  });
  it('places ticks on round local times', () => {
    const tk = ticks({ start: day + 9 * 3600e3 + 7 * 60e3, len: 3600e3 });
    expect(tk.length).toBeGreaterThanOrEqual(4);
    for (const t of tk) expect(new Date(t).getMinutes() % 5).toBe(0);
    expect(ticks({ start: day, len: DAY_MS })).toHaveLength(13);
  });
  it('maps recordings into a zoomed window', () => {
    const s = spans(recs, day + 2 * 3600e3, 4 * 3600e3);
    expect(s[0]).toEqual({ left: 0, width: 0.25, event: false });
    expect(s[1].left).toBeCloseTo(0.5);
  });
});

describe('afterStop', () => {
  const min = 60_000;
  const rec = (a: number, b: number) => ({ start: new Date(a * min).toISOString(), end: new Date(b * min).toISOString(), event: false });
  const recs = [rec(0, 5), rec(5, 10), rec(20, 25)];
  it('goes on after a gap, from the start of the next recording', () => {
    expect(afterStop(recs, 2 * min, 10 * min)).toBe(20 * min);
    expect(afterStop(recs, 2 * min, 10 * min - 4000)).toBe(20 * min);
  });
  it('goes back to where it broke off inside a recording', () => {
    expect(afterStop(recs, 2 * min, 7 * min)).toBe(7 * min);
    expect(afterStop(recs, 20 * min, 21 * min)).toBe(21 * min);
  });
  it('stops after the last one', () => {
    expect(afterStop(recs, 21 * min, 25 * min)).toBeNull();
    expect(afterStop([], 0, 0)).toBeNull();
  });
});
