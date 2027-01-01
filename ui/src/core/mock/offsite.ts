// Clips and recordings on the user's own storage in the demo core
// (core/internal/offsite): made-up files, and a queue that empties itself.
import { RpcError } from '../client.ts';
import { ErrorCode } from '../types.ts';
import type { BackupDrive, Notification, OffsiteCamera, OffsiteConfig, OffsiteEstimate, OffsiteFile, OffsiteInfo, OffsiteQuery, OffsiteStatus } from '../types.ts';

const LABELS = ['person', 'vehicle', 'violation', 'intrusion', 'person,vehicle', 'tamper'];
const MBPS4 = 500_000; // bytes a second

interface Host {
  emit: (n: Notification) => void;
  cameras: () => OffsiteCamera[];
  clouds: () => BackupDrive[];
  video: string;
  now?: () => number;
}

export class MockOffsite {
  config: OffsiteConfig = { enabled: false, drive: '', groups: ['alerts', 'incidents', 'events'], everyday: false, cameras: [], schedule: '', keepDays: 30, maxGB: 0, limitMbps: 10, encrypt: false };
  password = '';
  files: OffsiteFile[] = [];
  waiting = 0;
  private others = false;
  constructor(private h: Host) {}

  private now() {
    return this.h.now?.() ?? Date.now();
  }
  private drive() {
    return this.h.clouds().find((c) => c.kind === this.config.drive && c.connected);
  }

  status(): OffsiteStatus {
    const mine = this.files.filter((f) => f.mine);
    const st: OffsiteStatus = { state: 'off', waiting: 0, failed: 0, missing: 0, sent: mine.length, sentBytes: mine.reduce((n, f) => n + f.size, 0), sending: [], lastAt: mine[0]?.end };
    if (!this.config.enabled) return st;
    if (!this.drive()) return { ...st, state: 'reconnect' };
    return { ...st, state: this.waiting ? 'sending' : 'idle', waiting: this.waiting, account: this.drive()!.account, space: { used: 62e9, total: 200e9 },
      sending: this.waiting ? [{ id: 1, camera: this.h.cameras()[0]?.name ?? '', kind: 'clip', start: new Date(this.now() - 60e3).toISOString(), done: 9e6, size: 15e6 }] : [] };
  }

  private info(): OffsiteInfo {
    return structuredClone({ config: this.config, hasPassword: !!this.password, status: this.status(), cameras: this.h.cameras() });
  }
  private changed() {
    this.h.emit({ method: 'offsite.status', params: this.status() });
  }

  /** Files as after some days of use. */
  private fill() {
    const cams = this.h.cameras();
    if (this.files.length || !cams.length) return;
    for (let i = 0; i < 60; i++) {
      const c = cams[(i * 7) % cams.length];
      const start = this.now() - 9 * 60e3 - i * 47 * 60e3;
      const secs = 15 + ((i * 13) % 45);
      this.files.push({ id: i + 10, kind: 'clip', deviceId: c.deviceId, channel: c.channel, camera: c.name, label: LABELS[i % LABELS.length], start: new Date(start).toISOString(),
        end: new Date(start + secs * 1000).toISOString(), path: `demo-mac-1a2b3c4d/${c.name}/clip-${i}.mp4`, size: secs * MBPS4, encrypted: this.config.encrypt, computer: 'demo-mac', mine: true, locked: false });
    }
  }

  estimate(c: OffsiteConfig): OffsiteEstimate {
    const cams = this.h.cameras().filter((x) => !c.cameras.length || c.cameras.some((y) => y.deviceId === x.deviceId && y.channel === x.channel));
    const hours = c.schedule ? [...c.schedule].filter((x) => x === 'c').length / 168 : 1;
    const minutes = (c.groups.includes('alerts') ? 5 : 0) + (c.groups.includes('incidents') ? 1 : 0) + (c.groups.includes('events') ? 24 : 0) + (c.groups.includes('motion') ? 180 : 0);
    const clipsPerDay = cams.length * minutes * 60 * MBPS4 * hours;
    const everydayPerDay = c.everyday ? cams.length * 86400 * MBPS4 * hours : 0;
    const day = clipsPerDay + everydayPerDay;
    let total = c.keepDays ? day * c.keepDays : 0;
    if (c.maxGB && (!total || total > c.maxGB * 1e9)) total = c.maxGB * 1e9;
    const old = c.keepDays ? this.files.filter((f) => f.mine && Date.parse(f.end) < this.now() - c.keepDays * 86400e3) : [];
    return { clipsPerDay, everydayPerDay, total, mbps: (day * 8) / 86400 / 1e6, guessed: !cams.some((x) => x.recorded), cameras: cams.length, removes: old.length,
      removeBytes: old.reduce((n, f) => n + f.size, 0), space: this.h.clouds().some((d) => d.kind === c.drive && d.connected) ? { used: 62e9, total: 200e9 } : undefined };
  }

  readonly handlers: Record<string, (p: any) => unknown> = {
    'offsite.get': () => this.info(),
    'offsite.set': (p: { config: OffsiteConfig; password?: string }) => {
      const c = p?.config;
      const bad = (m: string) => new RpcError(ErrorCode.Invalid, m);
      if (!c || (c.schedule && !/^[c-]{168}$/.test(c.schedule)) || c.keepDays < 0 || c.maxGB < 0 || c.limitMbps < 0) throw bad('Invalid parameters');
      if (c.enabled && !this.h.clouds().some((d) => d.kind === c.drive && d.connected)) throw bad('Sign in to the drive again');
      if (c.enabled && ((!c.groups.length && !c.everyday) || (c.schedule && !c.schedule.includes('c')))) throw bad('Choose what to send and when');
      if (p.password !== undefined && [...p.password].length < 8) throw bad('Set a password of at least 8 characters for the encryption');
      if (c.enabled && c.encrypt && !this.password && p.password === undefined) throw bad('Set a password of at least 8 characters for the encryption');
      if (p.password !== undefined) this.password = p.password;
      const started = c.enabled && !this.config.enabled;
      this.config = structuredClone(c);
      if (started) {
        this.waiting = 2;
        setTimeout(() => { this.waiting = 0; this.fill(); this.changed(); }, 4000);
      }
      return this.info();
    },
    'offsite.estimate': (p: { config: OffsiteConfig }) => this.estimate(p.config),
    'offsite.retry': () => this.info(),
    'offsite.scan': () => {
      this.fill();
      let added = 0;
      if (!this.others) {
        this.others = true;
        for (let i = 0; i < 4; i++) {
          const start = this.now() - 3 * 86400e3 - i * 3600e3;
          this.files.push({ id: 900 + i, kind: 'clip', deviceId: '', channel: 0, camera: '', label: '', start: new Date(start).toISOString(), end: new Date(start + 1000).toISOString(),
            path: `may-cu-99887766/encrypted/${i}.mp4.age`, size: 9e6, encrypted: true, computer: 'may-cu', mine: false, locked: true });
          added++;
        }
      }
      return { added };
    },
    'offsite.unlock': (p: { password: string }) => {
      if (p.password.length < 8) throw new RpcError(ErrorCode.Invalid, 'This password does not open the files on this storage');
      for (const f of this.files) if (f.locked) Object.assign(f, { locked: false, camera: 'Kho hàng', label: 'person', end: new Date(Date.parse(f.start) + 20e3).toISOString() });
      return { opened: 1 };
    },
    'offsite.files': (q: OffsiteQuery) => {
      if (!this.h.clouds().some((d) => d.kind === this.config.drive && d.connected)) throw new RpcError(ErrorCode.Invalid, 'Sign in to the drive again');
      const l = this.files.filter((f) => (!q.from || f.start >= q.from) && (!q.to || f.start < q.to) && (!q.deviceId || (f.deviceId === q.deviceId && f.channel === q.channel)) && (!q.kind || f.kind === q.kind));
      return { files: structuredClone(l.sort((a, b) => b.start.localeCompare(a.start)).slice(0, q.limit ?? 1000)) };
    },
    'offsite.open': (p: { id: number }) => {
      const f = this.files.find((x) => x.id === p.id);
      if (!f) throw new RpcError(ErrorCode.NotFound, 'The file is no longer on the storage');
      if (f.locked) throw new RpcError(ErrorCode.Invalid, 'This file is encrypted. Enter the password of the computer that sent it.');
      return { url: this.h.video || 'about:blank', mime: 'video/mp4' };
    },
    'offsite.save': () => ({ path: '/Users/demo/Movies/VNVR/clip.mp4' }),
    'offsite.delete': (p: { ids: number[] }) => {
      if (this.files.some((f) => p.ids.includes(f.id) && !f.mine)) throw new RpcError(ErrorCode.Invalid, 'Another computer sent this file. Delete it there, or on the storage itself.');
      const before = this.files.length;
      this.files = this.files.filter((f) => !p.ids.includes(f.id));
      return { deleted: before - this.files.length };
    },
  };
}
