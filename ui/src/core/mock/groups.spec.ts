import { afterEach, describe, expect, it } from 'vitest';
import { CoreClient, RpcError } from '../client.ts';
import { ErrorCode } from '../types.ts';
import { MockCore } from './index.ts';

let mock: MockCore;
function setup() {
  mock = new MockCore({ videoUrl: '/test.mp4' });
  return new CoreClient(mock);
}
afterEach(() => mock?.dispose());

const code = (p: Promise<unknown>) => p.then(() => 0, (e: RpcError) => e.code);

describe('device edit and camera groups (mock)', () => {
  it('edits an RTSP camera’s address and name; its channel follows the name', async () => {
    const c = setup();
    const cam = await c.addDevice({ host: '192.168.1.64', vendor: 'rtsp', rtspUrl: 'rtsp://192.168.1.64:554/Streaming/Channels/101', username: 'admin', password: 'x', name: 'Cổng' });
    const d = await c.updateDevice({ deviceId: cam.id, name: 'Cổng sau', rtspUrl: 'rtsp://admin:pw@192.168.1.65:8554/Streaming/Channels/102' });
    expect(d).toMatchObject({ name: 'Cổng sau', host: '192.168.1.65', port: 8554, rtspUrl: 'rtsp://192.168.1.65:8554/Streaming/Channels/102' });
    expect(d.channels[0].name).toBe('Cổng sau');
    expect(await code(c.updateDevice({ deviceId: cam.id, host: '10.0.0.1' }))).toBe(ErrorCode.Invalid);
  });

  it('edits a recorder address; an address that does not answer is refused', async () => {
    const c = setup();
    const [nvr] = await c.listDevices();
    expect((await c.updateDevice({ deviceId: nvr.id, host: '192.168.1.21', port: 8080 })).port).toBe(8080);
    expect(await code(c.updateDevice({ deviceId: nvr.id, host: '10.255.0.1' }))).toBe(ErrorCode.Unreachable);
    expect((await c.listDevices())[0].host).toBe('192.168.1.21');
  });

  it('gathers cameras in a group, moves them in and out, and keeps them when the group goes', async () => {
    const c = setup();
    const devices = await c.listDevices();
    const nvr = devices[0];
    const garage = devices.find((d) => d.channels.length === 1)!;
    const g = await c.addGroup('Nhà kho', [garage.id]);
    expect(await code(c.addGroup('X', [nvr.id]))).toBe(ErrorCode.Invalid);
    expect(await code(c.updateDevice({ deviceId: nvr.id, groupId: g.id }))).toBe(ErrorCode.Invalid);
    const cam = await c.addDevice({ host: '192.168.1.70', vendor: 'rtsp', rtspUrl: 'rtsp://192.168.1.70/live', username: 'admin', password: 'x', groupId: g.id });
    let r = await c.listDevicesAndGroups();
    expect(r.groups).toEqual([g]);
    expect(r.devices.filter((d) => d.groupId === g.id).map((d) => d.id)).toEqual([garage.id, cam.id]);
    await c.updateDevice({ deviceId: garage.id, groupId: '' });
    expect((await c.renameGroup(g.id, 'Kho')).name).toBe('Kho');
    await c.removeGroup(g.id);
    r = await c.listDevicesAndGroups();
    expect(r.groups).toEqual([]);
    expect(r.devices.some((d) => d.id === cam.id && !d.groupId)).toBe(true);
    expect(await code(c.removeGroup(g.id))).toBe(ErrorCode.NotFound);
  });

  it('puts channels of recorders in groups; they stay in their recorder', async () => {
    const c = setup();
    const devices = await c.listDevices();
    const nvr = devices[0];
    const cam = devices.find((d) => d.channels.length === 1)!;
    const g = await c.addGroup('Cửa', [cam.id], [{ deviceId: nvr.id, channel: 2 }]);
    const night = await c.addGroup('Đêm', [], [{ deviceId: nvr.id, channel: 2 }]);
    expect(await code(c.updateGroup(g.id, 'Cửa', [{ deviceId: nvr.id, channel: 99 }]))).toBe(ErrorCode.NotFound);
    expect(await code(c.updateGroup(g.id, 'Cửa', [{ deviceId: cam.id, channel: 1 }]))).toBe(ErrorCode.NotFound);
    await c.updateGroup(g.id, 'Cổng', [{ deviceId: nvr.id, channel: 1 }, { deviceId: nvr.id, channel: 2 }]);
    let r = await c.listDevicesAndGroups();
    expect(r.groups.map((x) => [x.name, x.channels?.map((y) => y.channel)])).toEqual([['Cổng', [1, 2]], ['Đêm', [2]]]);
    expect(r.devices[0].channels.length).toBe(nvr.channels.length);
    // The interface passes its reactive (proxied) lists.
    await c.updateGroup(g.id, 'Cửa', new Proxy(r.groups[0].channels!.map((x) => new Proxy(x, {})), {}));
    await c.renameGroup(g.id, 'Cửa');
    expect((await c.listDevicesAndGroups()).groups[0].channels).toHaveLength(2);
    await c.removeDevice(nvr.id);
    r = await c.listDevicesAndGroups();
    expect(r.groups.map((x) => x.channels)).toEqual([undefined, undefined]);
    await c.removeGroup(night.id);
  });

  it('keeps how the cameras of a recorder were arranged', async () => {
    const c = setup();
    const [nvr] = await c.listDevices();
    const keys = [`${nvr.id}:2`, `${nvr.id}:1`];
    await c.setDeviceOrder(nvr.id, keys);
    expect((await c.listDevicesAndGroups()).order).toEqual({ [nvr.id]: keys });
  });
});
