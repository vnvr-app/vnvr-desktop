import { afterEach, describe, expect, it, vi } from 'vitest';
import { CoreClient, RpcError } from '../client.ts';
import { ErrorCode, type AILabStatus, type Zone } from '../types.ts';
import { MockCore } from './index.ts';

let mock: MockCore;
function setup() {
  vi.useFakeTimers();
  mock = new MockCore({ videoUrl: '/test.mp4' });
  return new CoreClient(mock);
}
afterEach(() => {
  mock?.dispose();
  vi.useRealTimers();
});

const line: Zone = { id: 'l1', type: 'line', name: 'Gate', points: [{ x: 0.05, y: 0.5 }, { x: 0.95, y: 0.5 }] };

async function until(c: CoreClient, id: string, state: AILabStatus['state']): Promise<AILabStatus> {
  for (let i = 0; i < 400; i++) {
    const s = await c.labStatus(id);
    if (s.state === state) return s;
    await vi.advanceTimersByTimeAsync(100);
  }
  throw new Error(`never ${state}`);
}

const code = async (p: Promise<unknown>) => {
  try {
    await p;
  } catch (e) {
    return RpcError.from(e).code;
  }
  return 0;
};

describe('MockCore AI video lab', () => {
  it('opens a file, analyses it with a line, and returns a consistent result', async () => {
    const c = setup();
    const seen: string[] = [];
    c.onLabProgress((s) => seen.push(s.state));
    const j = await c.labOpen({ path: '/Users/demo/street.mp4' });
    expect(j).toMatchObject({ state: 'preparing', source: 'street.mp4', ready: false });
    const ready = await until(c, j.id, 'ready');
    expect(ready.info?.duration).toBeGreaterThan(0);
    const pv = await c.labPreview(j.id);
    expect(pv.mime).toMatch(/^image\//);

    await c.labStart(j.id, { kinds: [], sensitivity: 'medium', zones: [line], fps: 10 });
    const done = await until(c, j.id, 'done');
    expect(done.runs).toBe(1);
    expect(seen).toContain('analysing');

    const r = await c.labResult(j.id);
    expect(r.settings.fps).toBe(10);
    expect(r.objects.length).toBeGreaterThan(0);
    // Totals count every object once, by its direction.
    const sum = Object.values(r.totals).reduce((n, t) => n + t.in + t.out + t.pass, 0);
    expect(sum).toBe(r.objects.length);
    // Line totals match the crossings.
    const crossings = r.objects.flatMap((o) => o.crossings).filter((x) => x.line === 'l1');
    const lineSum = Object.values(r.lines[0].totals).reduce((n, t) => n + t.in + t.out, 0);
    expect(lineSum).toBe(crossings.length);
    const frames = await c.labFrames(j.id);
    expect(frames.length).toBeGreaterThan(0);
    expect(frames.every((f, i) => i === 0 || f.t >= frames[i - 1].t)).toBe(true);
    const withPic = r.objects.find((o) => o.pictures > 0)!;
    expect((await c.labPicture(j.id, withPic.id, 0)).mime).toMatch(/^image\//);

    await c.labClose(j.id);
    expect(await code(c.labStatus(j.id))).toBe(ErrorCode.NotFound);
  });

  it('refuses bad sources the way the core does', async () => {
    const c = setup();
    expect(await code(c.labOpen({ path: 'street.mp4' }))).toBe(ErrorCode.Invalid);
    expect(await code(c.labOpen({ path: '/Users/demo/notes.txt' }))).toBe(ErrorCode.Invalid);
    expect(await code(c.labOpen({ url: 'exec:ffmpeg -i x' }))).toBe(ErrorCode.Invalid);
    expect(await code(c.labOpen({ url: 'file:///etc/passwd' }))).toBe(ErrorCode.Invalid);
    expect(await code(c.labOpen({ url: 'rtsp://cam/x', seconds: 2 }))).toBe(ErrorCode.Invalid);
    expect(await code(c.labOpen({ path: '/a.mp4', url: 'rtsp://cam/x' }))).toBe(ErrorCode.Invalid);
    expect(await code(c.labOpen({}))).toBe(ErrorCode.Invalid);
  });

  it('records a stream without its password, one busy job at a time, and cancel deletes it', async () => {
    const c = setup();
    const j = await c.labOpen({ url: 'rtsp://admin:secret@10.0.0.5:554/live?token=1', seconds: 30 });
    expect(j).toMatchObject({ state: 'capturing', isUrl: true });
    expect(j.source).not.toContain('secret');
    expect(j.source).not.toContain('token');
    expect(await code(c.labOpen({ path: '/Users/demo/b.mp4' }))).toBe(ErrorCode.Invalid);
    await c.labCancel(j.id);
    expect((await c.labStatus(j.id)).state).toBe('cancelled');
    // Free again.
    const k = await c.labOpen({ path: '/Users/demo/b.mp4' });
    expect(k.state).toBe('preparing');
  });

  it('stop keeps the video so it can run again', async () => {
    const c = setup();
    const j = await c.labOpen({ path: '/Users/demo/street.mp4' });
    await until(c, j.id, 'ready');
    await c.labStart(j.id, { kinds: ['person'], sensitivity: 'high', zones: [], fps: 5 });
    await c.labStop(j.id);
    const s = await c.labStatus(j.id);
    expect(s).toMatchObject({ state: 'ready', ready: true });
    await c.labStart(j.id, { kinds: [], sensitivity: 'medium', zones: [], fps: 5 });
    expect((await until(c, j.id, 'done')).runs).toBe(2);
  });

  it('saves an export as CSV or JSON only', async () => {
    const c = setup();
    expect(await c.labSave('street-ai-lab-totals.csv', 'a,b\n')).toMatch(/AI lab\/street-ai-lab-totals\.csv$/);
    expect(await code(c.labSave('x.exe', 'boom'))).toBe(ErrorCode.Invalid);
  });
});
