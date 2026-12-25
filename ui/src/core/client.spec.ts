import { describe, expect, it, vi } from 'vitest';
import { CoreClient, RpcError, type Transport } from './client.ts';
import { ErrorCode, type Notification } from './types.ts';

function fakeTransport(handler: (method: string, params: unknown) => unknown) {
  const listeners = new Set<(n: Notification) => void>();
  const calls: [string, unknown][] = [];
  const transport: Transport = {
    async call(method, params) {
      calls.push([method, params]);
      return handler(method, params);
    },
    subscribe(fn) {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
  };
  return { transport, calls, emit: (n: Notification) => listeners.forEach((l) => l(n)) };
}

describe('CoreClient', () => {
  it('sends method names and params from the contract', async () => {
    const f = fakeTransport((m) => {
      switch (m) {
        case 'devices.list':
          return { devices: [] };
        case 'live.open':
          return { trackId: 't1', webrtcUrl: 'http://127.0.0.1:1/w', mseUrl: 'ws://127.0.0.1:1/m', token: 'x', expiresAt: '', codec: 'h264' };
        default:
          return {};
      }
    });
    const c = new CoreClient(f.transport);
    await c.listDevices();
    await c.openLive({ deviceId: 'd1', channel: 3, stream: 'sub' });
    await c.closeLive('t1');
    await c.removeDevice('d1');
    await c.setSetting('ui.theme', 'dark');
    await c.setAISettings('d1', 2, true);
    expect(f.calls).toEqual([
      ['devices.list', {}],
      ['live.open', { deviceId: 'd1', channel: 3, stream: 'sub' }],
      ['live.close', { trackId: 't1' }],
      ['devices.remove', { deviceId: 'd1' }],
      ['settings.set', { key: 'ui.theme', value: 'dark' }],
      ['ai.settings.set', { deviceId: 'd1', channel: 2, enabled: true }],
    ]);
  });

  it('sends PTZ commands with speeds clamped to -1..1', async () => {
    const f = fakeTransport(() => ({}));
    const c = new CoreClient(f.transport);
    await c.ptzMove({ deviceId: 'd1', channel: 2, pan: 3, tilt: -0.5, zoom: Number.NaN });
    await c.ptzStop('d1', 2);
    await c.ptzPreset('d1', 2, 4);
    expect(f.calls).toEqual([
      ['ptz.move', { deviceId: 'd1', channel: 2, pan: 1, tilt: -0.5, zoom: 0 }],
      ['ptz.stop', { deviceId: 'd1', channel: 2 }],
      ['ptz.preset.goto', { deviceId: 'd1', channel: 2, preset: 4 }],
    ]);
  });

  it('drops empty optional fields when adding a device', async () => {
    const f = fakeTransport(() => ({ device: { id: 'x' } }));
    await new CoreClient(f.transport).addDevice({ host: '192.168.1.5', username: 'admin', password: 'p', name: '', port: undefined });
    expect(f.calls[0]).toEqual(['devices.add', { host: '192.168.1.5', username: 'admin', password: 'p' }]);
  });

  it('caps the scan timeout at 10 s', async () => {
    const f = fakeTransport(() => ({ found: [] }));
    const c = new CoreClient(f.transport);
    await c.scan(60000);
    await c.scan();
    expect(f.calls).toEqual([
      ['discovery.scan', { timeoutMs: 10000 }],
      ['discovery.scan', {}],
    ]);
  });

  it('turns transport errors into RpcError with code and message', async () => {
    const c = new CoreClient(
      fakeTransport(() => {
        throw { code: 1101, message: 'Wrong password.' };
      }).transport,
    );
    await expect(c.listDevices()).rejects.toMatchObject({ name: 'RpcError', code: 1101, message: 'Wrong password.' });
    const down = new CoreClient(
      fakeTransport(() => {
        throw new Error('pipe closed');
      }).transport,
    );
    await expect(down.listDevices()).rejects.toMatchObject({ code: ErrorCode.CoreUnavailable });
  });

  it('reads a missing setting as null', async () => {
    const values: Record<string, unknown> = { a: { value: 'x' }, b: { value: '' } };
    const c = new CoreClient(
      fakeTransport((_m, p) => {
        const key = (p as { key: string }).key;
        if (key in values) return values[key];
        throw new RpcError(ErrorCode.NotFound, 'Not found.');
      }).transport,
    );
    expect(await c.getSetting('a')).toBe('x');
    expect(await c.getSetting('b')).toBeNull();
    expect(await c.getSetting('c')).toBeNull();
  });

  it('routes notifications by method', () => {
    const f = fakeTransport(() => ({}));
    const c = new CoreClient(f.transport);
    const changed = vi.fn();
    const state = vi.fn();
    c.onDevicesChanged(changed);
    const off = c.onStreamState(state);
    f.emit({ method: 'devices.changed' });
    f.emit({ method: 'stream.state', params: { trackId: 't1', state: 'reconnecting' } });
    off();
    f.emit({ method: 'stream.state', params: { trackId: 't1', state: 'playing' } });
    expect(changed).toHaveBeenCalledTimes(1);
    expect(state).toHaveBeenCalledExactlyOnceWith({ trackId: 't1', state: 'reconnecting' });
  });

  it('sends the AI page methods and reads an AI status back', async () => {
    const st = { state: 'running', detector: { id: 'builtin', kind: 'builtin', name: 'n', classes: [] }, channels: [], recommendedMax: 4 };
    const f = fakeTransport((m) => (m === 'ai.status' || m === 'ai.detectors.select' ? st : {}));
    const c = new CoreClient(f.transport);
    // A core answering {} to setMany is asked for the status.
    expect(await c.aiSetMany([{ deviceId: 'd1', channel: 1, enabled: true }])).toEqual(st);
    expect(await c.aiSelectDetector('lab-gpu')).toEqual(st);
    await c.aiAddHttp({ name: 'GPU', url: 'http://192.168.1.5/', classes: {} });
    await c.listEvents({ source: 'ai', from: 'a', to: 'b', limit: 24 });
    expect(f.calls).toEqual([
      ['ai.settings.setMany', { items: [{ deviceId: 'd1', channel: 1, enabled: true }] }],
      ['ai.status', {}],
      ['ai.detectors.select', { id: 'lab-gpu' }],
      ['ai.detectors.addHttp', { name: 'GPU', url: 'http://192.168.1.5/' }],
      ['events.list', { source: 'ai', from: 'a', to: 'b', limit: 24 }],
    ]);
    const seen = vi.fn();
    c.onAIStatus(seen);
    f.emit({ method: 'ai.status', params: st as never });
    expect(seen).toHaveBeenCalledOnce();
  });

  it('keeps the placeholders of an error message', () => {
    const e = RpcError.from({ code: ErrorCode.Invalid, message: 'The model did not load: {error}', data: { error: 'bad shape', nested: { x: 1 } } });
    expect(e.data).toEqual({ error: 'bad shape' });
    expect(RpcError.from({ code: 1, message: 'm' }).data).toBeUndefined();
  });
});
