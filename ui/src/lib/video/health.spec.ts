import { describe, expect, it } from 'vitest';
import { cure, type Health } from './health.ts';

const ok: Health = { live: true, paused: false, time: 10, buffered: { start: 0, end: 10.5 }, stillMs: 0, idleMs: 100 };

describe('cure', () => {
  it('leaves a moving picture alone', () => expect(cure(ok)).toBeNull());
  it('plays a video the webview paused', () => expect(cure({ ...ok, paused: true })).toBe('play'));
  it('seeks when the playhead left the buffer', () => {
    expect(cure({ ...ok, time: 14 })).toBe('seek');
    expect(cure({ ...ok, buffered: { start: 20, end: 25 } })).toBe('seek');
  });
  it('seeks when still with video waiting ahead', () => {
    expect(cure({ ...ok, buffered: { start: 0, end: 12 }, stillMs: 3000 })).toBe('seek');
    expect(cure({ ...ok, stillMs: 3000 })).toBeNull();
  });
  it('opens a live view again when nothing helps, but never a recording', () => {
    expect(cure({ ...ok, stillMs: 10_000 })).toBe('reopen');
    expect(cure({ ...ok, live: false, stillMs: 60_000 })).toBeNull();
  });
  it('waits longer for a camera that sends nothing', () => {
    expect(cure({ ...ok, stillMs: 10_000, idleMs: 9500 })).toBeNull();
    expect(cure({ ...ok, stillMs: 30_000, idleMs: 29_500 })).toBe('reopen');
  });
  it('waits longer for the first video', () => {
    expect(cure({ ...ok, buffered: null, stillMs: 15_000 })).toBeNull();
    expect(cure({ ...ok, buffered: null, stillMs: 20_000 })).toBe('reopen');
  });
});
