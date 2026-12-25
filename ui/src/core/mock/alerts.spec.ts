import { afterEach, describe, expect, it } from 'vitest';
import { CoreClient } from '../client.ts';
import { ErrorCode } from '../types.ts';
import { MockCore } from './index.ts';

let mock: MockCore;
function setup() {
  mock = new MockCore({ videoUrl: '/test.mp4', aiDemo: true });
  return new CoreClient(mock);
}
afterEach(() => mock?.dispose());

// The browser demo of alert rules: a zone on camera 2, a person
// alert, one person inside (alerted) and one outside (dropped).
describe('MockCore alert rules', () => {
  it('alerts a person inside the zone of camera 2 and drops one outside', async () => {
    const c = setup();
    const gate = { id: 'gate', name: 'Gate', points: [{ x: 0.1, y: 0.5 }, { x: 0.5, y: 0.5 }, { x: 0.5, y: 1 }, { x: 0.1, y: 1 }] };
    const s = await c.patchAISettings({ deviceId: 'dwh01', channel: 2, enabled: true, kinds: ['person'], zones: [gate] });
    expect(s.config).toMatchObject({ kinds: ['person'], zones: [{ id: 'gate' }] });

    // No rule yet: nothing alerts.
    mock.detect('dwh01', 2, 'person', { x: 0.3, y: 0.8 });
    expect((await c.alertsRecent(1))[0]).toMatchObject({ channel: 2, result: 'no-rule' });

    const rules = await c.setAlertRule('dwh01', 2, 'ai', { enabled: true, kinds: ['person'], zones: ['gate'], cooldownSec: 30 });
    expect(rules).toEqual([{ deviceId: 'dwh01', channel: 2, rule: { ai: { enabled: true, kinds: ['person'], zones: ['gate'], cooldownSec: 30 } } }]);

    // Matched, but no notification provider is on yet.
    const first = mock.detect('dwh01', 2, 'person', { x: 0.3, y: 0.8 });
    expect((await c.alertsRecent(1))[0]).toMatchObject({ eventId: first!.id, result: 'no-provider' });
    // Same channel again: the cooldown only starts after a real send.
    await c.setNotifyConfig({ zalo: { enabled: true, token: '123456:ABCDEFGHIJKLMNOP', chatIds: ['u42'] } });

    const inside = mock.detect('dwh01', 2, 'person', { x: 0.3, y: 0.8 });
    expect(inside).toMatchObject({ kind: 'person', source: 'ai' });
    expect((await c.alertsRecent(1))[0]).toMatchObject({ eventId: inside!.id, result: 'sent' });

    expect(mock.detect('dwh01', 2, 'person', { x: 0.9, y: 0.2 })).toBeNull();
    expect((await c.alertsRecent(1))[0]).toMatchObject({ eventId: 0, result: 'zone' });

    // A car is not a kind the channel looks for.
    expect(mock.detect('dwh01', 2, 'car', { x: 0.3, y: 0.8 })).toBeNull();
    // A second person inside within the cooldown.
    mock.detect('dwh01', 2, 'person', { x: 0.2, y: 0.9 });
    expect((await c.alertsRecent(1))[0].result).toBe('cooldown');
  });

  it('checks rules and drops zone ids that are deleted', async () => {
    const c = setup();
    await expect(c.setAlertRule('dwh01', 2, 'ai', { enabled: true, kinds: ['person'], zones: ['nope'], cooldownSec: 60 })).rejects.toMatchObject({ code: ErrorCode.Invalid });
    await expect(c.setAlertRule('dwh01', 0, 'ai', { enabled: true, kinds: ['person'], zones: ['x'], cooldownSec: 60 })).rejects.toMatchObject({ code: ErrorCode.Invalid });
    // Tampering is a camera event, not an AI one.
    await expect(c.setAlertRule('dwh01', 2, 'ai', { enabled: true, kinds: ['tamper'], cooldownSec: 60 })).rejects.toMatchObject({ code: ErrorCode.Invalid });
    await expect(c.setAlertRule('nope', 0, 'camera', { enabled: true, kinds: ['tamper'], cooldownSec: 60 })).rejects.toMatchObject({ code: ErrorCode.NotFound });

    const gate = { id: 'gate', points: [{ x: 0, y: 0 }, { x: 1, y: 0 }, { x: 1, y: 1 }] };
    await c.patchAISettings({ deviceId: 'dwh01', channel: 2, zones: [gate] });
    await c.setAlertRule('dwh01', 0, 'camera', { enabled: true, kinds: ['tamper'], cooldownSec: 60 });
    await c.setAlertRule('dwh01', 2, 'ai', { enabled: true, kinds: ['person'], zones: ['gate'], cooldownSec: 60 });
    await c.setAlertRule('dwh01', 2, 'camera', { enabled: false, kinds: ['videoloss'], cooldownSec: 60 });
    await c.patchAISettings({ deviceId: 'dwh01', channel: 2, zones: [] });
    const rules = await c.alertRules();
    expect(rules.find((r) => r.channel === 2)?.rule.ai?.zones).toBeUndefined();
    // Removing one scope keeps the other; removing both drops the row.
    expect((await c.setAlertRule('dwh01', 2, 'ai', null)).find((r) => r.channel === 2)?.rule).toEqual({ camera: { enabled: false, kinds: ['videoloss'], cooldownSec: 60 } });
    expect((await c.setAlertRule('dwh01', 2, 'camera', null)).map((r) => r.channel)).toEqual([0]);
  });

  it('checks camera events in the camera scope', async () => {
    const c = setup();
    await c.setNotifyConfig({ webhook: { enabled: true, url: 'https://example.test/hook' } });
    expect((await c.getNotifyConfig()).ready).toEqual(['webhook']);
    await c.setAlertRule('dwh01', 0, 'camera', { enabled: true, kinds: ['tamper'], cooldownSec: 60 });
    const e = mock.startEvent('dwh01', 1, 'tamper', 'MockTamper');
    expect((await c.alertsRecent(1))[0]).toMatchObject({ eventId: e.id, result: 'sent', source: 'device' });
  });
});
