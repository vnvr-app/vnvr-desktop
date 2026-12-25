// The site.field.* methods in the mock core: made-up answers shaped like the
// Go core's. A device without a password is never signed in to; the password
// "wrong" is refused, so the failure states can be seen.

import { RpcError } from '../client.ts';
import { ErrorCode } from '../types.ts';
import type { SiteBook } from './site.ts';

/* eslint-disable @typescript-eslint/no-explicit-any */
export function siteFieldHandlers(book: SiteBook): Record<string, (p: any) => unknown> {
  const find = (id: string) => {
    const d = book.devices.find((x) => x.id === id);
    if (!d) throw new RpcError(ErrorCode.NotFound, 'This device is not in the site book');
    return d;
  };
  const code = (d: any) => (!d.password ? 'no_password' : d.password === 'wrong' ? 'device_auth' : '');
  const signIn = (id: string) => {
    const d = find(id);
    if (d.link === 'p2p') throw new RpcError(ErrorCode.Unsupported, 'Only a device added by address can be changed');
    if (!d.password) throw new RpcError(ErrorCode.Invalid, 'Enter the password of this device first (Edit device)');
    if (d.password === 'wrong') throw new RpcError(ErrorCode.DeviceAuth, 'Wrong user name or password');
    return d;
  };
  const host = (p: any) => {
    const h = String(p.host ?? '').trim();
    if (!h || /[/@ ?#]/.test(h)) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
    return h;
  };

  return {
    'site.field.check': (p) => {
      const d = find(p.deviceId);
      const c = code(d);
      if (c) return { reachable: false, code: c, channels: 0, online: 0, offline: [], footage: 0, searched: 0, password: '' };
      const weak = d.password === '12345';
      return { reachable: true, channels: 4, online: 3, offline: ['Back door'], footage: 3, searched: 3, clock: { driftSeconds: 185, zoneDiffers: false }, password: weak ? 'default' : '' };
    },
    'site.field.diagnose': (p) => {
      const d = find(p.deviceId);
      const c = code(d);
      const net = [
        { id: 'network', status: 'ok' },
        { id: 'subnet', status: 'ok' },
        { id: 'reach', status: 'ok', data: { sent: 4, received: 4, ms: 6 } },
        { id: 'ports', status: 'warn', data: { open: [d.port || 80], closed: [554, 8000, 37777] } },
        { id: 'onvif', status: 'ok' },
      ];
      const rest = ['channels', 'clock', 'video', 'recording', 'password'];
      if (c) return { steps: [...net, { id: 'login', status: 'fail', data: { code: c } }, ...rest.map((id) => ({ id, status: 'skip' }))] };
      return {
        vendor: d.vendor, model: d.model || 'DS-2CD1043G0', firmware: 'V5.5.0',
        steps: [
          ...net,
          { id: 'login', status: 'ok' },
          { id: 'channels', status: 'ok', data: { total: 1, online: 1 } },
          { id: 'clock', status: 'warn', data: { drift: 185, zoneDiffers: false } },
          { id: 'video', status: 'ok', data: { sub: 'h264', main: 'h265' } },
          { id: 'recording', status: 'skip' },
          { id: 'password', status: 'ok' },
        ],
      };
    },
    'site.field.audit': (p) => {
      const c = code(find(p.deviceId));
      if (c) return { code: c, findings: [], checked: [] };
      return { checked: ['p2p', 'upnp', 'http'], findings: [{ id: 'upnp', severity: 'warn', title: 'UPnP can open ports on your router', fix: 'Turn UPnP off on the device.' }] };
    },
    'site.field.ping': (p) => (host(p), { sent: 4, received: 4, ms: 8 }),
    'site.field.ports': (p) => (host(p), { ports: (p.ports ?? [80, 443, 554, 8000, 37777]).map((port: number) => ({ port, open: port === 80 || port === 554 })) }),
    'site.field.trace': (p) => ({ supported: true, reached: true, hops: [{ ttl: 1, ip: '192.168.1.1', ms: 2 }, { ttl: 2 }, { ttl: 3, ip: host(p), ms: 14 }] }),
    'site.field.wan': () => ({ publicIp: '203.0.113.7' }),
    'site.field.connect': (p) => {
      const d = signIn(p.deviceId);
      return {
        vendor: d.vendor || 'onvif', info: {},
        caps: { password: true, network: true, viewer: (d.vendor || 'onvif') === 'onvif' },
        network: { dhcp: false, address: d.host, mask: '255.255.255.0', gateway: '192.168.1.1', dns1: '192.168.1.1', dns2: '', mac: d.mac },
      };
    },
    'site.field.clockSync': (p) => (signIn(p.deviceId), {}),
    'site.field.password': (p) => {
      signIn(p.deviceId).password = p.newPassword;
      return { verified: true };
    },
    'site.field.network': (p) => {
      signIn(p.deviceId).host = p.network.address;
      return { state: 'back', host: p.network.address };
    },
    'site.field.viewer': (p) => (signIn(p.deviceId), {}),
  };
}
