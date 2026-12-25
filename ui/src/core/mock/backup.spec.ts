import { describe, expect, it } from 'vitest';
import { MockBackup } from './backup.ts';
import type { BackupInfo } from '../types.ts';

describe('mock backups', () => {
  const make = () => new MockBackup({ emit: () => {}, devices: () => 3 });

  it('needs a passphrase of 8 characters before it turns on', () => {
    const b = make();
    const info = b.handlers['backup.get']({}) as BackupInfo;
    const folder = info.locations[0].path;
    const cfg = { ...info.config, enabled: true, folder };
    expect(() => b.handlers['backup.set']({ config: cfg })).toThrow('Set a backup passphrase first');
    expect(() => b.handlers['backup.set']({ config: cfg, passphrase: 'short' })).toThrow('at least 8');
    const after = b.handlers['backup.set']({ config: cfg, passphrase: 'mật khẩu dài' }) as BackupInfo;
    expect(after.hasPassphrase).toBe(true);
    expect(after.kind).toBe('google-drive');
    expect(after.status.nextAt).toBeTruthy();
  });

  it('keeps only the chosen number of backups and checks the passphrase on restore', async () => {
    const b = make();
    const info = b.handlers['backup.get']({}) as BackupInfo;
    b.handlers['backup.set']({ config: { ...info.config, enabled: true, folder: info.locations[0].path, keep: 2 }, passphrase: '12345678' });
    let t = Date.parse('2026-12-21T02:30:00Z');
    b.now = () => (t += 86_400_000);
    for (let i = 0; i < 3; i++) await b.handlers['backup.run']({});
    const got = b.handlers['backup.get']({}) as BackupInfo;
    expect(got.files).toHaveLength(2);
    expect(got.status.lastOk).toBe(true);
    expect(() => b.handlers['backup.inspect']({ path: got.files[0].path, passphrase: 'wrong-one' })).toThrow('does not open');
    const r = b.handlers['backup.restore']({ path: got.files[0].path, passphrase: '12345678' }) as { pending: { manifest: { devices: number } } };
    expect(r.pending.manifest.devices).toBe(3);
  });
});
