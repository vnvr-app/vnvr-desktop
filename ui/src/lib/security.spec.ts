import { describe, expect, it } from 'vitest';
import type { DeviceSecurity, SecurityFinding } from '../core/types.ts';
import { actionCopy, bySeverity, countFindings, findingCopy, openFindings } from './security.ts';

const f = (id: string, severity: SecurityFinding['severity'], extra: Partial<SecurityFinding> = {}): SecurityFinding => ({
  id, severity, title: `core ${id}`, fix: 'core fix {x}', ...extra,
});

describe('security copy', () => {
  it('uses its own copy with the params', () => {
    expect(findingCopy(f('upnp', 'warn', { params: { ports: '8080→80 (HTTP)' } })).detail).toContain('8080→80 (HTTP)');
    expect(findingCopy(f('upnp', 'warn')).title).toBe('UPnP can open ports on your router');
    expect(findingCopy(f('p2p', 'info', { action: 'p2p.off', params: { service: 'Easy4IP' } })).detail).toContain('Easy4IP');
    expect(findingCopy(f('p2p', 'info', { detail: "VNVR reaches this device through the vendor's cloud ({service}), so it stays on.", params: { service: 'Easy4IP' } })).fix).toMatch(/^Nothing to do/);
    const fw = findingCopy(f('firmware.CVE-2021-36260', 'critical', { uncertain: true, params: { cve: 'CVE-2021-36260', cvss: '9.8', before: '2021-06-28', build: '2020-01-01' } }));
    expect(fw.title).toBe('Firmware may have a known vulnerability');
    expect(fw.detail).toContain('CVE-2021-36260');
    expect(fw.detail).toContain('2020-01-01');
  });

  it('falls back to the core text for unknown findings', () => {
    expect(findingCopy(f('future.check', 'warn', { params: { x: '1' } }))).toEqual({ title: 'core future.check', detail: '', fix: 'core fix 1' });
  });

  it('counts open findings only', () => {
    const r: DeviceSecurity = { deviceId: 'd', checkedAt: '', checked: [], findings: [f('a', 'info'), f('b', 'warn', { acknowledged: true }), f('c', 'critical')] };
    expect(openFindings(r).map((x) => x.id)).toEqual(['a', 'c']);
    expect(countFindings([r, undefined])).toEqual({ critical: 1, warn: 0, info: 1, total: 2 });
    expect([f('a', 'info'), f('c', 'critical'), f('b', 'warn')].sort(bySeverity).map((x) => x.id)).toEqual(['c', 'b', 'a']);
  });

  it('says what stops working before a fix', () => {
    expect(actionCopy('p2p.off', 'Hik-Connect').body).toContain('Hik-Connect');
    expect(actionCopy('p2p.off').stops).toMatch(/phone app/);
    expect(actionCopy('upnp.off').stops).toMatch(/DDNS/);
  });
});
