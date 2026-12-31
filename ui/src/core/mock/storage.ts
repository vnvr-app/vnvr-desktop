// Mock of storage.*: what pictures and recordings take on this computer, and
// clearing pictures. The amounts are made up per day; clearing takes the
// pictures off the mock's own events, plates, objects and so on, so every page
// shows what it looks like afterwards.

import { RpcError } from '../client.ts';
import { ErrorCode, PICTURE_AGES, PICTURE_KINDS, type PictureFolder, type PictureKind, type RecordingFolderCheck, type StorageClear, type StorageInfo, type StorageTotal } from '../types.ts';

const DAY = 864e5;

/** Pictures a day of each kind, bytes of one, and how many clearing keeps. */
const SEED: Record<PictureKind, { perDay: number; size: number; kept: number }> = {
  events: { perDay: 420, size: 240e3, kept: 0 },
  objects: { perDay: 3100, size: 42e3, kept: 0 },
  plates: { perDay: 1900, size: 61e3, kept: 0 },
  violations: { perDay: 11, size: 230e3, kept: 23 },
  scan: { perDay: 34, size: 88e3, kept: 0 },
  people: { perDay: 9, size: 21e3, kept: 4 },
};
const DAYS = 30;
/** \\\\server\\share, or a mounted network drive. */
const NETWORK = /^\\\\|^\/Volumes\/|^\/mnt\//;

interface Hooks {
  later: (ms: number, fn: () => void) => void;
  /** Milliseconds that slow work takes here (0 in tests). */
  slow: number;
  /** Takes the pictures of a kind, made before a time, off their records. */
  clear: (kind: PictureKind, before: number) => void;
  record: (detail: Record<string, unknown>) => void;
}

export class MockStorage {
  now = () => Date.now();
  /** Recordings go to another disk (demo of the second bar). */
  secondDisk = false;
  private measuredAt = 0;
  private measuring = false;
  private clearing: StorageClear | undefined;
  private cleared: StorageClear | undefined;
  /** Pictures of a kind made before this are gone. */
  readonly goneBefore: Partial<Record<PictureKind, number>> = {};

  constructor(private h: Hooks) {}

  private dir = '';
  private folder(): PictureFolder {
    const defaultDir = '/Users/demo/Library/Application Support/VNVR';
    const network = NETWORK.test(this.dir);
    return { dir: this.dir, defaultDir, inUse: this.dir ? `${this.dir}/VNVR-pictures-1a2b3c4d` : defaultDir, network, ...(network ? { free: 5.2e12, total: 8e12 } : { free: 312e9, total: 1000e9 }) };
  }
  private check(dir: string): RecordingFolderCheck {
    if (!NETWORK.test(dir) && !dir.startsWith('/')) throw new RpcError(ErrorCode.Invalid, 'This folder cannot be used for pictures. Choose another folder.');
    const network = NETWORK.test(dir);
    return { dir, network, ...(network ? { free: 5.2e12, total: 8e12, speed: 62e6 } : { free: 312e9, total: 1000e9, speed: 900e6 }) };
  }

  readonly handlers = {
    'storage.folder.get': (): PictureFolder => this.folder(),
    'storage.folder.check': (p: { dir: string }): RecordingFolderCheck => this.check(p.dir),
    'storage.folder.set': (p: { dir: string }): PictureFolder => {
      if (p.dir) this.check(p.dir);
      this.dir = p.dir;
      return this.folder();
    },
    'storage.get': (p: { refresh?: boolean }): StorageInfo => {
      if (!this.clearing && !this.measuring && (p?.refresh || this.now() - this.measuredAt > 60e3)) this.measure();
      return this.info();
    },
    'storage.pictures.clear': (p: { kinds: PictureKind[]; before: string }): StorageInfo => {
      const before = Date.parse(p?.before);
      if (!p?.kinds?.length || p.kinds.some((k) => !PICTURE_KINDS.includes(k)) || !(before <= this.now() + 60e3)) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
      if (this.clearing) throw new RpcError(ErrorCode.Invalid, 'Pictures are being deleted already');
      const total = p.kinds.map((k) => this.total(k, before)).reduce(plus, zero());
      const job: StorageClear = { kinds: [...p.kinds], before: p.before, count: 0, bytes: 0, failed: 0 };
      this.clearing = job;
      const step = (i: number) => {
        job.count = Math.round((total.count * i) / 5);
        job.bytes = Math.round((total.bytes * i) / 5);
        if (i < 5) return this.h.later(this.h.slow, () => step(i + 1));
        for (const k of p.kinds) {
          this.goneBefore[k] = Math.max(before, this.goneBefore[k] ?? 0);
          this.h.clear(k, before);
        }
        this.clearing = undefined;
        this.cleared = { ...job, endedAt: new Date(this.now()).toISOString() };
        this.h.record({ kinds: p.kinds, before: p.before, count: job.count, bytes: job.bytes });
        this.measure();
      };
      this.h.later(this.h.slow, () => step(1));
      return this.info();
    },
  };

  private measure(): void {
    this.measuring = true;
    this.h.later(this.h.slow, () => {
      this.measuring = false;
      this.measuredAt = this.now();
    });
  }

  /** What clearing would delete of a kind: made before `before`, not gone yet. */
  private total(k: PictureKind, before: number): StorageTotal {
    const s = SEED[k];
    let count = 0;
    for (let d = 0; d < DAYS; d++) {
      const at = this.now() - (d + 0.5) * DAY;
      // A little more on some days than on others.
      if (at < before && at >= (this.goneBefore[k] ?? 0)) count += Math.round(s.perDay * (0.8 + ((d * 7) % 5) / 10));
    }
    return { count, bytes: count * s.size };
  }

  private info(): StorageInfo {
    const measured = !!this.measuredAt;
    return {
      measuring: this.measuring,
      ...(measured ? { measuredAt: new Date(this.measuredAt).toISOString() } : {}),
      pictures: measured
        ? PICTURE_KINDS.map((kind) => {
            const kept = { count: SEED[kind].kept, bytes: SEED[kind].kept * SEED[kind].size };
            const all = this.total(kind, this.measuredAt);
            return { kind, ...plus(all, kept), kept, ages: PICTURE_AGES.map((days) => ({ days, ...this.total(kind, this.measuredAt - days * DAY) })) };
          })
        : [],
      recordings: measured ? [{ trigger: 'continuous', count: 1290, bytes: 78.4e9 }, { trigger: 'event', count: 412, bytes: 7.6e9 }] : [],
      saved: measured ? { count: 37, bytes: 1.9e9 } : zero(),
      disk: measured ? { free: 312e9, total: 1000e9 } : { free: 0, total: 0 },
      ...(measured && this.secondDisk ? { recordingDisk: { free: 2600e9, total: 4000e9 } } : {}),
      ...(this.clearing ? { clearing: { ...this.clearing } } : {}),
      ...(this.cleared ? { cleared: { ...this.cleared } } : {}),
    };
  }
}

const zero = (): StorageTotal => ({ count: 0, bytes: 0 });
const plus = (a: StorageTotal, b: StorageTotal): StorageTotal => ({ count: a.count + b.count, bytes: a.bytes + b.bytes });
