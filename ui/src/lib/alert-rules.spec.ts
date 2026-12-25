import { describe, expect, it } from 'vitest';
import type { AlertPart, AlertScope, DeviceEvent, StoredAlertRule } from '../core/types.ts';
import {
  alerts, alertsAny, cellsToSchedule, defaultPart, eventScope, matchPart, normalizePart, partFor, partProblems, scheduleHours,
  scheduleSlot, scheduleToCells, validSchedule,
} from './alert-rules.ts';

const part = (r: Partial<AlertPart> = {}, scope: AlertScope = 'ai'): AlertPart => ({ ...defaultPart(scope), ...r });
const stored = (deviceId: string, channel: number, rule: StoredAlertRule['rule']): StoredAlertRule => ({ deviceId, channel, rule });
// Wednesday 10:00 local time.
const now = new Date(2026, 11, 16, 10, 30);
type Ev = Pick<DeviceEvent, 'kind' | 'source' | 'start'> & { zones?: string[] };
// An AI event by default; a device event has no source.
const ev = (e: Partial<Ev> = {}): Ev => ({ kind: 'person', source: 'ai', start: now.toISOString(), ...e });

describe('alert rules', () => {
  it('looks up each scope on its own: the channel part, else the recorder part', () => {
    const rules = [
      stored('d1', 0, { camera: part({ kinds: ['tamper'] }, 'camera') }),
      stored('d1', 2, { ai: part({ enabled: false }) }),
    ];
    expect(partFor(rules, 'd1', 1, 'camera')).toMatchObject({ from: 'device', part: { kinds: ['tamper'] } });
    // Channel 2 has its own AI part, but still follows the recorder for camera events.
    expect(partFor(rules, 'd1', 2, 'ai')).toMatchObject({ from: 'channel', part: { enabled: false } });
    expect(partFor(rules, 'd1', 2, 'camera')).toMatchObject({ from: 'device' });
    expect(partFor(rules, 'd1', 1, 'ai')).toEqual({ part: null, from: 'none' });
    expect(alerts(rules, 'd1', 1, 'camera')).toBe(true);
    expect(alerts(rules, 'd1', 2, 'ai')).toBe(false);
    expect(alertsAny(rules, 'd1', 2)).toBe(true);
    expect(alertsAny(rules, 'd2', 1)).toBe(false);
  });

  it('puts AI events in the ai scope and everything else in the camera scope', () => {
    expect(eventScope({ source: 'ai' })).toBe('ai');
    expect(eventScope({ source: undefined })).toBe('camera');
  });

  it('checks a part in the core order', () => {
    expect(matchPart(part(), ev(), now)).toBe('');
    expect(matchPart(part({ enabled: false }), ev({ kind: 'vehicle' }), now)).toBe('rule-off');
    expect(matchPart(part(), ev({ kind: 'vehicle' }), now)).toBe('kind');
    // Zones only apply to AI events.
    expect(matchPart(part({ zones: ['gate'] }), ev({ zones: ['yard'] }), now)).toBe('zone');
    expect(matchPart(part({ zones: ['gate'] }), ev({ zones: ['yard', 'gate'] }), now)).toBe('');
    expect(matchPart(part({ zones: ['gate'] }), ev({ source: undefined }), now)).toBe('');
    expect(matchPart(part(), ev({ start: new Date(now.getTime() - 6 * 60_000).toISOString() }), now)).toBe('stale');
  });

  it('follows the week schedule from Monday 00:00', () => {
    expect(scheduleSlot(now)).toBe(2 * 24 + 10);
    const off = '-'.repeat(168);
    const onlyNow = off.slice(0, 58) + 'a' + off.slice(59);
    expect(validSchedule(onlyNow)).toBe(true);
    expect(validSchedule('ab')).toBe(false);
    expect(matchPart(part({ schedule: onlyNow }), ev(), now)).toBe('');
    expect(matchPart(part({ schedule: off }), ev(), now)).toBe('schedule');
    expect(scheduleHours(onlyNow)).toBe(1);
    expect(scheduleHours('')).toBe(168);
    expect(scheduleToCells(onlyNow)[58]).toBe('c');
    expect(cellsToSchedule(scheduleToCells(onlyNow))).toBe(onlyNow);
    expect(cellsToSchedule('c'.repeat(168))).toBe('');
  });

  it('cleans a part before saving', () => {
    const r = normalizePart(part({ kinds: ['vehicle', 'person', 'tamper'], zones: ['gate', 'gate'], schedule: 'a'.repeat(168), cooldownSec: 0 }), 'ai', 2);
    expect(r).toEqual({ enabled: true, kinds: ['person', 'vehicle'], zones: ['gate'], cooldownSec: 60 });
    expect(normalizePart(part({ zones: ['gate'] }), 'ai', 0).zones).toBeUndefined();
    expect(normalizePart(part({ kinds: ['tamper', 'person'], zones: ['gate'] }, 'camera'), 'camera', 2)).toEqual({ enabled: true, kinds: ['tamper', 'person'], cooldownSec: 60 });
    expect(partProblems(part({ kinds: [] }))).toEqual(['Choose at least one kind of event.']);
    expect(partProblems(part({ schedule: '-'.repeat(168) }))).toEqual(['The schedule has no hour to alert in.']);
    expect(partProblems(part({ enabled: false, kinds: [] }))).toEqual([]);
  });

  it('starts camera and AI parts with their usual kinds', () => {
    expect(defaultPart('camera').kinds).toEqual(['videoloss', 'tamper']);
    expect(defaultPart('ai').kinds).toEqual(['person']);
  });
});
