import { describe, expect, it } from 'vitest';
import { parseHidden, passes, sortRows, switchedOff } from './dashboard.ts';
import type { Visit } from '../core/types.ts';

const at = (h: number) => new Date(Date.UTC(2026, 11, 22, h)).toISOString();
const visit = (p: Partial<Visit>): Visit => ({ id: 1, gateId: 'g', plate: '51F12345', state: 'out', ...p }) as Visit;

describe('passes', () => {
  it('gives an entry and an exit as two rows, newest first', () => {
    const list = passes([visit({ inAt: at(8), inDevice: 'a', inChannel: 1, outAt: at(10), outDevice: 'b', outChannel: 2 })], () => 'Gate', Date.parse(at(0)), Date.parse(at(23)));
    expect(list.map((p) => [p.dir, p.deviceId, p.channel])).toEqual([['out', 'b', 2], ['in', 'a', 1]]);
  });
  it('leaves out an entry before the range', () => {
    const list = passes([visit({ inAt: at(1), outAt: at(10) })], () => '', Date.parse(at(5)), Date.parse(at(23)));
    expect(list.map((p) => p.dir)).toEqual(['out']);
  });
});

describe('sortRows', () => {
  it('orders numbers as numbers and words with digits naturally', () => {
    expect(sortRows([10, 2, 1], (n) => n, false)).toEqual([1, 2, 10]);
    expect(sortRows(['Cam 10', 'Cam 2'], (s) => s, false)).toEqual(['Cam 2', 'Cam 10']);
    expect(sortRows([1, 3, 2], (n) => n, true)).toEqual([3, 2, 1]);
  });
});

describe('parseHidden', () => {
  it('reads known sections only and survives junk', () => {
    expect(parseHidden('["people","nope"]')).toEqual(['people']);
    expect(parseHidden('{')).toEqual([]);
    expect(parseHidden(null)).toEqual([]);
  });
});

describe('switchedOff', () => {
  it('hides a section with its monitoring, detections only when both kinds are off', () => {
    expect(switchedOff('vehicles', ['visits'])).toBe(true);
    expect(switchedOff('detections', ['person'])).toBe(false);
    expect(switchedOff('detections', ['person', 'vehicle'])).toBe(true);
    expect(switchedOff('camera', ['visits', 'people'])).toBe(false);
  });
});
