// Device configuration helpers: the same
// checks the core makes, run as the installer types, and the old/new diff
// shown before a write. The core checks again; it is the authority.

import type { ConfigCheck, ConfigIssue, EncodeConfig, NetConfig, PortConfig, StreamConfig, StreamOptions, TimeConfig } from '../core/types.ts';

export function parseIPv4(s: string): number | null {
  const m = /^\s*(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\s*$/.exec(s);
  if (!m) return null;
  let v = 0;
  for (let i = 1; i <= 4; i++) {
    const n = Number(m[i]);
    if (n > 255 || (m[i].length > 1 && m[i].startsWith('0'))) return null;
    v = v * 256 + n;
  }
  return v;
}

export function formatIPv4(v: number): string {
  return [24, 16, 8, 0].map((s) => Math.floor(v / 2 ** s) % 256).join('.');
}

/** Prefix length of a contiguous mask (1–30), or null. */
export function maskBits(s: string): number | null {
  const v = parseIPv4(s);
  if (v === null || v === 0) return null;
  const bits = v.toString(2).padStart(32, '0');
  if (!/^1+0*$/.test(bits)) return null;
  const n = bits.indexOf('0') === -1 ? 32 : bits.indexOf('0');
  return n >= 1 && n <= 30 ? n : null;
}

export function maskOf(bits: number): string {
  return formatIPv4(bits === 0 ? 0 : (2 ** 32 - 2 ** (32 - bits)) >>> 0);
}

/** Network address of addr/bits. */
export function networkOf(addr: number, bits: number): number {
  const size = 2 ** (32 - bits);
  return addr - (addr % size);
}

export function sameSubnet(a: number, b: number, bits: number): boolean {
  return networkOf(a, bits) === networkOf(b, bits);
}

class Check {
  errors: ConfigIssue[] = [];
  warnings: ConfigIssue[] = [];
  err(field: string, message: string, params?: Record<string, string>) {
    this.errors.push({ field, message, params });
  }
  warn(field: string, message: string, params?: Record<string, string>) {
    this.warnings.push({ field, message, params });
  }
  done(): ConfigCheck {
    return { ok: this.errors.length === 0, errors: this.errors, warnings: this.warnings };
  }
}

/**
 * Checks a network configuration. `others` are the hosts of the other
 * devices in VNVR. The core adds the "address answers on the LAN" and "this
 * computer is not on that subnet" warnings.
 */
export function checkNetwork(old: NetConfig, n: NetConfig, others: string[] = []): ConfigCheck {
  const c = new Check();
  if (!n.dhcp) {
    const addr = parseIPv4(n.address);
    const bits = maskBits(n.mask);
    if (addr === null) c.err('address', 'Enter an IPv4 address, like 192.168.1.64.');
    if (bits === null) c.err('mask', 'Enter a valid subnet mask, like 255.255.255.0.');
    if (addr !== null && bits !== null) {
      const net = networkOf(addr, bits);
      const last = net + 2 ** (32 - bits) - 1;
      const first = Math.floor(addr / 2 ** 24);
      if (first === 0 || first === 127 || first >= 224 || (first === 169 && Math.floor(addr / 2 ** 16) % 256 === 254)) {
        c.err('address', 'This address cannot be used by a device.');
      } else if (addr === net || addr === last) {
        c.err('address', 'This is the network or broadcast address of the subnet.');
      }
      if (n.gateway.trim()) {
        const gw = parseIPv4(n.gateway);
        const subnet = `${formatIPv4(net)}/${bits}`;
        if (gw === null) c.err('gateway', 'Enter an IPv4 address, like 192.168.1.1.');
        else if (!sameSubnet(gw, addr, bits)) c.err('gateway', 'The gateway must be in the same subnet as the address ({subnet}).', { subnet });
        else if (gw === addr) c.err('gateway', "The gateway cannot be the device's own address.");
      } else {
        c.warn('gateway', 'Without a gateway the device cannot reach the internet or other subnets.');
      }
      const a = formatIPv4(addr);
      if (a !== old.address && others.includes(a)) c.err('address', 'Another device in VNVR already uses {address}.', { address: a });
    }
  } else if (!old.dhcp) {
    c.warn('dhcp', 'With DHCP the router chooses the address and may change it. VNVR finds the device again by a LAN scan, which needs the computer on the same network.');
  }
  for (const f of ['dns1', 'dns2'] as const) {
    if (n[f].trim() && parseIPv4(n[f]) === null) c.err(f, 'Enter an IPv4 address, like 8.8.8.8.');
  }
  if (!n.dhcp && !n.dns1.trim() && !n.dns2.trim()) c.warn('dns1', 'Without DNS the device cannot find servers by name (NTP time, cloud, e-mail).');
  return c.done();
}

export function checkPorts(old: PortConfig, n: PortConfig): ConfigCheck {
  const c = new Check();
  const seen = new Map<number, string>();
  for (const f of ['http', 'https', 'rtsp', 'sdk'] as const) {
    const v = n[f] || old[f];
    if (!v) continue;
    if (!Number.isInteger(v) || v < 1 || v > 65535) {
      c.err(f, 'Enter a port from 1 to 65535.');
      continue;
    }
    const other = seen.get(v);
    if (other) c.err(n[f] ? f : other, 'This port is already used by {other}.', { other: (n[f] ? other : f).toUpperCase() });
    seen.set(v, f);
  }
  if (n.rtsp && n.rtsp !== old.rtsp) c.warn('rtsp', 'VNVR and most apps play video on the RTSP port. After changing it, apps that use the old port stop showing video.');
  if (n.http && n.http !== old.http) c.warn('http', 'VNVR follows the device to the new web port. Other apps and bookmarks need the new port too.');
  return c.done();
}

export function checkTime(n: TimeConfig): ConfigCheck {
  const c = new Check();
  if (n.ntpEnabled) {
    const s = n.ntpServer.trim();
    if (!s || /[\s/\\@]/.test(s) || s.length > 253) c.err('ntpServer', 'Enter a time server name or address, like pool.ntp.org.');
    if (n.ntpPort && (n.ntpPort < 1 || n.ntpPort > 65535)) c.err('ntpPort', 'Enter a port from 1 to 65535.');
    if (n.ntpIntervalMin < 0 || n.ntpIntervalMin > 7 * 24 * 60) c.err('ntpIntervalMin', 'Enter an interval up to one week.');
  }
  return c.done();
}

function checkStream(c: Check, name: string, s: StreamConfig, o?: StreamOptions) {
  const maxFps = o?.maxFps || 120;
  if (!(s.fps >= 1 && s.fps <= maxFps)) c.err(`${name}.fps`, 'Enter a frame rate from 1 to {max}.', { max: String(maxFps) });
  const min = o?.maxKbps ? (o.minKbps ?? 16) : 16;
  const max = o?.maxKbps || 65536;
  if (!(s.bitrateKbps >= min && s.bitrateKbps <= max)) c.err(`${name}.bitrate`, 'Enter a bitrate from {min} to {max} Kbps.', { min: String(min), max: String(max) });
  const maxGop = o?.maxGop || 1000;
  if (s.gop < 0 || s.gop > maxGop) c.err(`${name}.gop`, 'Enter an I-frame interval up to {max} frames.', { max: String(maxGop) });
  if (o?.codecs?.length && !o.codecs.includes(s.codec)) c.err(`${name}.codec`, 'The device does not offer this codec.');
  if (o?.resolutions?.length && !o.resolutions.some((r) => r.w === s.width && r.h === s.height)) c.err(`${name}.resolution`, 'The device does not offer this resolution.');
  if (s.gop > 0 && s.fps > 0 && s.gop > s.fps * 4) c.warn(`${name}.gop`, 'A long I-frame interval makes live video and playback slower to start. About twice the frame rate is a good value.');
}

export function checkEncoding(n: EncodeConfig, opts: EncodeConfig): ConfigCheck {
  const c = new Check();
  checkStream(c, 'main', n.main, opts.mainOptions);
  checkStream(c, 'sub', n.sub, opts.subOptions);
  if (n.main.width > 0 && n.sub.width * n.sub.height > n.main.width * n.main.height) c.warn('sub.resolution', 'The sub stream is larger than the main stream. VNVR shows the sub stream in grids and on phones.');
  if (n.sub.codec === 'h265') c.warn('sub.codec', 'Some browsers and phones cannot play H.265. H.264 on the sub stream plays everywhere.');
  return c.done();
}

/** Name or channel title: 1–32 characters, none the devices reject. */
export function checkTitle(field: 'name' | 'channelTitle', s: string): ConfigCheck {
  const c = new Check();
  const v = s.trim();
  const bad = field === 'name' ? /[&<>"'\\]/ : /[&<>"\\]/;
  if (!v || [...v].length > 32 || bad.test(v)) {
    c.err(field, field === 'name' ? 'Use 1 to 32 characters, without & < > " \' or \\.' : 'Use 1 to 32 characters, without & < > " or \\.');
  }
  return c.done();
}

/** Mirrors the core's password rules (devtools.PasswordProblem). */
export function passwordProblem(pw: string, user: string): string {
  const n = [...pw].length;
  if (n < 8 || n > 32) return 'Use 8 to 32 characters.';
  if (/[^\x21-\x7e]/.test(pw)) return 'Use letters, digits and symbols from the keyboard, without spaces or accents.';
  const kinds = [/[a-z]/, /[A-Z]/, /[0-9]/, /[^a-zA-Z0-9]/].filter((r) => r.test(pw)).length;
  if (kinds < 2) return 'Mix at least two of: lower case, upper case, digits, symbols.';
  if (user && pw.toLowerCase().includes(user.toLowerCase())) return 'The password must not contain the user name.';
  return '';
}

export interface DiffRow {
  /** English label, a t() key. */
  label: string;
  from: string;
  to: string;
}

const yes = (b: boolean) => (b ? 'On' : 'Off');

export function netDiff(a: NetConfig, b: NetConfig): DiffRow[] {
  const rows: DiffRow[] = [];
  const add = (label: string, from: string, to: string) => from !== to && rows.push({ label, from, to });
  add('DHCP', yes(a.dhcp), yes(b.dhcp));
  if (!b.dhcp) {
    add('IP address', a.address, b.address);
    add('Subnet mask', a.mask, b.mask);
    add('Gateway', a.gateway, b.gateway);
  }
  add('Primary DNS', a.dns1, b.dns1);
  add('Secondary DNS', a.dns2, b.dns2);
  return rows;
}

export function portDiff(a: PortConfig, b: PortConfig): DiffRow[] {
  const rows: DiffRow[] = [];
  for (const [k, label] of [['http', 'HTTP port'], ['https', 'HTTPS port'], ['rtsp', 'RTSP port'], ['sdk', 'SDK port']] as const) {
    if (b[k] && a[k] !== b[k]) rows.push({ label, from: String(a[k] || '—'), to: String(b[k]) });
  }
  return rows;
}

export function zoneLabel(offsetSec: number): string {
  const sign = offsetSec < 0 ? '−' : '+';
  const m = Math.abs(offsetSec) / 60;
  return `UTC${sign}${String(Math.floor(m / 60)).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`;
}

/** Time zones offered: whole and the common half/quarter hours. */
export const ZONES: number[] = [
  -12, -11, -10, -9.5, -9, -8, -7, -6, -5, -4, -3.5, -3, -2, -1, 0, 1, 2, 3, 3.5, 4, 4.5, 5, 5.5, 5.75, 6, 6.5, 7, 8, 8.75, 9, 9.5, 10, 10.5, 11, 12, 12.75, 13, 14,
].map((h) => h * 3600);

export function timeDiff(a: TimeConfig, b: TimeConfig): DiffRow[] {
  const rows: DiffRow[] = [];
  const add = (label: string, from: string, to: string) => from !== to && rows.push({ label, from, to });
  add('Sync with a time server', yes(a.ntpEnabled), yes(b.ntpEnabled));
  if (b.ntpEnabled) {
    add('Time server', a.ntpServer, b.ntpServer);
    add('Sync every (minutes)', String(a.ntpIntervalMin), String(b.ntpIntervalMin));
  }
  if (b.hasOffset) add('Time zone', zoneLabel(a.offsetSec), zoneLabel(b.offsetSec));
  if (b.hasDst) add('Daylight saving time', yes(a.dst), yes(b.dst));
  return rows;
}

export function streamLabel(s: StreamConfig): string {
  return `${s.codec.toUpperCase()} · ${s.width}×${s.height} · ${s.fps} fps · ${s.bitrateKbps} Kbps${s.bitrateMode ? ` ${s.bitrateMode.toUpperCase()}` : ''}${s.gop ? ` · I ${s.gop}` : ''}`;
}

export function encodeDiff(a: EncodeConfig, b: EncodeConfig): DiffRow[] {
  const rows: DiffRow[] = [];
  const as = streamLabel(a.main);
  const bs = streamLabel(b.main);
  if (as !== bs) rows.push({ label: 'HD stream', from: as, to: bs });
  const asub = streamLabel(a.sub);
  const bsub = streamLabel(b.sub);
  if (asub !== bsub) rows.push({ label: 'SD stream', from: asub, to: bsub });
  return rows;
}

/**
 * Addresses for a range of new devices: count addresses from start, skipping
 * the network and broadcast addresses, the gateway and taken ones.
 */
export function ipRange(start: string, count: number, mask: string, skip: string[] = []): string[] {
  const s = parseIPv4(start);
  const bits = maskBits(mask);
  if (s === null || bits === null || count < 1) return [];
  const net = networkOf(s, bits);
  const last = net + 2 ** (32 - bits) - 1;
  const taken = new Set(skip.map(parseIPv4).filter((v): v is number => v !== null));
  const out: string[] = [];
  for (let v = s; v < last && out.length < count; v++) {
    if (v === net || taken.has(v)) continue;
    out.push(formatIPv4(v));
  }
  return out;
}
