import { afterEach, describe, expect, it } from 'vitest';
import { CoreClient, RpcError } from '../client.ts';
import { ErrorCode, type SecurityResult } from '../types.ts';
import { MockCore } from './index.ts';

let mock: MockCore;
function setup() {
  mock = new MockCore({ videoUrl: '/test.mp4' });
  return new CoreClient(mock);
}
afterEach(() => mock?.dispose());

const code = (p: Promise<unknown>) => p.then(() => 0, (e: RpcError) => e.code);

describe('MockCore security check', () => {
  it('reports nothing before a check, then findings per device', async () => {
    const c = setup();
    expect((await c.securityReport()).devices).toEqual([]);
    const changed: SecurityResult[] = [];
    c.onSecurityChanged((r) => changed.push(r));
    const r = await c.securityAudit();
    expect(r.lastRunAt).toBeTruthy();
    const hik = r.devices.find((d) => d.deviceId === 'dwh01')!;
    expect(hik.findings.map((f) => `${f.severity}:${f.id}`)).toEqual(['warn:upnp', 'info:p2p', 'info:http']);
    expect(hik.findings.find((f) => f.id === 'p2p')!.action).toBe('p2p.off');
    const dahua = r.devices.find((d) => d.deviceId === 'dsh01')!;
    expect(dahua.findings[0]).toMatchObject({ id: 'firmware.CVE-2021-33045', severity: 'critical', uncertain: true });
    await new Promise((res) => setTimeout(res, 0));
    expect(changed.length).toBe(1);
    expect((await c.securityReport('dwh01')).devices[0].deviceId).toBe('dwh01');
  });

  it('applies a fix only when asked, and keeps a finding as is', async () => {
    const c = setup();
    await c.securityAudit('dwh01');
    const after = await c.securityFix('dwh01', 'upnp.off');
    expect(after.findings.some((f) => f.id === 'upnp')).toBe(false);
    const kept = await c.securityAck('dwh01', 'p2p', true);
    expect(kept.findings.find((f) => f.id === 'p2p')!.acknowledged).toBe(true);
    // Survives a new check while the finding is the same.
    const again = (await c.securityAudit('dwh01')).devices[0];
    expect(again.findings.find((f) => f.id === 'p2p')!.acknowledged).toBe(true);
    expect((await c.securityAck('dwh01', 'p2p', false)).findings.find((f) => f.id === 'p2p')!.acknowledged).toBeFalsy();
    expect(await code(c.securityAck('dwh01', 'nope', true))).toBe(ErrorCode.NotFound);
    expect(await code(c.securityFix('dip01', 'upnp.off'))).toBe(ErrorCode.Unsupported);
    expect(await code(c.securityFix('nope', 'upnp.off'))).toBe(ErrorCode.NotFound);
  });
});
