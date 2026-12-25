import { afterEach, describe, expect, it, vi } from 'vitest';
import { CoreClient, RpcError } from '../client.ts';
import { ErrorCode, type AuditEntry, type BulkJob } from '../types.ts';
import { MockCore } from './index.ts';
import { patternName, driftText, bulkStateTone } from '../../lib/installer.ts';
import { actorLabel, auditKindLabel, detailText, sinceDays } from '../../lib/audit.ts';

let mock: MockCore;
function setup() {
  mock = new MockCore({ videoUrl: '/test.mp4' });
  return new CoreClient(mock);
}
afterEach(() => {
  mock?.dispose();
  vi.useRealTimers();
});

const code = async (p: Promise<unknown>) => {
  try {
    await p;
    return 0;
  } catch (e) {
    return (e as RpcError).code;
  }
};

describe('mock installer mode', () => {
  it('adds many devices with one login and forgets it on leaving', async () => {
    vi.useFakeTimers();
    const c = setup();
    expect(await code(c.bulkAdd({ devices: [{ host: '192.168.1.41' }] }))).toBe(ErrorCode.Invalid);
    await c.setInstaller(true, 'An Phat Co.');
    // No shared login yet.
    expect(await code(c.bulkAdd({ devices: [{ host: '192.168.1.41' }] }))).toBe(ErrorCode.Invalid);
    expect(await c.setInstallerCredentials('admin', 'Secret#1')).toMatchObject({ sharedUsername: 'admin', hasSharedPassword: true });

    const jobs: BulkJob[] = [];
    c.onBulk((j) => jobs.push(j));
    const audit: AuditEntry[] = [];
    c.onAudit((e) => audit.push(e));
    const before = (await c.listDevices()).length;
    const job = await c.bulkAdd({
      devices: [{ host: '192.168.1.108', vendor: 'dahua' }, { host: '10.255.0.9' }, { host: '192.168.1.77', port: 8080 }],
      namePattern: 'Cam {nn}',
      startNumber: 5,
    });
    expect(job.results.map((r) => r.name)).toEqual(['Cam 05', 'Cam 06', 'Cam 07']);
    await vi.advanceTimersByTimeAsync(3000);
    const last = jobs.at(-1)!;
    expect(last).toMatchObject({ running: false, done: 3, added: 2, failed: 1 });
    expect(last.results[1]).toMatchObject({ state: 'failed', code: ErrorCode.Unreachable });
    expect((await c.listDevices()).length).toBe(before + 2);
    // A second run says the devices are there already.
    await c.bulkAdd({ devices: [{ host: '192.168.1.108' }] });
    await vi.advanceTimersByTimeAsync(1000);
    expect(jobs.at(-1)!.results[0].state).toBe('exists');

    expect(audit.filter((e) => e.kind === 'device.add').map((e) => e.detail?.name)).toEqual(['Cam 05', 'Cam 07']);
    expect(JSON.stringify(audit)).not.toContain('Secret#1');

    const off = await c.setInstaller(false);
    expect(off).toMatchObject({ enabled: false, hasSharedPassword: false });
    expect(off.sharedUsername).toBeUndefined();
  });

  it('checks the site and syncs a slow clock on request', async () => {
    const c = setup();
    await c.addDevice({ host: '192.168.1.64', username: 'admin', password: 'x', vendor: 'hikvision' });
    const list = await c.checklist();
    const d = list.devices.find((x) => x.host === '192.168.1.64')!;
    expect(d.time).toMatchObject({ supported: true, ok: false, driftSeconds: -420 });
    expect(driftText(d.time!)).toBe('7 minutes slow');
    expect(list.hub).toMatchObject({ role: 'standalone', ready: false });
    expect(await c.syncDeviceTime(d.deviceId)).toMatchObject({ ok: true });
    const r = await c.auditList({ kinds: ['device'] });
    expect(r.entries[0]).toMatchObject({ kind: 'device.timeSync', target: d.deviceId, actor: { kind: 'local' } });
  });

  it('renames a device and records it', async () => {
    const c = setup();
    const [d] = await c.listDevices();
    expect((await c.updateDevice({ deviceId: d.id, name: 'Kho' })).name).toBe('Kho');
    expect(await code(c.updateDevice({ deviceId: d.id, username: 'admin', password: 'wrong' }))).toBe(ErrorCode.DeviceAuth);
    expect((await c.auditList({ kinds: ['device.edit'] })).entries[0].detail).toEqual({ name: 'Kho' });
  });
});

describe('mock audit log', () => {
  it('pages, filters and exports', async () => {
    const c = setup();
    const all = await c.auditList({ limit: 4 });
    expect(all.entries).toHaveLength(4);
    expect(all.entries[0].id).toBeGreaterThan(all.entries[3].id);
    const more = await c.auditList({ limit: 4, before: all.next });
    expect(more.entries[0].id).toBeLessThan(all.entries[3].id);
    const remote = await c.auditList({ actor: 'p3n8w2k5r7t1y4u6' });
    expect(remote.entries.every((e) => e.actor.kind === 'remote')).toBe(true);
    expect((await c.auditList({ kinds: ['session'] })).entries.map((e) => e.kind)).toEqual(['session.end', 'session.start']);
    const from = sinceDays(1)!;
    const recent = (await c.auditList({ from })).entries;
    expect(recent.length).toBeLessThan(all.entries.length + more.entries.length);
    expect(recent.every((e) => e.time >= from)).toBe(true);
    expect(await c.auditVerify()).toMatchObject({ ok: true });
    const x = await c.auditExport({});
    expect(x.path).toMatch(/VNVR-audit-\d{8}-\d{6}\.csv$/);
    expect((await c.auditList({ limit: 1 })).entries[0].kind).toBe('export.audit');
  });

  it('never keeps a secret-looking setting', async () => {
    const c = setup();
    await c.setSetting('ui.language', 'vi');
    await c.setSetting('ui.wall.layout', '9');
    const r = await c.auditList({ kinds: ['settings'] });
    expect(r.entries.filter((e) => e.target === 'ui.wall.layout')).toHaveLength(0);
    expect(r.entries[0]).toMatchObject({ target: 'ui.language', detail: { value: 'vi' } });
  });
});

describe('mock handover', () => {
  it('hands the Hub over and keeps the installer as maintenance', async () => {
    vi.useFakeTimers();
    const c = setup();
    await c.hubConfig({ role: 'hub' });
    await c.setInstaller(true, 'An Phat');
    // A laptop paired in installer mode is tagged.
    await c.pairStart('owner');
    await vi.advanceTimersByTimeAsync(4100);
    await c.pairConfirm(true);
    expect((await c.hubClients()).at(-1)).toMatchObject({ role: 'owner', access: 'installer' });

    const p = await c.handoverStart(30, 'An Phat');
    expect(p.link).toContain('ho=1');
    expect(p.link).toContain('md=30');
    expect(p.handover).toMatchObject({ maintenanceDays: 30, installer: 'An Phat' });
    await vi.advanceTimersByTimeAsync(4100);
    expect((await c.hubStatus()).pairing?.handover?.maintenanceAllowed).toBe(true);
    await c.pairConfirm(true);
    const st = await c.hubStatus();
    expect(st.pairing?.handover).toMatchObject({ done: true, removed: 0 });
    const clients = await c.hubClients();
    expect(clients.filter((x) => x.role === 'owner')).toHaveLength(1);
    expect(clients.find((x) => x.access === 'maintenance')?.expiresAt).toBeTruthy();
    expect((await c.auditList({ kinds: ['hub.handover'] })).entries).toHaveLength(1);
  });

  it('shows a handover link to the customer and lets the owner revoke', async () => {
    const c = setup();
    const link = 'vnvr://pair?v=1&hub=abcdefghijklmnop&pk=k&t=x&n=Shop&ho=1&md=7&in=An%20Phat';
    expect(await c.connectPreview(link)).toMatchObject({ hubName: 'Shop', handover: { installer: 'An Phat', maintenanceDays: 7 } });
    vi.useFakeTimers();
    const pairing = c.connectPair(link, true);
    await vi.advanceTimersByTimeAsync(4000);
    const st = await pairing;
    expect(st.remote).toMatchObject({ role: 'owner', handover: { installer: 'An Phat' } });
    expect(st.remote?.handover?.maintenanceUntil).toBeTruthy();
    const list = await c.remoteAccessList();
    const inst = list.find((a) => a.access === 'maintenance')!;
    expect(await code(c.remoteAccessRevoke(list.find((a) => a.self)!.id))).toBe(ErrorCode.Invalid);
    await c.remoteAccessRevoke(inst.id);
    expect((await c.remoteAccessList()).some((a) => a.id === inst.id)).toBe(false);
  });
});

describe('installer and audit helpers', () => {
  it('names devices from a pattern like the core', () => {
    expect(patternName('Cam {n}', 3, '10.0.0.1')).toBe('Cam 3');
    expect(patternName('Cam {nn} {host}', 3, '10.0.0.1')).toBe('Cam 03 10.0.0.1');
    expect(patternName('  ', 3, 'h')).toBe('');
    expect(bulkStateTone('failed')).toBe('danger');
  });

  it('describes entries', () => {
    const e: AuditEntry = { id: 1, time: new Date().toISOString(), kind: 'ptz.remote', actor: { kind: 'remote', id: 'x', name: 'Lan' }, detail: { action: 'move', n: 2 }, hash: '' };
    expect(auditKindLabel(e.kind)).toBe('PTZ moved remotely');
    expect(auditKindLabel('future.kind')).toBe('future.kind');
    expect(actorLabel(e.actor)).toBe('Lan');
    expect(actorLabel({ kind: 'system' })).toBe('VNVR service');
    expect(detailText(e)).toBe('action: move · n: 2');
  });
});
