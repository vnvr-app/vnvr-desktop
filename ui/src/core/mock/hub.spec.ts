import { afterEach, describe, expect, it, vi } from 'vitest';
import { CoreClient, RpcError } from '../client.ts';
import { ErrorCode, type HubStatus } from '../types.ts';
import { MockCore } from './index.ts';
import { channelsText, mmss, secondsLeft, validRelayUrl } from '../../lib/hub.ts';

let mock: MockCore;
function setup() {
  mock = new MockCore({ videoUrl: '/test.mp4' });
  return new CoreClient(mock);
}
afterEach(() => {
  mock?.dispose();
  vi.useRealTimers();
});

const code = async (p: Promise<unknown>) => {
  try {
    await p;
    return 0;
  } catch (e) {
    return (e as RpcError).code;
  }
};

describe('mock remote access', () => {
  it('starts standalone and becomes a Hub', async () => {
    vi.useFakeTimers();
    const c = setup();
    expect(await c.hubStatus()).toMatchObject({ role: 'standalone', relayState: 'off', relay: { mode: 'cloud' } });
    const seen: HubStatus[] = [];
    c.onHubChanged((s) => seen.push(s));
    expect((await c.hubConfig({ role: 'hub' })).relayState).toBe('connecting');
    await vi.advanceTimersByTimeAsync(1000);
    expect(seen.at(-1)).toMatchObject({ role: 'hub', relayState: 'online' });
    expect((await c.hello()).role).toBe('hub');
    // LAN only: no relay.
    expect(await c.hubConfig({ relayMode: 'lan' })).toMatchObject({ relayState: 'off', relay: { mode: 'lan', url: '' } });
    expect(await code(c.hubConfig({ relayMode: 'self', relayUrl: 'ws://relay.example.com' }))).toBe(ErrorCode.Invalid);
    expect((await c.hubConfig({ relayMode: 'self', relayUrl: 'ws://127.0.0.1:8090' })).relay.url).toBe('ws://127.0.0.1:8090');
    expect(await code(c.hubConfig({ role: 'client' }))).toBe(ErrorCode.Invalid);
  });

  it('pairs a device after the owner compares the code', async () => {
    vi.useFakeTimers();
    const c = setup();
    expect(await code(c.pairStart('viewer'))).toBe(ErrorCode.Invalid);
    await c.hubConfig({ role: 'hub' });
    const [d] = await c.listDevices();
    const p = await c.pairStart('viewer', [{ deviceId: d.id, channel: d.channels[0].index }]);
    expect(p.link).toMatch(/^vnvr:\/\/pair\?v=1&hub=/);
    expect(p.qrSize).toBeGreaterThan(20);
    expect(await code(c.pairConfirm(true))).toBe(ErrorCode.NotFound);
    await vi.advanceTimersByTimeAsync(4100);
    const s = await c.hubStatus();
    expect(s.pairing?.request?.sas).toMatch(/^\d{3} \d{3}$/);
    const before = (await c.hubClients()).length;
    await c.pairConfirm(true);
    const after = await c.hubClients();
    expect(after.length).toBe(before + 1);
    expect(after.at(-1)).toMatchObject({ role: 'viewer', channels: [{ deviceId: d.id }] });
    expect((await c.hubStatus()).pairing?.done?.name).toBe(after.at(-1)!.name);
    // Revoke removes it.
    await c.revokeHubClient(after.at(-1)!.id);
    expect((await c.hubClients()).length).toBe(before);
    expect(await code(c.revokeHubClient('nope'))).toBe(ErrorCode.NotFound);
  });

  it('shows which channels a session watches', async () => {
    vi.useFakeTimers();
    const c = setup();
    await c.hubConfig({ role: 'hub' });
    mock.hub['startDemoSession']();
    const [d] = await c.listDevices();
    await c.openLive({ deviceId: d.id, channel: d.channels[0].index, stream: 'sub' });
    const [s] = await c.hubSessions();
    expect(s.tracks).toEqual([{ deviceId: d.id, channel: d.channels[0].index, kind: 'live' }]);
    await c.closeHubSession(s.id);
    expect(await c.hubSessions()).toEqual([]);
  });

  it('views the cameras of another Hub', async () => {
    vi.useFakeTimers();
    const c = setup();
    const local = (await c.listDevices()).length;
    expect(await code(c.connectPreview('https://example.com'))).toBe(ErrorCode.Invalid);
    const link = 'vnvr://pair?v=1&hub=abcdefghijklmnop&pk=x&t=y&lan=192.168.1.20:47123&n=Home';
    expect(await c.connectPreview(link)).toMatchObject({ hubName: 'Home' });
    const paired = c.connectPair(link);
    await vi.advanceTimersByTimeAsync(2600);
    expect(await paired).toMatchObject({ role: 'client', remote: { name: 'Home', state: 'connecting' } });
    await vi.advanceTimersByTimeAsync(1300);
    expect((await c.hubStatus()).remote).toMatchObject({ state: 'online', path: 'p2p' });
    const all = await c.listDevices();
    expect(all.length).toBe(local + 1);
    const r = all.find((d) => d.remote)!;
    expect(r.id.startsWith('r-')).toBe(true);
    expect(r.host).toBe('');
    // Live works over MSE only; local-only features are refused.
    const tk = await c.openLive({ deviceId: r.id, channel: 1, stream: 'sub' });
    expect(tk.webrtcUrl).toBe('');
    expect(tk.mseUrl).not.toBe('');
    expect(await code(c.setAISettings(r.id, 1, true))).toBe(ErrorCode.Unsupported);
    expect(await code(c.getLocalRecording(r.id, 1))).toBe(ErrorCode.Unsupported);
    // Revoked on the Hub: its cameras go away.
    mock.hub.revokeThis();
    expect((await c.hubStatus()).remote?.state).toBe('revoked');
    expect((await c.listDevices()).length).toBe(local);
    // Forget returns to standalone.
    expect((await c.connectForget()).role).toBe('standalone');
  });

  it('refuses links it cannot use', async () => {
    vi.useFakeTimers();
    const c = setup();
    const p = code(c.connectPair('vnvr://pair?v=1&hub=abcdefghijklmnop&pk=x&t=expired'));
    await vi.advanceTimersByTimeAsync(2600);
    expect(await p).toBe(ErrorCode.Invalid);
    expect(await code(c.connectPreview('vnvr://pair?v=2&hub=abcdefghijklmnop&pk=x&t=y'))).toBe(ErrorCode.Invalid);
    expect((await c.hubStatus()).role).toBe('standalone');
  });
});

describe('remote access helpers', () => {
  it('checks relay addresses like the core', () => {
    expect(validRelayUrl('wss://relay.example.com')).toBe(true);
    expect(validRelayUrl('ws://localhost:8090')).toBe(true);
    expect(validRelayUrl('ws://127.0.0.1:8090/v1/ws')).toBe(true);
    expect(validRelayUrl('ws://relay.example.com')).toBe(false);
    expect(validRelayUrl('https://relay.example.com')).toBe(false);
    expect(validRelayUrl('')).toBe(false);
  });

  it('formats time left and channel counts', () => {
    expect(secondsLeft(new Date(10_500).toISOString(), 0)).toBe(11);
    expect(secondsLeft(new Date(0).toISOString(), 5000)).toBe(0);
    expect(mmss(299)).toBe('4:59');
    const devices = [{ id: 'd1', channels: [{ index: 1 }, { index: 2 }] }] as never;
    expect(channelsText([], devices)).toBe('All cameras');
    expect(channelsText([{ deviceId: 'd1', channel: 2 }, { deviceId: 'gone', channel: 1 }], devices)).toBe('1 camera');
  });

  it('reports VNVR Cloud plan, usage and licence', async () => {
    vi.useFakeTimers();
    const c = setup();
    expect(await c.hubCloud()).toMatchObject({ plan: '', relayMode: 'cloud' });
    expect(await code(c.setCloudLicence('vnvr1.abc.def'))).toBe(ErrorCode.Invalid);
    await c.hubConfig({ role: 'hub' });
    // Signed out, the Hub is on the local network only: no plan yet.
    expect(await c.hubCloud()).toMatchObject({ plan: '', account: { email: '' } });
    mock.hub.cloudSignedIn();
    await vi.advanceTimersByTimeAsync(1000);
    const free = await c.hubCloud(true);
    expect(free).toMatchObject({ plan: 'free', usage: { metered: true, turnBytesCap: 5e9 } });
    expect(free.lastLimit).toBeUndefined();
    mock.hub.cloudFull();
    expect((await c.hubCloud()).lastLimit).toBe('turn_quota');
    expect(await code(c.setCloudLicence('hello'))).toBe(ErrorCode.Invalid);
    expect(await code(c.setCloudLicence('vnvr1.expired.x'))).toBe(ErrorCode.Invalid);
    const paid = await c.setCloudLicence('vnvr1.abc.def');
    expect(paid).toMatchObject({ plan: 'cloud', licence: { status: 'ok' }, usage: { turnBytesCap: 100e9 } });
    expect((await c.hubConfig({ relayMode: 'self', relayUrl: 'ws://127.0.0.1:8090' })).relay.mode).toBe('self');
    await vi.advanceTimersByTimeAsync(1000);
    expect(await c.hubCloud()).toMatchObject({ plan: 'unlimited', licence: { status: 'unsupported' }, usage: { metered: false } });
    expect((await c.setCloudLicence('')).licence).toBeUndefined();
  });
});
