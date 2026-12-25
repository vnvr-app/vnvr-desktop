import { describe, expect, it } from 'vitest';
import type { NetHost } from '../core/index.ts';
import { countKinds, filterHosts, hostTitle, toFound, webUrl, activatable, activationProblem } from './tools.ts';

const cam: NetHost = { ip: '192.168.1.64', mac: '44:19:b6:00:00:01', kind: 'camera', vendor: 'hikvision', model: 'DS-2CD2143G2-I', port: 80, ports: [80, 554], via: ['sadp', 'tcp'], interface: 'en0' };
const nvr: NetHost = { ip: '192.168.1.108', kind: 'recorder', vendor: 'dahua', model: 'NVR4108', port: 8080, via: ['dhip'], interface: 'en0' };
const router: NetHost = { ip: '192.168.1.1', kind: 'router', hostname: 'router.lan', maker: 'TP-Link', ports: [53, 443], via: ['tcp', 'arp'] };
const self: NetHost = { ip: '192.168.1.10', kind: 'computer', ports: [80], via: ['self'], self: true };
const bare: NetHost = { ip: '192.168.1.50', kind: 'other', via: ['arp'] };

describe('tools', () => {
  it('filters by kind and search text', () => {
    const all = [cam, nvr, router, self, bare];
    expect(filterHosts(all, 'cameras', '')).toEqual([cam, nvr]);
    expect(filterHosts(all, 'other', '')).toEqual([router, self, bare]);
    expect(filterHosts(all, 'all', 'tp-link')).toEqual([router]);
    expect(filterHosts(all, 'all', '44:19')).toEqual([cam]);
    expect(filterHosts(all, 'all', ' 1.108 ')).toEqual([nvr]);
    expect(countKinds(all)).toEqual({ cameras: 2, other: 3 });
  });

  it('finds the web page', () => {
    expect(webUrl(cam)).toBe('http://192.168.1.64');
    expect(webUrl(nvr)).toBe('http://192.168.1.108:8080');
    expect(webUrl(router)).toBe('https://192.168.1.1');
    expect(webUrl(self)).toBeNull();
    expect(webUrl(bare)).toBeNull();
  });

  it('titles a row', () => {
    expect(hostTitle(cam, '?')).toBe('DS-2CD2143G2-I · Hikvision');
    expect(hostTitle(router, '?')).toBe('router.lan');
    expect(hostTitle(bare, 'Unknown device')).toBe('Unknown device');
    expect(hostTitle({ ...bare, brand: 'xmeye', kind: 'camera' }, 'Unknown device')).toMatch(/^Unknown device · /);
  });

  it('hands a camera to the Add device dialog', () => {
    expect(toFound(cam)).toMatchObject({ via: 'sadp', vendor: 'hikvision', host: '192.168.1.64', port: 80, interface: 'en0' });
    expect(toFound(bare).via).toBe('port');
  });
});

describe('activation', () => {
  const hik: NetHost = { ip: '192.168.1.64', via: [], kind: 'camera', vendor: 'hikvision', activated: false };
  const dahua: NetHost = { ip: '192.168.1.108', via: [], kind: 'camera', vendor: 'dahua', activated: false, mac: 'aa:bb:cc:00:11:22' };
  it('offers Hikvision by address and Dahua only with a MAC', () => {
    expect(activatable(hik)).toBe(true);
    expect(activatable(dahua)).toBe(true);
    expect(activatable({ ...dahua, mac: undefined })).toBe(false);
    expect(activatable({ ...hik, activated: true })).toBe(false);
    expect(activatable({ ...hik, activated: undefined })).toBe(false);
    expect(activatable({ ...hik, vendor: 'onvif' })).toBe(false);
  });
  it('keeps Hikvision passwords to 16 characters', () => {
    expect(activationProblem(hik, 'Abcdefgh12345!@#')).toBe('');
    expect(activationProblem(hik, 'Abcdefgh12345!@#x')).toBe('Hikvision devices take 8 to 16 characters.');
    expect(activationProblem(dahua, 'Abcdefgh12345!@#x')).toBe('');
    expect(activationProblem(dahua, 'admin123')).toBe('The password must not contain the user name.');
  });
});
