import { afterEach, describe, expect, it, vi } from 'vitest';
import { CoreClient } from '../core/client.ts';
import { MockCore } from '../core/mock/index.ts';
import type { DeviceEvent } from '../core/types.ts';
import { liveSearch, matches, mergeResult, CHECK_MS, FLASH_MS, MAX_RESULTS } from './liveSearch.svelte.ts';
import { keyOf, parseKey } from './wall.ts';

const ev = (id: number, over: Partial<DeviceEvent> = {}): DeviceEvent => ({
  id,
  deviceId: 'd',
  channel: 1,
  kind: 'person',
  source: 'ai',
  start: new Date(1_000_000 + id * 1000).toISOString(),
  ...over,
});

describe('live search results', () => {
  const keys = [keyOf('d', 1)];
  it('keeps AI events of the watched cameras and kinds from the start on', () => {
    expect(matches(ev(1), keys, ['person'], 0)).toBe(true);
    expect(matches(ev(1, { source: undefined }), keys, ['person'], 0)).toBe(false);
    expect(matches(ev(1, { kind: 'vehicle' }), keys, ['person'], 0)).toBe(false);
    expect(matches(ev(1, { channel: 2 }), keys, ['person'], 0)).toBe(false);
    expect(matches(ev(1), keys, ['person'], 1_000_000 + 5000)).toBe(false);
  });

  it('lists the newest first and replaces an event sent again when it ends', () => {
    let list = mergeResult([], ev(1));
    list = mergeResult(list, ev(2));
    list = mergeResult(list, { ...ev(1), end: new Date().toISOString() });
    expect(list.map((e) => e.id)).toEqual([2, 1]);
    expect(list[1].end).toBeDefined();
  });

  it('keeps at most MAX_RESULTS', () => {
    let list: DeviceEvent[] = [];
    for (let i = 0; i < MAX_RESULTS + 5; i++) list = mergeResult(list, ev(i));
    expect(list).toHaveLength(MAX_RESULTS);
    expect(list[0].id).toBe(MAX_RESULTS + 4);
  });
});

describe('a live search against the mock core', () => {
  let mock: MockCore;
  afterEach(async () => {
    await liveSearch.stop();
    vi.useRealTimers();
    mock?.dispose();
  });

  it('lists what shows up on its cameras, flashes the tile, and stops', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'setTimeout', 'Date'] });
    mock = new MockCore({ videoUrl: '/test.mp4' });
    const core = new CoreClient(mock);
    const [d] = await core.listDevices();
    const key = keyOf(d.id, d.channels[0].index);
    liveSearch.flash = true;
    liveSearch.person = true;
    liveSearch.vehicle = true;
    await liveSearch.start(core, [key], parseKey);
    expect(liveSearch.running).toBe(true);

    // Something on another camera is not ours.
    mock.startEvent(d.id, d.channels[1].index, 'person', 'person', 'ai');
    await vi.advanceTimersByTimeAsync(5000);
    expect(liveSearch.results).toHaveLength(1);
    expect(liveSearch.results[0].channel).toBe(d.channels[0].index);
    expect(liveSearch.flashing[key]).toBeGreaterThan(Date.now());
    await vi.advanceTimersByTimeAsync(FLASH_MS);
    expect(liveSearch.flashing[key]).toBeUndefined();

    const found = liveSearch.results.length;
    await liveSearch.stop();
    expect(liveSearch.running).toBe(false);
    await vi.advanceTimersByTimeAsync(20_000);
    expect(liveSearch.results).toHaveLength(found);
  });

  it('starts again on the same cameras when the core forgot it', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'setTimeout', 'Date'] });
    mock = new MockCore({ videoUrl: '/test.mp4' });
    const core = new CoreClient(mock);
    const [d] = await core.listDevices();
    const key = keyOf(d.id, d.channels[0].index);
    await liveSearch.start(core, [key], parseKey);
    const first = liveSearch.watchId!;
    // As if the core restarted: it no longer runs the search.
    await mock.call('ai.live.stop', { watchId: first });
    await vi.advanceTimersByTimeAsync(CHECK_MS);
    expect(liveSearch.running).toBe(true);
    expect(liveSearch.watchId).not.toBe(first);
    expect(liveSearch.restarted).toBeGreaterThan(0);
    expect(await core.liveList()).toEqual([liveSearch.watchId]);
    expect(liveSearch.keys).toEqual([key]);
  });
});
