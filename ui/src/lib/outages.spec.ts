import { describe, expect, it } from 'vitest';
import type { OutageConfig, OutageDevice } from '../core/types.ts';
import { awayText, outageLosses, outageRank, outageTitle, targetsOf } from './outages.ts';

describe('who gets the messages', () => {
  it('names those still linked and leaves out the rest', () => {
    const c = { ready: ['webhook'], identities: [{ id: 'z', provider: 'zalochat' as const, name: 'Shop', enabled: false, chats: [{ id: 'group:1', name: 'Guards' }, { id: 'user:2' }], state: 'ok' as const, usedBy: [] }] };
    const to = [{ account: 'z', chat: 'group:1' }, { account: 'z', chat: 'user:2' }, { account: 'z', chat: 'gone' }, { account: 'old', chat: 'group:1' }, { account: 'webhook' }];
    expect(targetsOf(to, c).map((x) => x.name)).toEqual(['Guards', 'user:2', 'Webhook']);
    expect(targetsOf([{ account: 'webhook' }], { ...c, ready: [] })).toEqual([]);
  });
});

const base: OutageConfig = { enabled: true, waitSec: 120, send: true, to: [], offDevices: [], offCameras: [] };
const name = (id: string, ch?: number) => (ch ? `${id}/${ch}` : id);

describe('outages', () => {
  it('says how long in two units', () => {
    expect([0, 45, 120, 3600, 3900, 90000, 172800].map(awayText)).toEqual(['0 s', '45 s', '2 min', '1 h', '1 h 5 min', '1 d 1 h', '2 d']);
    expect(awayText(NaN)).toBe('0 s');
  });
  it('names what ended a run of VNVR', () => {
    const o = { id: 1, kind: 'vnvr' as const, start: '' };
    expect([outageTitle(o), outageTitle({ ...o, reason: 'sleep' }), outageTitle({ ...o, reason: 'stopped' })]).toEqual(['VNVR was cut off', 'This computer was asleep', 'VNVR was closed']);
  });
  it('puts the worst first', () => {
    const d = (x: Partial<OutageDevice>): OutageDevice => ({ id: 'a', name: 'a', state: 'ok', cameras: [], ...x });
    const ranks = [d({ state: 'lost' }), d({ state: 'failing' }), d({ cameras: [{ channel: 1, name: '1', state: 'lost' }] }), d({ unstable: true }), d({}), d({ state: 'off' })].map(outageRank);
    expect(ranks).toEqual([...ranks].sort((a, b) => a - b));
  });
  it('warns only about what is given up', () => {
    expect(outageLosses(base, base, name)).toEqual([]);
    expect(outageLosses({ ...base, offDevices: ['a'] }, base, name)).toEqual([]);
    expect(outageLosses(base, { ...base, enabled: false }, name)).toHaveLength(1);
    expect(outageLosses(base, { ...base, offDevices: ['a'], offCameras: [{ deviceId: 'a', channel: 1 }, { deviceId: 'b', channel: 2 }] }, name)).toEqual(['No longer watched: a, b/2. You will not hear when they are lost.']);
    expect(outageLosses(base, { ...base, send: false, waitSec: 1800 }, name)).toHaveLength(2);
    expect(outageLosses(base, { ...base, quietStart: '22:00', quietEnd: '06:00' }, name)[0]).toContain('22:00');
  });
});
