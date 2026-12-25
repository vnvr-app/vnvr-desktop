// Installer mode and audit log in the mock core: the shared login kept in
// memory, bulk add through the mock's own devices.add, a checklist built from
// the mock devices, device clocks with a scripted drift, and an audit log that
// records what the UI does (never a password).
//
// Demo rules: a device whose host ends in .64 has a clock 7 minutes slow until
// "Sync time"; bulk add uses devices.add, so its scripted failures apply.

import { RpcError } from '../client.ts';
import {
  ErrorCode,
  type AddDeviceParams,
  type AuditActor,
  type AuditEntry,
  type AuditQuery,
  type AuditVerify,
  type BulkAddParams,
  type BulkJob,
  type Checklist,
  type ChecklistDevice,
  type Device,
  type DeviceTime,
  type HubStatus,
  type HubClient,
  type InstallerStatus,
  type Notification,
} from '../types.ts';

export interface InstallerHost {
  emit(n: Notification): void;
  devices(): Device[];
  /** The mock's devices.add (throws like it). */
  add(p: AddDeviceParams): Device;
  hubStatus(): HubStatus;
  hubClients(): HubClient[];
  recordingEnabled(deviceId: string, channel: number): boolean;
  setting(key: string): string | undefined;
  save(key: string, value: string): void;
  later(ms: number, fn: () => void): void;
}

const MODE_KEY = 'installer.mode';
const NAME_KEY = 'installer.name';
const SECRET = /password|passwd|token|secret|key|credential|pin|url|otp/i;
const LOCAL: AuditActor = { kind: 'local' };

export class MockInstaller {
  enabled: boolean;
  name: string;
  private username = '';
  private password = '';
  private bulk: BulkJob | undefined;
  private bulkSeq = 0;
  private audit: AuditEntry[] = [];
  private clockFixed = new Set<string>();
  private readonly h: InstallerHost;

  constructor(h: InstallerHost) {
    this.h = h;
    this.enabled = h.setting(MODE_KEY) === 'on';
    this.name = h.setting(NAME_KEY) ?? '';
    this.seedAudit();
  }

  status(): InstallerStatus {
    return {
      enabled: this.enabled,
      ...(this.name ? { name: this.name } : {}),
      ...(this.username ? { sharedUsername: this.username } : {}),
      hasSharedPassword: this.password !== '',
      ...(this.bulk ? { bulk: structuredClone(this.bulk) } : {}),
    };
  }

  /** Records an entry like the core's hooks do; detail keys that look secret are dropped. */
  record(kind: string, target = '', detail: Record<string, unknown> = {}, actor: AuditActor = LOCAL): void {
    const clean = Object.fromEntries(Object.entries(detail).filter(([k, v]) => !SECRET.test(k) && v !== undefined));
    const id = (this.audit.at(-1)?.id ?? 0) + 1;
    const e: AuditEntry = { id, time: new Date().toISOString(), kind, actor, ...(target ? { target } : {}), ...(Object.keys(clean).length ? { detail: clean } : {}), hash: fakeHash(id, kind) };
    this.audit.push(e);
    this.h.emit({ method: 'audit.new', params: structuredClone(e) });
  }

  /** Called by the mock after a method succeeded, like audit.Instrument. */
  after(method: string, p: any, r: any): void {
    const name = (id: string) => this.h.devices().find((d) => d.id === id)?.name ?? id;
    switch (method) {
      case 'devices.add':
        this.record('device.add', r?.device?.id, { name: r?.device?.name, host: p?.host, vendor: p?.vendor });
        break;
      case 'settings.set':
        if (!String(p?.key).startsWith('ui.wall') && !String(p?.key).startsWith('ui.window'))
          this.record('settings.change', p?.key, SECRET.test(p?.key) ? {} : { value: String(p?.value).slice(0, 64) });
        break;
      case 'recording.config.set':
        this.record('recording.config', '', { enabled: p?.enabled, retentionDays: p?.retentionDays });
        break;
      case 'recording.settings.set':
        this.record('recording.settings', p?.deviceId ? `${name(p.deviceId)} ch${p.channel}` : '', { enabled: p?.enabled, mode: p?.mode });
        break;
      case 'hub.config.set':
        this.record('hub.config', '', { role: p?.role, relayMode: p?.relayMode, name: p?.name });
        break;
      case 'hub.clients.update':
        this.record('hub.clientUpdate', p?.id, { role: p?.role });
        break;
      case 'hub.clients.revoke':
        this.record('hub.clientRevoke', p?.id);
        break;
      case 'clip.stop':
        this.record('export.clip', '', { file: String(r?.path ?? '').split('/').pop() });
        break;
      case 'image.save':
        this.record('export.image', p?.deviceId ? `${name(p.deviceId)} ch${p.channel}` : '');
        break;
    }
  }

  readonly handlers: Record<string, (p: any) => unknown> = {
    'installer.status': () => this.status(),
    'installer.set': (p: { enabled: boolean; name?: string }) => {
      if (typeof p?.enabled !== 'boolean') throw invalid();
      if (p.name !== undefined) {
        this.name = p.name.trim().slice(0, 64);
        this.h.save(NAME_KEY, this.name);
      }
      if (p.enabled !== this.enabled) {
        this.enabled = p.enabled;
        this.h.save(MODE_KEY, p.enabled ? 'on' : '');
        if (!p.enabled) {
          this.username = '';
          this.password = '';
        }
        this.record('installer.mode', '', { enabled: p.enabled, name: this.name || undefined });
      }
      this.changed();
      return this.status();
    },
    'installer.credentials.set': (p: { username: string; password: string }) => {
      if (!this.enabled) throw new RpcError(ErrorCode.Invalid, 'Turn on installer mode first');
      this.username = String(p?.username ?? '').trim();
      this.password = String(p?.password ?? '');
      if (!this.password) this.username = '';
      this.changed();
      return this.status();
    },
    'installer.bulkAdd': (p: BulkAddParams) => this.startBulk(p),
    'installer.bulk.status': () => (this.bulk ? structuredClone(this.bulk) : { id: '', running: false, total: 0, done: 0, added: 0, failed: 0, results: [] }),
    'installer.checklist': () => this.checklist(),
    'devices.time.get': (p: { deviceId: string }) => this.time(p?.deviceId),
    'devices.time.sync': (p: { deviceId: string }) => {
      const before = this.time(p?.deviceId);
      if (!before.supported) throw new RpcError(ErrorCode.Unsupported, 'Not supported by this device');
      this.clockFixed.add(p.deviceId);
      this.record('device.timeSync', p.deviceId, { driftSeconds: before.driftSeconds });
      return this.time(p.deviceId);
    },
    'audit.list': (q: AuditQuery) => this.list(q),
    'audit.verify': (): AuditVerify => ({ ok: true, checked: this.audit.length, firstId: this.audit[0]?.id, lastId: this.audit.at(-1)?.id }),
    'audit.export': (q: AuditQuery) => {
      const count = this.filter(q ?? {}).length;
      const stamp = new Date().toISOString().replace(/[-:]/g, '').replace('T', '-').slice(0, 15);
      this.record('export.audit', '', { count });
      return { path: `/Users/demo/Documents/VNVR/VNVR-audit-${stamp}.csv`, count };
    },
  };

  private startBulk(p: BulkAddParams): BulkJob {
    if (!this.enabled) throw new RpcError(ErrorCode.Invalid, 'Turn on installer mode first');
    if (this.bulk?.running) throw new RpcError(ErrorCode.Invalid, 'Devices are still being added');
    const items = Array.isArray(p?.devices) ? p.devices : [];
    if (!items.length || items.length > 256) throw invalid();
    const username = p.username || this.username;
    const password = p.password ?? this.password;
    if (!username || !password) throw new RpcError(ErrorCode.Invalid, 'Enter the shared user name and password');
    const start = p.startNumber ?? 1;
    const job: BulkJob = {
      id: `b${++this.bulkSeq}`,
      running: true,
      total: items.length,
      done: 0,
      added: 0,
      failed: 0,
      results: items.map((it, i) => ({ host: it.host, port: it.port, name: it.name || pattern(p.namePattern, start + i, it.host), state: 'pending' })),
    };
    this.bulk = job;
    const step = (i: number) => {
      if (i >= items.length) {
        job.running = false;
        this.bulkChanged();
        return;
      }
      const r = job.results[i];
      r.state = 'adding';
      this.bulkChanged();
      this.h.later(500, () => {
        const it = items[i];
        if (this.h.devices().some((d) => d.host === it.host && d.port === (it.port ?? 80))) r.state = 'exists';
        else
          try {
            const d = this.h.add({ host: it.host, port: it.port, vendor: it.vendor, name: r.name, username, password });
            this.after('devices.add', it, { device: d });
            r.state = 'added';
            r.deviceId = d.id;
            job.added++;
          } catch (e) {
            r.state = 'failed';
            r.code = (e as RpcError).code;
            r.error = (e as Error).message;
            job.failed++;
          }
        job.done++;
        step(i + 1);
      });
    };
    this.h.later(0, () => step(0));
    return structuredClone(job);
  }

  private checklist(): Checklist {
    const hub = this.h.hubStatus();
    const clients = this.h.hubClients();
    const devices: ChecklistDevice[] = this.h
      .devices()
      .filter((d) => !d.remote)
      .map((d) => {
        const online = d.channels.filter((c) => c.online);
        const rec = d.channels.filter((c) => this.h.recordingEnabled(d.id, c.index)).length;
        const t = this.time(d.id);
        return {
          deviceId: d.id,
          name: d.name,
          host: d.host,
          reachable: online.length > 0,
          ...(online.length ? {} : { code: ErrorCode.Unreachable, error: 'Cannot connect to the device.' }),
          channelsTotal: d.channels.length,
          channelsOnline: online.length,
          ...(online.length < d.channels.length ? { offline: d.channels.filter((c) => !c.online).map((c) => c.name) } : {}),
          recordingEnabled: rec,
          recordingOnComputer: rec,
          deviceFootage: d.info.model?.includes('NVR') ? online.length : 0,
          deviceChecked: d.info.model?.includes('NVR') ? d.channels.length : 0,
          ...(t.supported ? { time: t } : {}),
        };
      });
    const owners = clients.filter((c) => c.role === 'owner').length;
    return {
      at: new Date().toISOString(),
      devices,
      recordingOnComputer: devices.some((d) => d.recordingOnComputer > 0),
      hub: {
        role: hub.role,
        relayState: hub.relayState,
        owners,
        installer: clients.filter((c) => c.access === 'installer').length,
        ready: hub.role === 'hub' && (hub.relay.mode === 'lan' || hub.relayState === 'online'),
      },
    };
  }

  private time(deviceId: string): DeviceTime {
    const d = this.h.devices().find((x) => x.id === deviceId);
    if (!d) throw new RpcError(ErrorCode.NotFound, 'Device not found');
    const now = new Date();
    if (d.info.vendor === 'rtsp') return { supported: false, computerTime: now.toISOString(), driftSeconds: 0, ok: true };
    const drift = d.host.endsWith('.64') && !this.clockFixed.has(d.id) ? -420 : 1;
    return { supported: true, deviceTime: new Date(now.getTime() + drift * 1000).toISOString(), computerTime: now.toISOString(), driftSeconds: drift, ok: Math.abs(drift) <= 60 };
  }

  private filter(q: AuditQuery): AuditEntry[] {
    const from = q.from ? Date.parse(q.from) : -Infinity;
    const to = q.to ? Date.parse(q.to) : Infinity;
    return this.audit.filter((e) => {
      const t = Date.parse(e.time);
      if (t < from || t >= to) return false;
      if (q.kinds?.length && !q.kinds.some((k) => e.kind === k || e.kind.startsWith(`${k}.`))) return false;
      if (q.actor && (q.actor === 'local' || q.actor === 'system' ? e.actor.kind !== q.actor : e.actor.id !== q.actor)) return false;
      return true;
    });
  }

  private list(q: AuditQuery): { entries: AuditEntry[]; next?: number } {
    const limit = Math.min(Math.max(q?.limit ?? 100, 1), 500);
    const all = this.filter(q ?? {})
      .filter((e) => !q?.before || e.id < q.before)
      .reverse();
    const page = all.slice(0, limit);
    return { entries: structuredClone(page), ...(all.length > limit ? { next: page.at(-1)!.id } : {}) };
  }

  private seedAudit(): void {
    const day = 864e5;
    const at = (ago: number) => new Date(Date.now() - ago).toISOString();
    const lan: AuditActor = { kind: 'remote', id: 'p3n8w2k5r7t1y4u6', name: 'Lan’s laptop' };
    const rows: Array<[number, string, AuditActor, string, Record<string, unknown>?]> = [
      [6 * day, 'device.add', LOCAL, 'd1', { name: 'Front gate NVR', host: '192.168.1.20', vendor: 'hikvision' }],
      [6 * day - 60e3, 'recording.config', LOCAL, '', { enabled: true, retentionDays: 30 }],
      [5 * day, 'hub.config', LOCAL, '', { role: 'hub' }],
      [5 * day - 3600e3, 'hub.pair', LOCAL, 'p3n8w2k5r7t1y4u6', { name: 'Lan’s laptop', role: 'operator' }],
      [2 * day, 'session.start', lan, '', { path: 'relay' }],
      [2 * day - 120e3, 'ptz.remote', lan, 'Front gate NVR ch2', { action: 'move' }],
      [2 * day - 600e3, 'session.end', lan, '', { seconds: 480 }],
      [day, 'settings.change', LOCAL, 'ui.language', { value: 'vi' }],
      [3600e3, 'audit.pruned', { kind: 'system' }, '', { removed: 0 }],
    ];
    this.audit = rows.map(([ago, kind, actor, target, detail], i) => ({
      id: i + 1,
      time: at(ago),
      kind,
      actor,
      ...(target ? { target } : {}),
      ...(detail ? { detail } : {}),
      hash: fakeHash(i + 1, kind),
    }));
  }

  private changed(): void {
    this.h.emit({ method: 'installer.changed', params: this.status() });
  }

  private bulkChanged(): void {
    if (this.bulk) this.h.emit({ method: 'installer.bulk', params: structuredClone(this.bulk) });
  }
}

/** "Cam {n}" / "Cam {nn}" / "{host}"; no pattern: the device's own name. */
export function pattern(p: string | undefined, n: number, host: string): string | undefined {
  if (!p?.trim()) return undefined;
  return p.replaceAll('{nn}', String(n).padStart(2, '0')).replaceAll('{n}', String(n)).replaceAll('{host}', host).trim().slice(0, 100);
}

function fakeHash(id: number, kind: string): string {
  let h = 2166136261;
  for (const c of `${id}:${kind}`) h = Math.imul(h ^ c.charCodeAt(0), 16777619);
  return (h >>> 0).toString(16).padStart(8, '0').repeat(8);
}

function invalid(): RpcError {
  return new RpcError(ErrorCode.Invalid, 'Invalid parameters');
}
