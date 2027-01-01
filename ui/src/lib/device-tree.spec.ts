import { describe, expect, it } from 'vitest';
import type { Device } from '../core/types.ts';
import { arrange, cameraCount, filterTree, groupCameras, soloNames, treeEntries } from './device-tree.ts';

const ch = (index: number, name: string) => ({ index, name, online: true, main: {}, sub: {}, hasPtz: false, hasAudio: false });
const nvr: Device = { id: 'n1', name: 'Kho', host: '192.168.1.20', port: 80, info: { vendor: 'hikvision', channelCount: 2 }, channels: [ch(1, 'Cổng'), ch(2, 'Sân')] };
const cam = (id: string, name: string, host: string, groupId?: string): Device => ({
  id, name, host, port: 554, info: { vendor: 'rtsp', channelCount: 1 }, channels: [ch(1, host)], ...(groupId ? { groupId } : {}),
});

describe('device tree', () => {
  it('names a camera’s only channel after the camera, not its address', () => {
    const [n, c] = soloNames([nvr, cam('c1', 'Cổng trước', '192.168.1.64')]);
    expect(n).toBe(nvr);
    expect(c.channels[0].name).toBe('Cổng trước');
  });

  it('shows recorders, groups where their first camera is, lone cameras, then empty groups', () => {
    const devices = [nvr, cam('c1', 'A', '10.0.0.1', 'g1'), cam('c2', 'Lone', '10.0.0.2'), cam('c3', 'B', '10.0.0.3', 'g1'), cam('c4', 'Ghost', '10.0.0.4', 'gone')];
    const groups = [{ id: 'g1', name: 'Nhà kho' }, { id: 'g2', name: 'Trống' }];
    const e = treeEntries(devices, groups);
    expect(e.map((x) => x.kind)).toEqual(['device', 'group', 'camera', 'camera', 'group']);
    const g = e[1];
    expect(g.kind === 'group' && g.cameras.map((c) => c.device.id)).toEqual(['c1', 'c3']);
    // A camera whose group no longer exists stands on its own.
    expect(e[3].kind === 'camera' && e[3].device.id).toBe('c4');
    expect(e[4].kind === 'group' && e[4].cameras).toEqual([]);
    expect(groupCameras(devices, groups[0]).map((c) => c.device.id)).toEqual(['c1', 'c3']);
  });

  it('shows channels of recorders in their groups and in their recorder', () => {
    const b: Device = { ...nvr, id: 'n2', name: 'Xưởng', channels: [ch(1, 'Máy'), ch(2, 'Lối ra')] };
    const devices = [nvr, cam('c1', 'A', '10.0.0.1', 'g1'), b];
    const groups = [
      { id: 'g1', name: 'Cửa', channels: [{ deviceId: 'n2', channel: 2 }, { deviceId: 'n1', channel: 1 }, { deviceId: 'n1', channel: 9 }, { deviceId: 'gone', channel: 1 }] },
      { id: 'g2', name: 'Đêm', channels: [{ deviceId: 'n1', channel: 1 }] },
    ];
    const keys = (i: number) => {
      const x = treeEntries(devices, groups)[i];
      return x.kind === 'group' ? [x.group.id, ...x.cameras.map((c) => `${c.device.id}:${c.channel.index}`)] : x.device.id;
    };
    expect([0, 1, 2, 3].map(keys)).toEqual(['n1', ['g1', 'n1:1', 'c1:1', 'n2:2'], ['g2', 'n1:1'], 'n2']);
    const all = treeEntries(devices, groups);
    expect(all.find((x) => x.kind === 'device')).toMatchObject({ channels: [{ index: 1 }, { index: 2 }] });
    // Shown up to three times, counted once.
    expect(cameraCount(all)).toBe(5);
    expect(cameraCount(filterTree(all, 'cong'))).toBe(1);
    expect(arrange(all, { 'g:g1': ['n2:2', 'c1:1'] })[1]).toMatchObject({ cameras: [{ device: { id: 'n2' } }, { device: { id: 'c1' } }, { device: { id: 'n1' } }] });
  });

  it('a recorder never sits in a group as a whole', () => {
    const e = treeEntries([{ ...nvr, groupId: 'g1' }], [{ id: 'g1', name: 'G' }]);
    expect(e.map((x) => x.kind)).toEqual(['device', 'group']);
  });

  it('filters by group, camera and recorder names, without accents', () => {
    const devices = [nvr, cam('c1', 'Cửa sau', '10.0.0.1', 'g1'), cam('c2', 'Bếp', '10.0.0.2', 'g1'), cam('c3', 'Lone', '10.0.0.9')];
    const e = treeEntries(soloNames(devices), [{ id: 'g1', name: 'Nhà kho' }]);
    const kinds = (q: string) => filterTree(e, q).map((x) => (x.kind === 'group' ? `g:${x.cameras.length}` : x.kind === 'device' ? `d:${x.channels.length}` : `c:${x.device.id}`));
    expect(kinds('')).toEqual(['d:2', 'g:2', 'c:c3']);
    expect(kinds('nha kho')).toEqual(['g:2']);
    expect(kinds('cua')).toEqual(['g:1']);
    expect(kinds('kho bep')).toEqual(['g:1']);
    expect(kinds('10.0.0.9')).toEqual(['c:c3']);
    expect(kinds('kho cong')).toEqual(['d:1']);
  });
});

describe('arrange', () => {
  it('lists cameras in the order dragged on the wall view', () => {
    const rec = { id: 'r', name: 'R', channels: [{ index: 1, name: 'a' }, { index: 2, name: 'b' }, { index: 3, name: 'c' }] };
    const entries = [{ kind: 'device', device: rec, channels: rec.channels }] as unknown as Parameters<typeof arrange>[0];
    const [e] = arrange(entries, { r: ['r:3', 'r:1'] });
    expect(e.kind === 'device' && e.channels.map((c) => c.index)).toEqual([3, 1, 2]);
  });
});
