import { afterEach, describe, expect, it } from 'vitest';
import { CoreClient } from '../client.ts';
import { eventUses, hasEventSwitch } from '../../lib/device-events.ts';
import { MockCore } from './index.ts';

let mock: MockCore;
function setup() {
  mock = new MockCore({ videoUrl: '/test.mp4' });
  return new CoreClient(mock);
}
afterEach(() => mock?.dispose());

describe('events of a device', () => {
  it('ends what is open when they are turned off, and keeps the switch', async () => {
    const c = setup();
    const d = (await c.listDevices()).find((x) => x.id === 'dwh01')!;
    expect(hasEventSwitch(d)).toBe(true);
    const e = mock.startEvent(d.id, 1, 'motion');
    expect((await c.setDeviceEvents(d.id, false)).eventsOff).toBe(true);
    expect(mock.events.find((x) => x.id === e.id)!.end).toBeTruthy();
    expect((await c.listDevices()).find((x) => x.id === d.id)!.eventsOff).toBe(true);
    await new Promise((r) => setTimeout(r, 700));
    expect(mock.events.find((x) => x.id === e.id)!.snapshot).toBeFalsy(); // no late picture
    expect((await c.setDeviceEvents(d.id, true)).eventsOff).toBeFalsy();
  });

  it('names exactly what relies on them', async () => {
    const c = setup();
    const d = (await c.listDevices()).find((x) => x.id === 'dwh01')!;
    expect(eventUses(await c.deviceEvents(d.id), d)).toEqual([]);
    await c.setRecordingConfig({ enabled: true });
    await c.setLocalRecording(d.id, 2, true, { mode: 'events' });
    await c.setLocalRecording(d.id, 3, true, { mode: 'continuous' });
    await c.setAlertRule(d.id, 1, 'camera', { enabled: true, kinds: ['motion'], zones: [], schedule: '', cooldownSec: 60 });
    const info = await c.deviceEvents(d.id);
    expect(info).toMatchObject({ on: true, recording: [{ channel: 2, ai: false }], alerts: [1], flows: [], clips: [] });
    const said = eventUses(info, d);
    expect(said).toHaveLength(2);
    expect(said[0]).toContain('Loading dock');
    expect(said[1]).toContain('Front gate');
    // A recorder's default covers every camera; scenarios and clips are named too.
    const all = eventUses({ on: true, recording: [{ channel: 1, ai: true }], alerts: d.channels.map((x) => x.index), flows: [{ id: 'f', name: 'Yard' }], clips: [1] }, d);
    expect(all).toHaveLength(4);
    expect(all.join()).toContain('16');
    expect(all.join()).toContain('Yard');
  });

  it('is not offered for a device of another Hub or one that sends none', async () => {
    const c = setup();
    const l = await c.listDevices();
    expect(hasEventSwitch(l.find((x) => x.id === 'dip01')!)).toBe(false);
    expect(hasEventSwitch({ ...l[0], remote: { hubId: 'h', hubName: 'H' } })).toBe(false);
  });
});
