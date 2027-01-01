import { describe, expect, it } from 'vitest';
import { emptyView, filterCount, toFilter } from './plate-log.svelte.ts';
import { dayStart } from './timeline.ts';

const filter = (p: Partial<ReturnType<typeof emptyView>>) => toFilter({ ...emptyView(), ...p });

describe('plate log filters', () => {
  it('asks for everything when nothing is picked', () => {
    expect(filter({})).toEqual({});
    expect(filterCount(emptyView())).toBe(0);
    // Only punctuation, or "nearly" with no text, narrows nothing.
    expect(filter({ text: ' -. ', near: true })).toEqual({});
  });
  it('splits a camera from its recorder', () => {
    expect(filter({ camera: 'dwh01' })).toEqual({ deviceId: 'dwh01' });
    expect(filter({ camera: 'dwh01:3' })).toEqual({ deviceId: 'dwh01', channel: 3 });
  });
  it('tells a group from the list', () => {
    expect(filter({ list: 'no' })).toEqual({ list: 'no' });
    expect(filter({ list: 'g:Tải nặng' })).toEqual({ group: 'Tải nặng' });
  });
  it('takes whole days, in either order', () => {
    const want = { from: new Date(dayStart('2026-12-20')).toISOString(), to: new Date(dayStart('2026-12-23')).toISOString() };
    expect(filter({ fromDay: '2026-12-20', toDay: '2026-12-22' })).toEqual(want);
    expect(filter({ fromDay: '2026-12-22', toDay: '2026-12-20' })).toEqual(want);
    expect(filter({ toDay: '2026-12-22' })).toEqual({ to: want.to });
  });
  it('passes the rest on', () => {
    const v = { text: ' 51F ', near: true, status: 'read' as const, class: 'truck', fromTime: '22:00', toTime: '05:00' };
    expect(filter(v)).toEqual({ ...v, text: '51F' });
    expect(filterCount({ ...emptyView(), ...v })).toBe(5);
  });
});
