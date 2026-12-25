import { afterEach, describe, expect, it, vi } from 'vitest';
import { CoreClient, RpcError } from '../client.ts';
import { ErrorCode, PROTOCOL_VERSION, type StreamStateNotice } from '../types.ts';
import { MockCore } from './index.ts';
import { LINK_DEMO_MS } from './notify.ts';
import { SCAN_TICK_MS } from './scan.ts';

let mock: MockCore;
function setup() {
  mock = new MockCore({ videoUrl: '/test.mp4' });
  return new CoreClient(mock);
}
afterEach(() => mock?.dispose());

const flush = () => new Promise((r) => setTimeout(r, 0));

describe('MockCore', () => {
  it('keeps a notification center with an unread count', async () => {
    const c = setup();
    const first = await c.listNotices();
    expect(first.items.map((n) => n.id)).toEqual([3, 2, 1]);
    expect(first.unread).toBe(2);
    const pushed = new Promise<number>((resolve) => c.onNotice(({ item, unread }) => item.kind === 'ai.failed' && resolve(unread)));
    await mock.call('notifications.add', { kind: 'ai.failed', level: 'error', params: { error: 'x' }, link: 'ai' });
    expect(await pushed).toBe(3);
    const changed: number[] = [];
    c.onNoticesChanged((u) => changed.push(u));
    expect((await c.markNoticesRead([2])).unread).toBe(2);
    expect((await c.markNoticesRead()).unread).toBe(0);
    expect((await c.clearNotices()).unread).toBe(0);
    expect((await c.listNotices()).items).toEqual([]);
    await flush();
    expect(changed).toEqual([2, 0, 0]);
    expect((await c.systemInfo()).coreVersion).toBe('0.1.0-mock');
  });

  it('keeps AI detection off until a channel turns it on', async () => {
    const c = setup();
    const [d] = await c.listDevices();
    const ch = d.channels[0].index;
    expect(await c.getAISettings(d.id, ch)).toMatchObject({ enabled: false, available: true, download: { state: 'idle' } });
    // Turning it on fetches the AI files first; the detector runs once they are in.
    const progress: string[] = [];
    const done = new Promise<void>((resolve) =>
      c.onAIDownload((p) => {
        progress.push(p.state);
        if (p.state === 'done') resolve();
      }),
    );
    expect(await c.setAISettings(d.id, ch, true)).toMatchObject({ enabled: true, running: false, download: { state: 'downloading' } });
    await done;
    expect(progress[0]).toBe('downloading');
    const on = await c.getAISettings(d.id, ch);
    expect(on).toMatchObject({ enabled: true, running: true });
    expect(on.download).toBeUndefined();
    expect((await c.setAISettings(d.id, ch, false)).running).toBe(false);
    await expect(c.getAISettings('nope', 1)).rejects.toBeInstanceOf(RpcError);
  });

  it('records a channel on this computer when asked', async () => {
    const c = setup();
    const [d] = await c.listDevices();
    const ch = d.channels[0].index;
    expect(await c.getLocalRecording(d.id, ch)).toMatchObject({ enabled: false, state: 'off', stream: 'main' });
    const from = new Date(Date.now() - 3600e3).toISOString();
    const to = new Date().toISOString();
    expect(await c.listLocalRecordings(d.id, ch, from, to)).toEqual([]);
    // Nothing records until the master switch is on.
    expect(await c.setLocalRecording(d.id, ch, true, 'sub')).toMatchObject({ enabled: true, state: 'off', stream: 'sub' });
    expect((await c.setRecordingConfig({ enabled: true })).enabled).toBe(true);
    expect(await c.getLocalRecording(d.id, ch)).toMatchObject({ enabled: true, state: 'recording', stream: 'sub' });
    const files = await c.listLocalRecordings(d.id, ch, from, to);
    expect(files.length).toBeGreaterThan(0);
    expect((await c.openLocalRecording(files[0].id)).mime).toBe('video/mp4');
    expect((await c.getRecordingConfig()).channels).toBe(1);
    await expect(c.setRecordingConfig({ dir: 'relative' })).rejects.toBeInstanceOf(RpcError);
    expect((await c.setRecordingConfig({ retentionDays: 7 })).retentionDays).toBe(7);
    expect(files.every((f) => f.trigger === 'continuous')).toBe(true);
  });

  it('keeps a schedule and event settings, and marks event files', async () => {
    const c = setup();
    const [d] = await c.listDevices();
    const ch = d.channels[0].index;
    expect(await c.getLocalRecording(d.id, ch)).toMatchObject({ mode: 'continuous', preSeconds: 5, postSeconds: 10 });
    await c.setRecordingConfig({ enabled: true });
    const sched = 'e'.repeat(168);
    const r = await c.setLocalRecording(d.id, ch, true, { mode: 'schedule', schedule: sched, eventKinds: ['person'], preSeconds: 3, postSeconds: 60 });
    expect(r).toMatchObject({ mode: 'schedule', schedule: sched, eventKinds: ['person'], preSeconds: 3, postSeconds: 60, state: 'waiting' });
    // Turning off and on keeps them; the stream alone changes only the stream.
    await c.setLocalRecording(d.id, ch, false);
    expect(await c.setLocalRecording(d.id, ch, true, 'sub')).toMatchObject({ mode: 'schedule', stream: 'sub', preSeconds: 3 });
    expect((await c.setLocalRecording(d.id, ch, true, { schedule: '-'.repeat(168) })).state).toBe('idle');
    await expect(c.setLocalRecording(d.id, ch, true, { preSeconds: 31 })).rejects.toBeInstanceOf(RpcError);
    await expect(c.setLocalRecording(d.id, ch, true, { schedule: 'ccc' })).rejects.toBeInstanceOf(RpcError);
    const files = await c.listLocalRecordings(d.id, ch, new Date(Date.now() - 3 * 3600e3).toISOString(), new Date().toISOString());
    expect(files.length).toBeGreaterThan(0);
    expect(files.every((f) => f.trigger === 'event')).toBe(true);
  });

  it('answers hello for protocol 1', async () => {
    const c = setup();
    expect(await c.hello()).toMatchObject({ proto: PROTOCOL_VERSION, role: 'standalone' });
  });

  it('lists demo devices whose channels match their count', async () => {
    const devices = await setup().listDevices();
    expect(devices.length).toBeGreaterThan(1);
    for (const d of devices) expect(d.channels).toHaveLength(d.info.channelCount);
    expect(devices.some((d) => d.channels.some((ch) => !ch.online))).toBe(true);
    expect(devices.some((d) => d.channels.some((ch) => ch.main.codec === 'h265'))).toBe(true);
  });

  it('returns copies, so callers cannot change its state', async () => {
    const c = setup();
    const [d] = await c.listDevices();
    d.name = 'changed';
    expect((await c.listDevices())[0].name).not.toBe('changed');
  });

  it('opens and closes live tracks with a playable ticket', async () => {
    const c = setup();
    const ticket = await c.openLive({ deviceId: 'dwh01', channel: 4, stream: 'main' });
    expect(ticket.codec).toBe('h265');
    expect(ticket.webrtcUrl).toBe('mock:/test.mp4');
    expect(mock.tracks.size).toBe(1);
    await c.closeLive(ticket.trackId);
    expect(mock.tracks.size).toBe(0);
    await expect(c.closeLive(ticket.trackId)).rejects.toMatchObject({ code: ErrorCode.NotFound });
  });

  it('refuses to open an offline channel', async () => {
    await expect(setup().openLive({ deviceId: 'dwh01', channel: 9, stream: 'sub' })).rejects.toMatchObject({ code: ErrorCode.Unreachable });
  });

  it('sends stream.state notices for its tracks', async () => {
    const c = setup();
    const seen: StreamStateNotice[] = [];
    c.onStreamState((s) => seen.push(s));
    const { trackId } = await c.openLive({ deviceId: 'dip01', channel: 1, stream: 'sub' });
    await flush();
    mock.setTrackState(trackId, 'reconnecting', 'Connection to the device was lost.');
    expect(seen.map((s) => s.state)).toEqual(['playing', 'reconnecting']);
  });

  it('refuses a checked live.open when the device refuses its login', async () => {
    const c = setup();
    mock.refuseLogin('dip01');
    await expect(c.openLive({ deviceId: 'dip01', channel: 1, stream: 'sub', check: true })).rejects.toMatchObject({ code: ErrorCode.DeviceAuth });
    // Without check the stream opens as before; the player finds out.
    await expect(c.openLive({ deviceId: 'dip01', channel: 1, stream: 'sub' })).resolves.toMatchObject({ trackId: expect.any(String) });
    mock.refuseLogin('dip01', false);
    await expect(c.openLive({ deviceId: 'dip01', channel: 1, stream: 'sub', check: true })).resolves.toMatchObject({ trackId: expect.any(String) });
  });

  it('adds a device, notifies devices.changed and lists it', async () => {
    const c = setup();
    const changed = vi.fn();
    c.onDevicesChanged(changed);
    const d = await c.addDevice({ host: '192.168.1.108', vendor: 'dahua', username: 'admin', password: 'x' });
    await flush();
    expect(changed).toHaveBeenCalled();
    expect(d.channels.length).toBe(8);
    expect((await c.listDevices()).some((x) => x.id === d.id)).toBe(true);
    await expect(c.addDevice({ host: '192.168.1.108', username: 'admin', password: 'x' })).rejects.toBeInstanceOf(RpcError);
  });

  it('scripts the device error codes', async () => {
    const c = setup();
    await expect(c.addDevice({ host: '192.168.1.99', username: 'admin', password: 'wrong' })).rejects.toMatchObject({ code: ErrorCode.DeviceAuth });
    await expect(c.addDevice({ host: '192.168.1.99', username: 'admin', password: 'locked' })).rejects.toMatchObject({ code: ErrorCode.DeviceLocked });
    await expect(c.addDevice({ host: '10.255.0.1', username: 'admin', password: 'x' })).rejects.toMatchObject({ code: ErrorCode.Unreachable });
  });

  it('never stores credentials in an RTSP URL', async () => {
    const c = setup();
    const d = await c.addDevice({ host: '192.168.1.70', vendor: 'rtsp', rtspUrl: 'rtsp://u:p@192.168.1.70/s1', username: 'u', password: 'p' });
    expect(d.rtspUrl).toBe('rtsp://192.168.1.70/s1');
  });

  it('hides discovered devices that are already added and validates the timeout', async () => {
    const c = setup();
    const found = await c.scan(1000);
    expect(found.some((f) => f.host === '192.168.1.20')).toBe(false);
    expect(found.some((f) => f.activated === false)).toBe(true);
    await expect(mock.call('discovery.scan', { timeoutMs: 20000 })).rejects.toMatchObject({ code: ErrorCode.Invalid });
  });

  it('removes a device and its tracks', async () => {
    const c = setup();
    await c.openLive({ deviceId: 'dip01', channel: 1, stream: 'sub' });
    await c.removeDevice('dip01');
    expect(mock.tracks.size).toBe(0);
    await expect(c.refreshDevice('dip01')).rejects.toMatchObject({ code: ErrorCode.NotFound });
  });

  it('accepts PTZ on a PTZ channel and logs the commands', async () => {
    const c = setup();
    await c.ptzMove({ deviceId: 'dip01', channel: 1, pan: 0.5, tilt: 0, zoom: 0 });
    await c.ptzStop('dip01', 1);
    await c.ptzPreset('dip01', 1, 3);
    expect(mock.ptzLog.map((e) => e.method)).toEqual(['ptz.move', 'ptz.stop', 'ptz.preset.goto']);
    await expect(mock.call('ptz.move', { deviceId: 'dip01', channel: 1, pan: 2, tilt: 0, zoom: 0 })).rejects.toMatchObject({ code: ErrorCode.Invalid });
    await expect(c.ptzPreset('dip01', 1, 0)).rejects.toMatchObject({ code: ErrorCode.Invalid });
  });

  it('answers 1104 for channels without PTZ support', async () => {
    const c = setup();
    // Parking (CH08) reports hasPtz, but the mock's Hikvision driver has no PTZ yet.
    await expect(c.ptzMove({ deviceId: 'dwh01', channel: 8, pan: 0.5, tilt: 0, zoom: 0 })).rejects.toMatchObject({ code: ErrorCode.Unsupported });
    await expect(c.ptzStop('dsh01', 1)).rejects.toMatchObject({ code: ErrorCode.Unsupported });
  });

  it('stores settings', async () => {
    const c = setup();
    expect(await c.getSetting('ui.theme')).toBeNull();
    await c.setSetting('ui.theme', 'light');
    expect(await c.getSetting('ui.theme')).toBe('light');
  });

  it('rejects unknown methods', async () => {
    await expect(setup().transport.call('nope', {})).rejects.toMatchObject({ code: -32601 });
  });

  it('lists seeded events newest first, filtered like the core', async () => {
    const c = setup();
    const to = new Date(Date.now() + 60e3).toISOString();
    const from = new Date(Date.now() - 4 * 24 * 3600e3).toISOString();
    const list = await c.listEvents({ from, to });
    expect(list.length).toBeGreaterThan(10);
    for (let i = 1; i < list.length; i++) expect(Date.parse(list[i - 1].start)).toBeGreaterThanOrEqual(Date.parse(list[i].start));
    const line = await c.listEvents({ from, to, kind: 'line', deviceId: 'dwh01' });
    expect(line.every((e) => e.kind === 'line' && e.deviceId === 'dwh01')).toBe(true);
    expect(await c.listEvents({ from, to, limit: 3 })).toHaveLength(3);
    await expect(c.listEvents({ from, to, channel: 2 })).rejects.toMatchObject({ code: ErrorCode.Invalid });
    await expect(c.listEvents({ from: to, to: from })).rejects.toMatchObject({ code: ErrorCode.Invalid });
  });

  it('sends events.new when an event starts and again when it ends', async () => {
    const c = setup();
    const seen: Array<{ id: number; end?: string }> = [];
    c.onEvent((e) => seen.push({ id: e.id, end: e.end }));
    const e = mock.startEvent('dsh01', 2, 'motion');
    mock.endEvent(e.id);
    expect(seen).toHaveLength(2);
    expect(seen[0]).toEqual({ id: e.id, end: undefined });
    expect(seen[1].id).toBe(e.id);
    expect(seen[1].end).toBeTruthy();
    const from = new Date(Date.now() - 60e3).toISOString();
    const to = new Date(Date.now() + 60e3).toISOString();
    expect((await c.listEvents({ from, to, deviceId: 'dsh01', channel: 2 })).map((x) => x.id)).toContain(e.id);
  });

  it('forgets the events of a removed device', async () => {
    const c = setup();
    await c.removeDevice('dwh01');
    const list = await c.listEvents({ from: new Date(Date.now() - 4 * 24 * 3600e3).toISOString(), to: new Date().toISOString() });
    expect(list.some((e) => e.deviceId === 'dwh01')).toBe(false);
  });

  it('searches recordings with AI: scans, pushes results, then answers from the index', async () => {
    vi.useFakeTimers();
    try {
      const c = setup();
      const dev = (await c.listDevices())[0];
      const ch = { deviceId: dev.id, channel: dev.channels[0].index };
      const day = new Date();
      day.setDate(day.getDate() - 1);
      day.setHours(2, 0, 0, 0);
      const q = { channels: [ch], from: day.toISOString(), to: new Date(day.getTime() + 3 * 3600e3).toISOString() };
      const found: number[] = [];
      const progress: string[] = [];
      c.onAIResult((r) => found.push(r.appearance.id));
      c.onScanProgress((p) => progress.push(p.state));
      const first = await c.aiSearch(q);
      // 02:00–05:00 with no recording 03:00–04:00: 2 h to scan, 12 chunks.
      expect(first.results).toEqual([]);
      expect(first.coverage[0].unrecorded).toHaveLength(1);
      expect(first.jobId).toBeTruthy();
      const st = await c.scanStatus(first.jobId!);
      expect(st).toMatchObject({ state: 'running', chunksTotal: 12, chunksDone: 0 });
      await vi.advanceTimersByTimeAsync(12 * SCAN_TICK_MS);
      const done = await c.scanStatus(first.jobId!);
      expect(done.state).toBe('done');
      expect(done.found).toBe(found.length);
      expect(progress.at(-1)).toBe('done');
      const again = await c.aiSearch(q);
      expect(again.jobId).toBeUndefined();
      expect(again.results.map((a) => a.id).sort()).toEqual([...found].sort());
      expect(again.coverage[0].missing).toEqual([]);
      if (again.results.length) expect((await c.appearancePicture(again.results[0].id)).mime).toBe('image/svg+xml');
      const people = await c.aiSearch({ ...q, kinds: ['person'] });
      expect(people.results.every((a) => a.kind === 'person')).toBe(true);
      await expect(c.aiSearch({ ...q, channels: [] })).rejects.toMatchObject({ code: ErrorCode.Invalid });
      await expect(c.aiSearch({ ...q, channels: [{ deviceId: 'nope', channel: 1 }] })).rejects.toMatchObject({ code: ErrorCode.NotFound });
      // Cancel.
      const other = await c.aiSearch({ ...q, from: new Date(day.getTime() + 4 * 3600e3).toISOString(), to: new Date(day.getTime() + 6 * 3600e3).toISOString() });
      await c.cancelScan(other.jobId!);
      expect((await c.scanStatus(other.jobId!)).state).toBe('cancelled');
      expect((await c.scanList()).map((j) => j.jobId)).toEqual([other.jobId, first.jobId]);
    } finally {
      vi.useRealTimers();
    }
  });

  it('checks a bot token and links a chat with a code (notify.verify, notify.link.*)', async () => {
    const c = setup();
    let now = 1_000_000;
    mock.notify.now = () => now;
    await expect(c.verifyBot('zalo')).rejects.toMatchObject({ code: ErrorCode.Invalid });
    const token = '987654321:ZaloFakeTokenForTests';
    expect((await c.verifyBot('zalo', token)).botName).toBe('Bot Camera Nhà');
    await expect(c.verifyBot('zalo', '1:x')).rejects.toMatchObject({ code: ErrorCode.Invalid });
    await expect(c.verifyBot('telegram', '123456789:badTokenForTestsabcdefghij')).rejects.toMatchObject({ code: ErrorCode.DeviceAuth });
    expect((await c.getNotifyConfig()).zalo.hasToken).toBe(false); // verify saves nothing

    const hook = '987654321:hookTokenForTests';
    await expect(c.startLink('zalo', hook)).rejects.toMatchObject({ code: ErrorCode.Unsupported });
    expect((await c.startLink('zalo', hook, true)).state).toBe('waiting');
    await c.cancelLink('zalo');
    expect((await c.linkStatus('zalo')).state).toBe('stopped');

    const st = await c.startLink('zalo', token);
    expect(st).toMatchObject({ state: 'waiting', botName: 'Bot Camera Nhà' });
    expect(st.code).toMatch(/^[0-9]{6}$/);
    expect(JSON.stringify(st)).not.toContain('ZaloFake');
    expect((await c.linkStatus('zalo')).state).toBe('waiting');
    now += LINK_DEMO_MS;
    const done = await c.linkStatus('zalo');
    expect(done).toMatchObject({ state: 'linked', chatName: 'Nhóm bảo vệ' });
    expect(done.code).toBeUndefined();
    const cfg = await c.getNotifyConfig();
    expect(cfg.zalo).toMatchObject({ enabled: true, hasToken: true, chatIds: [done.chatId] });
    expect(cfg.ready).toEqual(['zalo']);
  });

  it('keeps provider secrets to itself and answers notify.test like the core', async () => {
    const c = setup();
    const first = await c.getNotifyConfig();
    expect(first.telegram).toEqual({ enabled: false, hasToken: false, chatIds: [] });
    expect(first.webhook).toEqual({ enabled: false, hasUrl: false, hasSecret: false });
    expect(first.ready).toEqual([]);
    await expect(c.testNotify('telegram')).rejects.toMatchObject({ code: ErrorCode.Invalid });
    const base = { enabled: true, chatIds: ['1001', '-100200'] };
    const token = '123456789:AAFakeTokenForTests_abcdefghijk';
    const saved = await c.setNotifyConfig({ telegram: { ...base, token } });
    expect(saved.telegram.hasToken).toBe(true);
    expect(saved.telegram.tokenMasked).toBe('123456789:••••hijk');
    expect(saved.ready).toEqual(['telegram']);
    expect(JSON.stringify(saved)).not.toContain('AAFake');
    expect(await c.testNotify('telegram')).toBe(2);
    // Omitted token keeps it; bad values are refused; other providers are untouched.
    expect((await c.setNotifyConfig({ telegram: { ...base, quietStart: '22:00', quietEnd: '06:00' } })).telegram.hasToken).toBe(true);
    await expect(c.setNotifyConfig({ telegram: { ...base, chatIds: ['nope'] } })).rejects.toMatchObject({ code: ErrorCode.Invalid });
    await expect(c.setNotifyConfig({ telegram: { ...base, token: 'short' } })).rejects.toMatchObject({ code: ErrorCode.Invalid });
    await c.setNotifyConfig({ telegram: { ...base, chatIds: ['404'] } });
    await expect(c.testNotify('telegram')).rejects.toMatchObject({ code: ErrorCode.NotFound });
    await c.setNotifyConfig({ telegram: { ...base, chatIds: ['@offline'] } });
    await expect(c.testNotify('telegram')).rejects.toMatchObject({ code: ErrorCode.Unreachable });
    await c.setNotifyConfig({ telegram: { ...base, token: '123456789:badTokenForTests_abcdefghijk' } });
    await expect(c.testNotify('telegram')).rejects.toMatchObject({ code: ErrorCode.DeviceAuth });
    expect((await c.setNotifyConfig({ telegram: { ...base, token: '' } })).telegram.hasToken).toBe(false);

    // A webhook: the address comes back as its origin only.
    const hook = await c.setNotifyConfig({ webhook: { enabled: true, url: 'https://hooks.example.test/abc/SECRET', secret: 'longenough' } });
    expect(hook.webhook).toMatchObject({ enabled: true, hasUrl: true, hasSecret: true, urlMasked: 'https://hooks.example.test/…' });
    expect(JSON.stringify(hook)).not.toContain('SECRET');
    expect(hook.ready).toEqual(['webhook']);
    expect(await c.testNotify('webhook')).toBe(1);
    await expect(c.setNotifyConfig({ webhook: { enabled: true, url: 'ftp://x' } })).rejects.toMatchObject({ code: ErrorCode.Invalid });
    await expect(c.setNotifyConfig({ webhook: { enabled: true, secret: 'short' } })).rejects.toMatchObject({ code: ErrorCode.Invalid });
  });
});
