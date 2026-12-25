// Scheduled backups in the demo core (core/internal/backup): the setup,
// a fake drive folder, runs that add files, and a restore that "restarts".
import { RpcError } from '../client.ts';
import { ErrorCode } from '../types.ts';
import type { BackupConfig, BackupFile, BackupInfo, BackupManifest, BackupStatus, Notification } from '../types.ts';

const DRIVE = '/Users/demo/Library/CloudStorage/GoogleDrive-demo@example.com/My Drive';

export class MockBackup {
  config: BackupConfig = { enabled: false, folder: '', schedule: 'daily', time: '02:30', weekday: 0, keep: 14, pictures: false };
  passphrase = '';
  status: BackupStatus = { running: false, lastOk: false };
  files: BackupFile[] = [];
  now = () => Date.now();
  constructor(private h: { emit: (n: Notification) => void; devices: () => number }) {}

  private info(): BackupInfo {
    const locations = [
      { kind: 'google-drive', name: 'Google Drive (demo@example.com)', root: DRIVE, path: `${DRIVE}/VNVR Backups` },
      { kind: 'onedrive', name: 'OneDrive (Personal)', root: '/Users/demo/Library/CloudStorage/OneDrive-Personal', path: '/Users/demo/Library/CloudStorage/OneDrive-Personal/VNVR Backups' },
      { kind: 'icloud', name: 'iCloud Drive', root: '/Users/demo/Library/Mobile Documents/com~apple~CloudDocs', path: '/Users/demo/Library/Mobile Documents/com~apple~CloudDocs/VNVR Backups' },
    ];
    const kind = locations.find((l) => this.config.folder.startsWith(l.root))?.kind ?? '';
    return structuredClone({ config: this.config, hasPassphrase: !!this.passphrase, status: this.status, kind, locations,
      files: this.files.filter((f) => f.path.startsWith(this.config.folder + '/')), machine: 'demo-mac' });
  }

  private next(from: number): string {
    const [h, m] = this.config.time.split(':').map(Number);
    const d = new Date(from);
    d.setHours(h, m, 0, 0);
    for (let i = 0; i < 8 && (d.getTime() <= from || (this.config.schedule === 'weekly' && d.getDay() !== this.config.weekday)); i++) d.setDate(d.getDate() + 1);
    return d.toISOString();
  }

  readonly handlers: Record<string, (p: any) => unknown> = {
    'backup.get': () => this.info(),
    'backup.set': (p: { config: BackupConfig; passphrase?: string }) => {
      const c = p?.config;
      if (!c || !['daily', 'weekly'].includes(c.schedule) || !/^([01]\d|2[0-3]):[0-5]\d$/.test(c.time) || c.keep < 1 || c.keep > 90) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
      if (p.passphrase !== undefined && [...p.passphrase].length < 8) throw new RpcError(ErrorCode.Invalid, 'The passphrase needs at least 8 characters');
      if (c.enabled && !c.folder) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
      if (c.folder && !c.folder.startsWith('/')) throw new RpcError(ErrorCode.Invalid, 'VNVR cannot write to this folder');
      if (c.enabled && !this.passphrase && p.passphrase === undefined) throw new RpcError(ErrorCode.Invalid, 'Set a backup passphrase first');
      if (p.passphrase !== undefined) this.passphrase = p.passphrase;
      this.config = { ...c };
      this.status.nextAt = c.enabled ? this.next(this.now()) : undefined;
      return this.info();
    },
    'backup.run': async () => {
      if (!this.config.folder) throw new RpcError(ErrorCode.Invalid, 'VNVR cannot write to this folder');
      if (!this.passphrase) throw new RpcError(ErrorCode.Invalid, 'Set a backup passphrase first');
      this.status.running = true;
      this.h.emit({ method: 'backup.status', params: this.info() });
      await new Promise((r) => setTimeout(r, 900));
      const now = new Date(this.now());
      const stamp = now.toISOString().replace(/[-:]/g, '').replace('T', '-').slice(0, 15);
      const name = `vnvr-backup-demo-mac-${stamp}.vnvrbak`;
      const size = (this.config.pictures ? 48 : 3.2) * 1e6 + Math.round(Math.random() * 2e5);
      this.files.unshift({ name, path: `${this.config.folder}/${name}`, size, modified: now.toISOString() });
      const mine = this.files.filter((f) => f.path.startsWith(this.config.folder + '/'));
      for (const old of mine.slice(this.config.keep)) this.files = this.files.filter((f) => f !== old);
      Object.assign(this.status, { running: false, lastAt: now.toISOString(), lastOk: true, lastError: undefined, lastPath: `${this.config.folder}/${name}`, lastSize: size,
        lastSuccessAt: now.toISOString(), failures: 0, nextAt: this.config.enabled ? this.next(this.now()) : undefined });
      const info = this.info();
      this.h.emit({ method: 'backup.status', params: info });
      return info;
    },
    'backup.inspect': (p: { path: string; passphrase: string }) => {
      if (!p?.path?.endsWith('.vnvrbak')) throw new RpcError(ErrorCode.Invalid, 'Pick a VNVR backup file (.vnvrbak)');
      if (p.passphrase !== this.passphrase) throw new RpcError(ErrorCode.Invalid, 'The passphrase does not open this backup');
      const f = this.files.find((x) => x.path === p.path);
      const m: BackupManifest = { format: 1, app: 'VNVR', version: '0.1.0', schema: 17, created: f?.modified ?? new Date(this.now()).toISOString(),
        machine: 'demo-mac', pictures: this.config.pictures, devices: this.h.devices(), secrets: this.h.devices() + 1, dbSize: 3.1e6, files: this.config.pictures ? 412 : 0 };
      return { manifest: m, size: f?.size ?? 3.2e6 };
    },
    'backup.restore': (p: { path: string; passphrase: string }) => {
      const r = this.handlers['backup.inspect'](p) as { manifest: BackupManifest };
      return { pending: { manifest: r.manifest, from: p.path, safety: '/Users/demo/Library/Application Support/VNVR/backups/vnvr-before-restore-demo.vnvrbak', at: new Date(this.now()).toISOString() } };
    },
  };
}
