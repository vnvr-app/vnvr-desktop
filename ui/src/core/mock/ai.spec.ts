import { afterEach, describe, expect, it } from 'vitest';
import { CoreClient, RpcError } from '../client.ts';
import { ErrorCode, type AIStatus } from '../types.ts';
import { MockCore } from './index.ts';

let mock: MockCore;
function setup(aiDemo = true) {
  mock = new MockCore({ videoUrl: '/test.mp4', aiDemo });
  return new CoreClient(mock);
}
afterEach(() => mock?.dispose());

const next = (c: CoreClient, ok: (s: AIStatus) => boolean) =>
  new Promise<AIStatus>((resolve) => {
    const off = c.onAIStatus((s) => {
      if (ok(s)) {
        off();
        resolve(s);
      }
    });
  });

describe('MockCore AI page', () => {
  it('reports the demo: built-in model running on four channels, one offline', async () => {
    const c = setup();
    const s = await c.aiStatus();
    expect(s).toMatchObject({ state: 'running', provider: 'cpu', recommendedMax: 4, detector: { id: 'builtin', kind: 'builtin' } });
    const on = s.channels.filter((x) => x.enabled);
    expect(on).toHaveLength(4);
    expect(on.filter((x) => x.running).every((x) => x.fps! > 0 && x.detectMs! > 0)).toBe(true);
    expect(on.find((x) => x.channel === 9)).toMatchObject({ running: false, error: 'No video from the camera' });
    // Remote cameras are not listed.
    expect(s.channels.every((x) => !x.deviceId.startsWith('r-'))).toBe(true);
  });

  it('starts with AI off and no files without the demo, and downloads them on the first switch', async () => {
    const c = setup(false);
    expect((await c.aiStatus()).state).toBe('missing');
    const s = await c.aiSetMany([{ deviceId: 'dwh01', channel: 1, enabled: true }, { deviceId: 'dwh01', channel: 2, enabled: true }]);
    expect(s.state).toBe('downloading');
    expect(s.download?.state).toBe('downloading');
    const running = await next(c, (x) => x.state === 'running');
    expect(running.channels.filter((x) => x.enabled)).toHaveLength(2);
    // The per-channel switch sees the same state.
    expect((await c.getAISettings('dwh01', 2)).enabled).toBe(true);
    await expect(c.aiSetMany([{ deviceId: 'nope', channel: 1, enabled: true }])).rejects.toMatchObject({ code: ErrorCode.NotFound });
    await expect(c.aiSetMany(Array.from({ length: 257 }, () => ({ deviceId: 'dwh01', channel: 1, enabled: true })))).rejects.toMatchObject({ code: ErrorCode.Invalid });
  }, 10_000);

  it('removes the AI files only while every channel is off', async () => {
    const c = setup();
    await expect(c.aiRemoveFiles()).rejects.toMatchObject({ code: ErrorCode.Invalid, message: 'Turn AI off on every camera first.' });
    const items = (await c.aiStatus()).channels.filter((x) => x.enabled).map((x) => ({ ...x, enabled: false }));
    expect((await c.aiSetMany(items)).state).toBe('off');
    expect((await c.aiRemoveFiles()).state).toBe('missing');
  });

  it('lists, adds, tests, selects and removes detectors', async () => {
    const c = setup();
    const list = await c.aiDetectors();
    expect(list.active).toBe('builtin');
    expect(list.detectors.map((d) => d.kind)).toEqual(['builtin', 'pack', 'http']);
    expect(list.detectors[1]).toMatchObject({ name: 'Helmet detector', license: 'AGPL-3.0', classes: ['person', 'helmet', 'no-helmet'] });

    await expect(c.aiAddPack('/Users/demo/Models/bad')).rejects.toMatchObject({ code: ErrorCode.Invalid });
    await expect(c.aiAddPack('/Users/demo/Models/missing')).rejects.toMatchObject({ code: ErrorCode.NotFound });
    const pack = await c.aiAddPack('/Users/demo/Models/fire-smoke/');
    expect(pack).toMatchObject({ id: 'fire-smoke', kind: 'pack', classes: ['fire', 'smoke'] });
    await expect(c.aiAddPack('/Users/demo/Models/fire-smoke')).rejects.toBeInstanceOf(RpcError);

    await expect(c.aiAddHttp({ name: 'Cloud', url: 'http://8.8.8.8/v1/vision/detection' })).rejects.toMatchObject({ code: ErrorCode.Invalid });
    await expect(c.aiAddHttp({ name: 'X', url: 'http://192.168.1.60/', classes: { a: 'Bad Class' } })).rejects.toMatchObject({ code: ErrorCode.Invalid });
    const down = await c.aiAddHttp({ name: 'Down', url: 'http://192.168.1.66:32168/' }).catch((e: RpcError) => e);
    expect(down).toBeInstanceOf(RpcError);
    expect((down as RpcError).data?.error).toContain('192.168.1.66');
    const http = await c.aiAddHttp({ name: 'Shed PC', url: 'http://192.168.1.70:5000/v1/vision/detection', classes: { hardhat: 'helmet', person: 'person' }, minConfidence: 0.5, timeoutMs: 1500 });
    expect(http).toMatchObject({ id: 'shed-pc', kind: 'http', classes: ['helmet', 'person'] });
    expect(await c.aiTestDetector(http.id)).toMatchObject({ ok: true });

    // Switching restarts the detector: starting, then running.
    const sel = await c.aiSelectDetector('lab-gpu');
    expect(sel).toMatchObject({ state: 'starting', provider: 'http', recommendedMax: 16, detector: { id: 'lab-gpu' } });
    await next(c, (s) => s.state === 'running');
    await expect(c.aiRemoveDetector('lab-gpu')).rejects.toMatchObject({ code: ErrorCode.Invalid });
    await expect(c.aiRemoveDetector('builtin')).rejects.toMatchObject({ code: ErrorCode.Invalid });
    await c.aiRemoveDetector('fire-smoke');
    expect((await c.aiDetectors()).detectors.some((d) => d.id === 'fire-smoke')).toBe(false);
    await expect(c.aiSelectDetector('fire-smoke')).rejects.toMatchObject({ code: ErrorCode.NotFound });
  });

  it('fails and recovers on restart', async () => {
    const c = setup();
    mock.ai.fail();
    expect(await c.aiStatus()).toMatchObject({ state: 'failed', error: 'The detector stopped 3 times in a row' });
    expect((await c.aiSelectDetector('builtin')).state).toBe('starting');
  });

  it('lists AI detections with pictures, a custom class among them', async () => {
    const c = setup();
    const from = new Date(Date.now() - 3 * 24 * 3600e3).toISOString();
    const to = new Date().toISOString();
    const ai = await c.listEvents({ source: 'ai', from, to, limit: 1000 });
    expect(ai.length).toBeGreaterThan(10);
    expect(ai.every((e) => e.source === 'ai' && e.snapshot)).toBe(true);
    expect(ai.some((e) => e.kind === 'other' && e.raw === 'no-helmet')).toBe(true);
    const people = await c.listEvents({ source: 'ai', kind: 'person', from, to, limit: 24 });
    expect(people.length).toBeLessThanOrEqual(24);
    expect(people.every((e) => e.kind === 'person')).toBe(true);
    const all = await c.listEvents({ from, to, limit: 1000 });
    expect(all.some((e) => !e.source)).toBe(true);
    // lastAt follows the detections.
    const s = await c.aiStatus();
    expect(s.channels.find((x) => x.channel === 1 && x.deviceId === 'dwh01')?.lastAt).toBeTruthy();
    await expect(mock.call('events.list', { source: 'cloud', from, to })).rejects.toMatchObject({ code: ErrorCode.Invalid });
  });
});
