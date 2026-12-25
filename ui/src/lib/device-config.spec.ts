import { describe, expect, it } from 'vitest';
import { checkEncoding, checkNetwork, checkPorts, ipRange, maskBits, maskOf, netDiff, passwordProblem, zoneLabel } from './device-config.ts';
import type { EncodeConfig, NetConfig } from '../core/types.ts';

const net: NetConfig = { dhcp: false, address: '192.168.1.64', mask: '255.255.255.0', gateway: '192.168.1.1', dns1: '8.8.8.8', dns2: '' };
const fields = (l: { field: string }[]) => l.map((i) => i.field);

describe('device config checks', () => {
  it('masks', () => {
    expect(maskBits('255.255.255.0')).toBe(24);
    expect(maskBits('255.255.254.0')).toBe(23);
    expect(maskBits('255.0.255.0')).toBeNull();
    expect(maskBits('255.255.255.255')).toBeNull();
    expect(maskOf(20)).toBe('255.255.240.0');
  });

  it('network', () => {
    expect(checkNetwork(net, net).ok).toBe(true);
    expect(fields(checkNetwork(net, { ...net, address: '192.168.1.300' }).errors)).toContain('address');
    expect(fields(checkNetwork(net, { ...net, gateway: '192.168.2.1' }).errors)).toContain('gateway');
    expect(fields(checkNetwork(net, { ...net, address: '192.168.1.0' }).errors)).toContain('address');
    expect(fields(checkNetwork(net, { ...net, address: '192.168.1.200' }, ['192.168.1.200']).errors)).toContain('address');
    const dhcp = checkNetwork(net, { ...net, dhcp: true });
    expect(dhcp.ok).toBe(true);
    expect(fields(dhcp.warnings)).toContain('dhcp');
    expect(fields(checkNetwork(net, { ...net, dns1: 'dns.google' }).errors)).toContain('dns1');
  });

  it('ports: duplicates count unchanged ports', () => {
    const old = { http: 80, https: 443, rtsp: 554, sdk: 8000 };
    expect(checkPorts(old, { http: 554, https: 0, rtsp: 0, sdk: 0 }).ok).toBe(false);
    const r = checkPorts(old, { http: 8080, https: 0, rtsp: 0, sdk: 0 });
    expect(r.ok).toBe(true);
    expect(fields(r.warnings)).toEqual(['http']);
  });

  it('encoding against the device options', () => {
    const e: EncodeConfig = {
      main: { codec: 'h265', width: 1920, height: 1080, fps: 25, bitrateKbps: 4096, bitrateMode: 'vbr', gop: 50 },
      sub: { codec: 'h264', width: 640, height: 360, fps: 15, bitrateKbps: 512, bitrateMode: 'vbr', gop: 30 },
      mainOptions: { codecs: ['h264', 'h265'], resolutions: [{ w: 1920, h: 1080 }], maxFps: 25, minKbps: 256, maxKbps: 8192 },
    };
    expect(checkEncoding(e, e).ok).toBe(true);
    expect(fields(checkEncoding({ ...e, main: { ...e.main, fps: 30 } }, e).errors)).toContain('main.fps');
    expect(fields(checkEncoding({ ...e, main: { ...e.main, width: 1280, height: 720 } }, e).errors)).toContain('main.resolution');
    expect(fields(checkEncoding({ ...e, sub: { ...e.sub, codec: 'h265' } }, e).warnings)).toContain('sub.codec');
  });

  it('passwords', () => {
    expect(passwordProblem('short', '')).not.toBe('');
    expect(passwordProblem('alllowercase', '')).not.toBe('');
    expect(passwordProblem('admin-Pass1', 'admin')).not.toBe('');
    expect(passwordProblem('Kho-2026x', 'admin')).toBe('');
  });

  it('diff and labels', () => {
    expect(netDiff(net, { ...net, address: '192.168.1.70' })).toEqual([{ label: 'IP address', from: '192.168.1.64', to: '192.168.1.70' }]);
    expect(zoneLabel(7 * 3600)).toBe('UTC+07:00');
    expect(zoneLabel(-3.5 * 3600)).toBe('UTC−03:30');
  });

  it('IP ranges skip taken addresses and stay in the subnet', () => {
    expect(ipRange('192.168.1.100', 3, '255.255.255.0', ['192.168.1.101'])).toEqual(['192.168.1.100', '192.168.1.102', '192.168.1.103']);
    expect(ipRange('192.168.1.253', 5, '255.255.255.0')).toEqual(['192.168.1.253', '192.168.1.254']);
  });
});
