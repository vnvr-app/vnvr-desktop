import { describe, expect, it } from 'vitest';
import { build, cellAt, counts, dayNames, fill, normalize, paint, PRESETS, seconds, usesEvents, WEEK } from './schedule.ts';

describe('recording schedule', () => {
  it('normalizes to a full week', () => {
    expect(normalize(undefined)).toBe(fill('c'));
    expect(normalize('ccc')).toBe(fill('c'));
    expect(normalize('x'.repeat(WEEK))).toBe(fill('c'));
    const s = fill('e');
    expect(normalize(s)).toBe(s);
  });

  it('paints a rectangle from any corner', () => {
    const s = paint(fill('-'), { day: 4, hour: 10 }, { day: 2, hour: 8 }, 'e');
    expect(counts(s)).toEqual({ '-': WEEK - 9, c: 0, e: 9 });
    expect(cellAt(s, 2, 8)).toBe('e');
    expect(cellAt(s, 4, 10)).toBe('e');
    expect(cellAt(s, 4, 11)).toBe('-');
    expect(cellAt(s, 5, 10)).toBe('-');
  });

  it('keeps Monday first and Sunday 23:00 last', () => {
    const s = build((d, h) => (d === 6 && h === 23 ? 'e' : d === 0 && h === 0 ? 'c' : '-'));
    expect(s[0]).toBe('c');
    expect(s[WEEK - 1]).toBe('e');
    expect(dayNames('en')[0]).toMatch(/^Mon/);
    expect(dayNames('en')[6]).toMatch(/^Sun/);
  });

  it('offers presets', () => {
    expect(counts(PRESETS.always).c).toBe(WEEK);
    expect(counts(PRESETS.working)).toEqual({ '-': WEEK - 50, c: 50, e: 0 });
    expect(cellAt(PRESETS.working, 0, 8)).toBe('c');
    expect(cellAt(PRESETS.working, 0, 18)).toBe('-');
    expect(cellAt(PRESETS.working, 5, 10)).toBe('-');
    expect(cellAt(PRESETS.offHours, 5, 10)).toBe('c');
    expect(counts(PRESETS.offHours).c).toBe(WEEK - 50);
  });

  it('says when event settings matter', () => {
    expect(usesEvents({ mode: 'events', schedule: fill('c') })).toBe(true);
    expect(usesEvents({ mode: 'schedule', schedule: fill('c') })).toBe(false);
    expect(usesEvents({ mode: 'schedule', schedule: paint(fill('c'), { day: 0, hour: 0 }, { day: 0, hour: 0 }, 'e') })).toBe(true);
    expect(usesEvents({ mode: 'continuous', schedule: fill('e') })).toBe(false);
  });

  it('reads seconds', () => {
    expect(seconds('5', 30)).toBe(5);
    expect(seconds(' 45 ', 30)).toBe(30);
    expect(seconds('-2', 30)).toBe(0);
    expect(seconds('', 30)).toBeNull();
    expect(seconds('abc', 30)).toBeNull();
    expect(seconds(7.6, 120)).toBe(8);
  });
});
