import { describe, expect, it } from 'vitest';
import { MockStorage } from './storage.ts';
import { amount, clearBefore, diskParts, sum, toClear } from '../../lib/storage.ts';
import type { PictureKind } from '../types.ts';

describe('storage', () => {
  const now = Date.parse('2026-12-28T09:00:00Z');
  function make() {
    const cleared: [PictureKind, number][] = [];
    const records: Record<string, unknown>[] = [];
    const s = new MockStorage({ later: (_, fn) => fn(), slow: 0, clear: (k, b) => cleared.push([k, b]), record: (d) => records.push(d) });
    s.now = () => now;
    return { s, cleared, records, get: () => s.handlers['storage.get']({}) };
  }

  it('says before clearing exactly what goes', () => {
    const { s, cleared, records, get } = make();
    get();
    const info = get();
    const want = toClear(info.pictures, ['events', 'violations'], 7);
    expect(want.count).toBeGreaterThan(0);
    expect(want.count).toBeLessThan(toClear(info.pictures, ['events', 'violations'], 0).count);

    const before = clearBefore(info, 7);
    expect(before).toBe('2026-12-21T09:00:00.000Z');
    s.handlers['storage.pictures.clear']({ kinds: ['events', 'violations'], before });
    const after = get();
    expect(after.cleared).toMatchObject({ count: want.count, bytes: want.bytes, failed: 0 });
    expect(cleared.map(([k]) => k)).toEqual(['events', 'violations']);
    expect(records).toHaveLength(1);
    expect(toClear(after.pictures, ['events', 'violations'], 7).count).toBe(0);
    // Other kinds and recordings are as they were.
    expect(after.pictures.find((u) => u.kind === 'plates')).toEqual(info.pictures.find((u) => u.kind === 'plates'));
    expect(after.recordings).toEqual(info.recordings);
  });

  it('keeps the pictures of confirmed violations when all are cleared', () => {
    const { s, get } = make();
    get();
    s.handlers['storage.pictures.clear']({ kinds: ['violations'], before: clearBefore(get(), 0) });
    const v = get().pictures.find((u) => u.kind === 'violations')!;
    expect(v.count).toBe(v.kept.count);
    expect(v.count).toBeGreaterThan(0);
  });

  it('refuses unknown kinds and a time to come', () => {
    const { s } = make();
    expect(() => s.handlers['storage.pictures.clear']({ kinds: ['faces' as PictureKind], before: new Date(now).toISOString() })).toThrow();
    expect(() => s.handlers['storage.pictures.clear']({ kinds: [], before: new Date(now).toISOString() })).toThrow();
    expect(() => s.handlers['storage.pictures.clear']({ kinds: ['events'], before: new Date(now + 864e5).toISOString() })).toThrow();
  });

  it('splits the disk, and shows a second one when recordings are elsewhere', () => {
    const { s, get } = make();
    get();
    const info = get();
    const one = diskParts(info);
    expect(one.recording).toBeUndefined();
    expect(one.main.map((p) => p.id)).toEqual(['pictures', 'recordings', 'saved', 'other']);
    expect(sum(one.main.map((p) => ({ count: 0, bytes: p.bytes }))).bytes).toBeCloseTo(info.disk.total - info.disk.free, -3);
    s.secondDisk = true;
    const two = diskParts(get());
    expect(two.main.some((p) => p.id === 'recordings')).toBe(false);
    expect(two.recording!.map((p) => p.id)).toEqual(['recordings', 'other']);
  });

  it('names an empty kind', () => {
    expect(amount({ count: 0, bytes: 0 })).toBe('No pictures');
  });

  it('moves the picture folder and back', () => {
    const { s } = make();
    const h = s.handlers;
    expect(h['storage.folder.get']()).toMatchObject({ dir: '', inUse: h['storage.folder.get']().defaultDir });
    expect(h['storage.folder.check']({ dir: '\\\\nas\\cam' }).network).toBe(true);
    expect(h['storage.folder.get']().dir).toBe('');
    expect(h['storage.folder.set']({ dir: '/Volumes/nas' })).toMatchObject({ dir: '/Volumes/nas', network: true });
    expect(() => h['storage.folder.set']({ dir: 'x' })).toThrow();
    expect(h['storage.folder.set']({ dir: '' }).dir).toBe('');
  });
});
