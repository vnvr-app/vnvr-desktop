import { describe, expect, it, vi } from 'vitest';
import { openSocket, resolveSocketUrl, setMseSocketFactory } from './mse.ts';

describe('resolveSocketUrl', () => {
  it('resolves relative paths using wss on https and ws on http', () => {
    expect(resolveSocketUrl('/media/mse/abc?token=1', { protocol: 'https:', host: '192.168.1.50:8480' })).toBe(
      'wss://192.168.1.50:8480/media/mse/abc?token=1',
    );
    expect(resolveSocketUrl('/media/mse/abc', { protocol: 'http:', host: 'tv.local:8480' })).toBe(
      'ws://tv.local:8480/media/mse/abc',
    );
  });

  it('leaves absolute URLs unchanged', () => {
    expect(resolveSocketUrl('ws://127.0.0.1:1234/mse/x', { protocol: 'https:', host: 'example.com' })).toBe(
      'ws://127.0.0.1:1234/mse/x',
    );
  });

  it('passes resolved URL through openSocket', () => {
    const prev = (globalThis as { location?: unknown }).location;
    (globalThis as { location?: unknown }).location = { protocol: 'https:', host: 'cam.lan:8480' };
    const factory = vi.fn(() => ({ binaryType: 'arraybuffer', onopen: null, onmessage: null, onerror: null, onclose: null, send: vi.fn(), close: vi.fn() }));
    setMseSocketFactory(factory as never);
    try {
      openSocket('/media/mse/xyz?token=t1');
      expect(factory).toHaveBeenCalledWith('wss://cam.lan:8480/media/mse/xyz?token=t1');
    } finally {
      (globalThis as { location?: unknown }).location = prev;
    }
  });
});
