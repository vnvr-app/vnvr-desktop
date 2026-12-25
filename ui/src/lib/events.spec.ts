import { describe, expect, it } from 'vitest';
import type { DeviceEvent } from '../core/types.ts';
import { dayRange, durationSec, formatDuration, matches, mergeEvent, type EventFilter } from './events.ts';
import { dayStart } from './timeline.ts';

const at = (date: string, h: number, m = 0) => new Date(dayStart(date) + (h * 60 + m) * 60e3).toISOString();
const ev = (id: number, start: string, extra: Partial<DeviceEvent> = {}): DeviceEvent => ({
  id,
  deviceId: 'd1',
  channel: 1,
  kind: 'motion',
  start,
  ...extra,
});
const all: EventFilter = { deviceId: '', channel: 0, kind: '', date: '2026-12-17' };

describe('events helpers', () => {
  it('a day runs from local midnight to the next', () => {
    const { from, to } = dayRange('2026-12-17');
    expect(from).toBe(dayStart('2026-12-17'));
    expect(to).toBe(dayStart('2026-12-18'));
  });

  it('filters by device, channel, kind and day', () => {
    const e = ev(1, at('2026-12-17', 10), { deviceId: 'd2', channel: 3, kind: 'line' });
    expect(matches(e, all)).toBe(true);
    expect(matches(e, { ...all, deviceId: 'd2', channel: 3 })).toBe(true);
    expect(matches(e, { ...all, deviceId: 'd1' })).toBe(false);
    expect(matches(e, { ...all, deviceId: 'd2', channel: 2 })).toBe(false);
    // A channel without a device does not filter (the core needs both).
    expect(matches(e, { ...all, channel: 2 })).toBe(true);
    expect(matches(e, { ...all, kind: 'motion' })).toBe(false);
    expect(matches(e, { ...all, date: '2026-12-16' })).toBe(false);
    expect(matches(ev(2, at('2026-12-17', 23, 59)), all)).toBe(true);
    expect(matches(ev(3, at('2026-12-18', 0)), all)).toBe(false);
  });

  it('merges live events newest first and replaces an event that ended', () => {
    let list = [ev(2, at('2026-12-17', 9)), ev(1, at('2026-12-17', 8))];
    list = mergeEvent(list, ev(3, at('2026-12-17', 10)));
    expect(list.map((e) => e.id)).toEqual([3, 2, 1]);
    const ended = ev(3, at('2026-12-17', 10), { end: at('2026-12-17', 10, 1) });
    list = mergeEvent(list, ended);
    expect(list).toHaveLength(3);
    expect(list[0].end).toBe(ended.end);
    expect(mergeEvent(list, ev(4, at('2026-12-17', 11)), 3).map((e) => e.id)).toEqual([4, 3, 2]);
  });

  it('formats durations', () => {
    expect(durationSec(ev(1, at('2026-12-17', 8)))).toBeNull();
    expect(durationSec(ev(1, at('2026-12-17', 8), { end: at('2026-12-17', 8, 2) }))).toBe(120);
    expect(formatDuration(45)).toBe('45 s');
    expect(formatDuration(125)).toBe('2 min 5 s');
    expect(formatDuration(120)).toBe('2 min');
    expect(formatDuration(3780)).toBe('1 h 3 min');
    expect(formatDuration(7200)).toBe('2 h');
  });
});
