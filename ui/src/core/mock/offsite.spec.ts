import { describe, expect, it } from 'vitest';
import { MockOffsite } from './offsite.ts';
import type { BackupDrive, OffsiteFile, OffsiteInfo } from '../types.ts';

describe('mock recordings on a storage', () => {
  const cams = [{ deviceId: 'd1', channel: 1, name: 'Cổng', recorded: true }];
  const make = (connected = true) => {
    const drive: BackupDrive = { kind: 's3', available: true, connected, account: 'demo' };
    return new MockOffsite({ emit: () => {}, cameras: () => cams, clouds: () => [drive], video: '' });
  };
  const get = (o: MockOffsite) => o.handlers['offsite.get']({}) as OffsiteInfo;

  it('is off and not encrypted until the person says otherwise', () => {
    const c = get(make()).config;
    expect(c.enabled).toBe(false);
    expect(c.encrypt).toBe(false);
    expect(c.everyday).toBe(false);
  });

  it('needs a storage, something to send, and a password to encrypt', () => {
    const o = make();
    const c = { ...get(o).config, enabled: true, drive: 's3' as const };
    expect(() => make(false).handlers['offsite.set']({ config: c })).toThrow('Sign in');
    expect(() => o.handlers['offsite.set']({ config: { ...c, groups: [] } })).toThrow('Choose what');
    expect(() => o.handlers['offsite.set']({ config: { ...c, encrypt: true } })).toThrow('at least 8');
    const after = o.handlers['offsite.set']({ config: { ...c, encrypt: true }, password: 'mật khẩu dài' }) as OffsiteInfo;
    expect(after.hasPassword).toBe(true);
    expect(after.status.state).toBe('sending');
  });

  it('works out the space and never deletes another computer’s files', () => {
    const o = make();
    o.config.drive = 's3';
    const e = o.estimate({ ...o.config, keepDays: 30 });
    expect(e.total).toBe(e.clipsPerDay * 30);
    expect(o.estimate({ ...o.config, maxGB: 1 }).total).toBe(1e9);
    o.handlers['offsite.scan']({});
    const { files } = o.handlers['offsite.files']({}) as { files: OffsiteFile[] };
    const other = files.find((f) => !f.mine)!;
    expect(other.locked).toBe(true);
    expect(() => o.handlers['offsite.delete']({ ids: [other.id] })).toThrow('Another computer');
  });
});
