import { describe, expect, it } from 'vitest';
import { CoreClient } from '../client.ts';
import { MockCore } from './index.ts';

describe('mock outages', () => {
  it('shows losses, keeps the settings and pages the history', async () => {
    const core = new CoreClient(new MockCore());
    let told = 0;
    const off = core.onOutages(() => told++);
    const got = await core.outages();
    expect(got.status.devices.some((d) => d.state === 'lost')).toBe(true);
    const id = got.status.devices[0].id;
    const set = await core.setOutageConfig({ ...got.config, offDevices: [id] });
    expect(set.status.devices.find((d) => d.id === id)?.state).toBe('off');
    expect(told).toBe(1);
    off();
    await expect(core.setOutageConfig({ ...got.config, send: true })).rejects.toThrow();
    expect((await core.setOutageConfig({ ...got.config, send: true, to: [{ account: 'webhook' }] })).config.send).toBe(true);
    const first = await core.outageHistory(undefined, 2);
    expect(first.more).toBe(true);
    const next = await core.outageHistory(first.items[1].id, 2);
    expect(next.items[0].id).toBeLessThan(first.items[1].id);
  });
});
