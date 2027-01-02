// Importing a list of devices from an XML file: reading the file, what is
// wrong with each line, and what is sent for it. The file is read here and
// goes nowhere else; only the lines that are added reach the core.
//
// Two formats are read, both with one <Device …/> per device:
// - VNVR's own (<VNVRDevices>, device-list-sample.xml);
// - Dahua's. Known from one line of a user's file (name, domain, port,
//   username, password, protocol, connect); a tool that writes files for
//   SmartPSS uses title, ip and user for the same things. The root element and
//   the meaning of protocol and connect are not confirmed, so neither is
//   relied on. Its password is encoded and is not read; its port is the
//   device's own (37777 as a rule), not the HTTP port VNVR needs.

import type { AddDeviceParams, Device, Vendor } from '../core/types.ts';
import { emptyForm, toParams, validate } from './device-form.ts';

/** Marks English keys for i18n-extract; the component translates them when shown. */
const t = (key: string): string => key;

export const MAX_LIST_BYTES = 1024 * 1024;
export const MAX_LIST_DEVICES = 500;

export interface ImportRow {
  id: number;
  name: string;
  host: string;
  /** HTTP port; '' for the default, which VNVR corrects on the local network. */
  port: string;
  /** The device's own port in a Dahua file, shown to tell devices apart. */
  ownPort: string;
  username: string;
  /** '' takes the password typed once for all. */
  password: string;
  vendor: Vendor | '';
}

export interface ImportList {
  /** 'dahua': no HTTP ports, and the passwords in the file were left out. */
  format: 'vnvr' | 'dahua';
  rows: ImportRow[];
}

/** Why a file was refused; message is an English key. */
export class ListError extends Error {}

const BROKEN = t('This file is damaged or is not an XML file.');
const ENCODING = t('The text encoding of this file cannot be read. Save it as UTF-8, then choose it again.');

/** The text of the file, by its byte order mark, else the encoding it names. */
function decode(bytes: Uint8Array): string {
  let label = 'utf-8';
  if (bytes[0] === 0xff && bytes[1] === 0xfe) label = 'utf-16le';
  else if (bytes[0] === 0xfe && bytes[1] === 0xff) label = 'utf-16be';
  else if (bytes[0] === 0x3c && bytes[1] === 0) label = 'utf-16le';
  else if (bytes[0] === 0 && bytes[1] === 0x3c) label = 'utf-16be';
  else if (bytes[0] !== 0xef) {
    const head = String.fromCharCode(...bytes.subarray(0, 200));
    label = /^\s*<\?xml[^>]*\sencoding\s*=\s*["']([\w.:-]+)["']/.exec(head)?.[1] ?? 'utf-8';
    // The bytes above are not UTF-16, whatever the file says.
    if (/^utf-?16/i.test(label)) label = 'utf-8';
  }
  try {
    return new TextDecoder(label, { fatal: true }).decode(bytes);
  } catch {
    throw new ListError(ENCODING);
  }
}

const VENDORS: Vendor[] = ['dahua', 'hikvision', 'onvif'];

/** Reads a device list, or throws a ListError. */
export function parseDeviceList(bytes: Uint8Array): ImportList {
  if (bytes.length > MAX_LIST_BYTES) throw new ListError(t('This file is too large for a device list. The limit is 1 MB.'));
  const text = decode(bytes).trimStart();
  if (!text.startsWith('<')) throw new ListError(BROKEN);
  // No device list needs a DTD; entities are how an XML file reaches other
  // files or grows without end.
  if (/<!(DOCTYPE|ENTITY)/i.test(text)) throw new ListError(t('This file has a DOCTYPE, which VNVR does not open. Choose a device list file.'));
  const doc = new DOMParser().parseFromString(text, 'application/xml');
  if (!doc.documentElement || doc.getElementsByTagName('parsererror').length) throw new ListError(BROKEN);

  const own = doc.documentElement.tagName === 'VNVRDevices';
  const rows: ImportRow[] = [];
  for (const el of doc.getElementsByTagName('Device')) {
    const get = (...names: string[]) => names.map((n) => el.getAttribute(n)?.trim()).find(Boolean) ?? '';
    const host = own ? get('address') : get('domain', 'ip');
    const name = (own ? get('name') : get('name', 'title')).slice(0, 100);
    if (!host && !name) continue;
    if (rows.length === MAX_LIST_DEVICES) throw new ListError(t('This file has more than 500 devices. Split it into smaller files.'));
    const vendor = get('vendor').toLowerCase() as Vendor;
    rows.push({
      id: rows.length,
      name,
      host,
      port: own ? get('httpPort') : '',
      ownPort: own ? '' : get('port'),
      username: own ? get('username') : get('username', 'user'),
      password: own ? (el.getAttribute('password') ?? '') : '',
      vendor: own ? (VENDORS.includes(vendor) ? vendor : '') : 'dahua',
    });
  }
  if (!rows.some((r) => r.host)) throw new ListError(t('No devices were found in this file. VNVR reads device lists from Dahua software and its own sample file.'));
  return { format: own ? 'vnvr' : 'dahua', rows };
}

export type RowCheck =
  | { kind: 'ok' }
  /** In VNVR already, under this name. */
  | { kind: 'here'; name: string }
  /** The same device as an earlier line. */
  | { kind: 'repeated' }
  /** Something to correct; an English key. */
  | { kind: 'fix'; text: string };

const hostKey = (h: string) => h.trim().toLowerCase();

/** What stands in the way of adding each line, given the devices in VNVR. */
export function checkRows(rows: ImportRow[], devices: Pick<Device, 'name' | 'host' | 'port' | 'link' | 'remote'>[]): RowCheck[] {
  const here = devices.filter((d) => d.host && !d.link && !d.remote);
  const sameHost = groupByHost(rows);
  return rows.map((r) => {
    const form = { ...emptyForm(), host: r.host, port: r.port, username: r.username };
    const wrong = Object.values(validate(form))[0];
    if (wrong) return { kind: 'fix', text: wrong };
    const port = Number(r.port) || 0;
    // Without an HTTP port VNVR may find another than 80, so any port counts.
    const known = here.find((d) => hostKey(d.host) === hostKey(r.host) && (!port || d.port === port));
    if (known) return { kind: 'here', name: known.name };
    const group = sameHost.get(hostKey(r.host))!;
    // One internet address, a port for each recorder on the router.
    if (!port && new Set(group.map((x) => x.ownPort)).size > 1) return { kind: 'fix', text: t('Several devices are at this address. Enter the HTTP port of each.') };
    if (group.some((x) => x.id < r.id && (Number(x.port) || 80) === (port || 80))) return { kind: 'repeated' };
    return { kind: 'ok' };
  });
}

function groupByHost(rows: ImportRow[]): Map<string, ImportRow[]> {
  const m = new Map<string, ImportRow[]>();
  for (const r of rows) m.set(hostKey(r.host), [...(m.get(hostKey(r.host)) ?? []), r]);
  return m;
}

export const passwordOf = (r: ImportRow, shared: string): string => r.password || shared;

/** What is sent for a line. */
export function importParams(r: ImportRow, shared: string): AddDeviceParams {
  return {
    ...toParams({ ...emptyForm(), vendor: r.vendor, host: r.host, port: r.port, username: r.username, name: r.name, password: passwordOf(r, shared) }),
    source: 'bulk',
  };
}

/** The login of a line, to tell whether one that was refused has changed. */
export const loginOf = (r: ImportRow, shared: string): string => JSON.stringify([hostKey(r.host), r.port.trim(), r.username.trim(), passwordOf(r, shared)]);

/** A device added before under another address, by its serial number. */
export function sameSerial(d: Device, devices: Device[]): Device | undefined {
  const serial = (x: Device) => (x.info.serial || x.cloudSerial || '').toUpperCase();
  return serial(d) ? devices.find((x) => x.id !== d.id && !x.remote && serial(x) === serial(d)) : undefined;
}
