import { describe, expect, it } from 'vitest';
import { ErrorCode } from '../types.ts';
import { MockPlates } from './plates.ts';

const now = Date.parse('2026-12-20T12:00:00+07:00');

function make() {
  const m = new MockPlates({ channelOk: (id, ch) => id === 'dev1' && (ch === 1 || ch === 2) });
  m.now = () => now;
  return m;
}
const day = { from: new Date(now - 24 * 3600e3).toISOString(), to: new Date(now).toISOString() };

describe('mock ai.plates.search', () => {
  it('explains every kind of match for the demo query', () => {
    const r = make().search({ channels: [{ deviceId: 'dev1', channel: 1 }], ...day, plate: { text: '51f-123.41' } });
    const got = r.results.map((h) => `${h.plate || '?'}:${h.match.mode}:${h.match.distance}`);
    expect(got).toEqual(['51F12341:exact:0', '51F12347:exact:0', '51F12347:fuzzy:0.3', '?:fuzzy:0.8', '51F12343:fuzzy:1'].filter((x) => got.includes(x)));
    expect(r.results[0].plate).toBe('51F12341');
    const conf = r.results.find((h) => h.plate === '51F12343')!;
    expect(conf.match.edits).toEqual([{ pos: 7, want: '1', got: '3', kind: 'other' }]);
    const unread = r.results.find((h) => !h.plate)!;
    expect(unread.confidence).toBe('unreadable');
    expect(unread.match.alt).toBe('51F1234');
  });

  it('says a camera cannot read plates', () => {
    const r = make().search({ channels: [{ deviceId: 'dev1', channel: 1 }, { deviceId: 'dev1', channel: 2 }], ...day, plate: { text: '30E23510', mode: 'exact' } });
    expect(r.results.map((h) => h.display)).toEqual(['30E-235.10']);
    expect(r.cameras.find((c) => c.channel === 2)?.readability).toBe('none');
    expect(r.cameras.find((c) => c.channel === 1)?.readability).toBe('good');
  });

  it('filters by mode and confidence', () => {
    const m = make();
    const q = { channels: [{ deviceId: 'dev1', channel: 1 }], ...day };
    expect(m.search({ ...q, plate: { text: '29', mode: 'prefix' } }).results.map((h) => h.plate).sort()).toEqual(['29B162315', '29E00610', '29H112233']);
    expect(m.search({ ...q, plate: { text: '*2222', mode: 'pattern' } }).results.map((h) => h.display)).toEqual(['27H-2222']);
    expect(m.search({ ...q, plate: { text: '51F12341' }, confidence: 'high' }).results.every((h) => h.confidence === 'high')).toBe(true);
  });

  it('refuses bad queries', () => {
    const m = make();
    const q = { channels: [{ deviceId: 'dev1', channel: 1 }], ...day };
    expect(() => m.search({ ...q, plate: { text: '5' } })).toThrow(expect.objectContaining({ code: ErrorCode.Invalid }));
    expect(() => m.search({ ...q, channels: [{ deviceId: 'x', channel: 1 }], plate: { text: '51F' } })).toThrow(expect.objectContaining({ code: ErrorCode.NotFound }));
  });
});

describe('mock plate classes', () => {
  it('starts on Vietnam and filters by class or colour', () => {
    const m = make();
    const c = m.classesResult();
    expect(c.scheme).toBe('vn');
    expect(c.effective.map((k) => k.id)).toEqual(['military', 'state', 'private', 'service']);
    const all = { channels: [{ deviceId: 'dev1', channel: 1 }], ...day, plate: { text: '', mode: 'all' as const } };
    const mil = m.search({ ...all, classes: ['military'] });
    expect(mil.results.map((h) => [h.plate, h.color, h.className])).toEqual([['KA1234', 'red', 'Military']]);
    expect(m.search({ ...all, colors: ['blue'] }).results.every((h) => h.classId === 'state')).toBe(true);
  });

  it('validates custom classes and turns them off', () => {
    const m = make();
    expect(() => m.setClasses({ scheme: 'custom', classes: [{ id: 'A B', name: 'x', colors: ['red'] }] })).toThrowError(expect.objectContaining({ code: ErrorCode.Invalid }));
    expect(() => m.setClasses({ scheme: 'custom', classes: [{ id: 'a', name: 'x' }] })).toThrow();
    const r = m.setClasses({ scheme: 'custom', classes: [{ id: 'trial', name: 'Trial', pattern: 'ka*' }] });
    expect(r.effective).toEqual([{ id: 'trial', name: 'Trial', pattern: 'KA*' }]);
    const all = { channels: [{ deviceId: 'dev1', channel: 1 }], ...day, plate: { text: '', mode: 'all' as const } };
    expect(m.search({ ...all, classes: ['trial'] }).results.map((h) => h.plate)).toEqual(['KA1234']);
    expect(m.setClasses({ scheme: 'off' }).effective).toEqual([]);
  });
});

describe('plate log', () => {
  const p = new MockPlates({ channelOk: () => true, cameras: () => [{ deviceId: 'a', channel: 1 }, { deviceId: 'b', channel: 2 }], fleet: () => [{ plate: '30E23510', name: 'Boss', group: 'Office' }] });
  const log = (f = {}) => p.log({ limit: 200, ...f });
  it('pages everything, newest first, and counts it', () => {
    const all = log();
    expect(all.counts).toMatchObject({ total: all.total, read: all.total - all.counts.unread });
    expect(all.plates.map((h) => h.first)).toEqual(all.plates.map((h) => h.first).sort().reverse());
    expect(log({ limit: 10, offset: 10 }).plates[0].id).toBe(all.plates[10].id);
  });
  it('filters', () => {
    expect(log({ text: '1234' }).plates.every((h) => h.plate.includes('1234'))).toBe(true);
    expect(log({ text: '51F12341', near: true }).total).toBeGreaterThan(log({ text: '51F12341' }).total);
    expect(log({ status: 'unread' }).total).toBe(log().counts.unread);
    expect(log({ deviceId: 'b' }).plates.every((h) => h.deviceId === 'b')).toBe(true);
    expect(log({ group: 'Office' }).total).toBe(log().counts.listed);
    expect(log({ list: 'yes' }).total + log({ list: 'no' }).total + log().counts.unread).toBe(log().total);
    const night = log({ fromTime: '22:00', toTime: '05:00' }).total;
    expect(night + log({ fromTime: '05:01', toTime: '21:59' }).total).toBe(log().total);
    expect(() => log({ fromTime: '25:00' })).toThrow();
  });
});
