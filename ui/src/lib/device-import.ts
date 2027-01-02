// Adding many devices from a list, typed or read from a file: reading the
// file, what is wrong with each line, and what is sent for it. The file is
// read here and goes nowhere else; only the lines that are added reach the core.
//
// A CSV or TXT file has one device per line, its fields separated by commas,
// semicolons or tabs: name, address, httpPort, username, password, vendor. A
// first line with these names may put them in another order
// (device-list-sample.csv). With no separator, each line is an address.
//
// Two XML formats are read, both with one <Device …/> per device:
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

/** A line to type in; the next one starts with the same user name and type. */
export const emptyRow = (id: number, like?: ImportRow): ImportRow => ({ id, name: '', host: '', port: '', ownPort: '', username: like?.username || 'admin', password: '', vendor: like?.vendor ?? '' });

/** Nothing was typed in it. */
export const isBlank = (r: ImportRow): boolean => !r.name.trim() && !r.host.trim() && !r.port.trim() && !r.password;

/** Why a file was refused; message is an English key. */
export class ListError extends Error {}

const BROKEN = t('This file is damaged or is not an XML file.');
const NONE = t('No devices were found in this file. Use a device list from Dahua software, or write one like the sample file.');
const MANY = t('This list has more than 500 devices. Split it into smaller ones.');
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

/** The types a line can have; '' is detected. */
export const VENDORS: Vendor[] = ['dahua', 'hikvision', 'onvif'];

/** Reads a device list, or throws a ListError. */
export function parseDeviceList(bytes: Uint8Array): ImportRow[] {
  if (bytes.length > MAX_LIST_BYTES) throw new ListError(t('This file is too large for a device list. The limit is 1 MB.'));
  // .xlsx is a ZIP file, .xls an OLE one.
  if ((bytes[0] === 0x50 && bytes[1] === 0x4b) || (bytes[0] === 0xd0 && bytes[1] === 0xcf)) throw new ListError(t('This is an Excel file. In Excel, save it as CSV UTF-8, then choose that file.'));
  const text = decode(bytes).trimStart();
  return text.startsWith('<') ? parseXml(text) : parseLines(text);
}

/** What the first line may call each field, lower case without spaces. */
const COLUMNS: Record<string, keyof ImportRow> = {
  name: 'name', title: 'name', 'tên': 'name', 'tênthiếtbị': 'name',
  address: 'host', ip: 'host', ipaddress: 'host', host: 'host', domain: 'host', 'địachỉ': 'host', 'địachỉip': 'host',
  httpport: 'port', 'cổnghttp': 'port',
  // As in a Dahua file, a plain "port" is not known to be the HTTP one.
  port: 'ownPort', 'cổng': 'ownPort',
  username: 'username', user: 'username', 'tênđăngnhập': 'username',
  password: 'password', 'mậtkhẩu': 'password',
  vendor: 'vendor', type: 'vendor', 'loại': 'vendor', 'hãng': 'vendor',
};
const ORDER: (keyof ImportRow)[] = ['name', 'host', 'port', 'username', 'password', 'vendor'];

/** Splits text into lines of fields; a field in quotes may hold anything. */
function fields(text: string, sep: string): string[][] {
  const out: string[][] = [];
  let line: string[] = [];
  let cur = '';
  let quoted = false; // inside quotes
  let was = false; // this field had quotes: kept as written
  const endField = () => {
    line.push(was ? cur : cur.trim());
    cur = '';
    was = false;
  };
  const endLine = () => {
    endField();
    if (line.some(Boolean)) out.push(line);
    line = [];
  };
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (quoted) {
      if (c !== '"') cur += c;
      else if (text[i + 1] === '"') cur += text[++i];
      else quoted = false;
    } else if (c === '"' && !was && !cur.trim()) {
      quoted = was = true;
      cur = '';
    } else if (c === sep) endField();
    else if (c === '\n' || c === '\r') endLine();
    else if (!was || c.trim()) cur += c;
  }
  if (quoted) throw new ListError(t('A quotation mark in this file is not closed.'));
  endLine();
  return out;
}

const vendorOf = (s: string): Vendor | '' => VENDORS.find((v) => v === s.trim().toLowerCase()) ?? '';

function parseLines(text: string): ImportRow[] {
  const first = text.split(/[\r\n]/, 1)[0].replace(/"[^"]*"/g, '');
  const count = (c: string) => first.split(c).length;
  const sep = ['\t', ';', ','].reduce((a, b) => (count(b) > count(a) ? b : a));
  const lines = fields(text, sep);
  let order = count(sep) > 1 ? ORDER : (['host'] as (keyof ImportRow)[]);
  const named = (lines[0] ?? []).map((x) => COLUMNS[x.normalize('NFC').toLowerCase().replace(/[\s_-]/g, '')]);
  if (named.includes('host')) {
    order = named;
    lines.shift();
  }
  if (lines.length > MAX_LIST_DEVICES) throw new ListError(MANY);
  const rows = lines.map((cells, id) => {
    const get = (k: keyof ImportRow) => cells[order.indexOf(k)] ?? '';
    return { id, name: get('name').slice(0, 100), host: get('host'), port: get('port'), ownPort: get('ownPort'), username: get('username') || 'admin', password: get('password'), vendor: vendorOf(get('vendor')) };
  });
  // Some other text file: nothing in it is an address.
  if (!rows.some((r) => /[.:]/.test(r.host) && !validate({ ...emptyForm(), host: r.host }).host)) throw new ListError(NONE);
  return rows;
}

function parseXml(text: string): ImportRow[] {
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
    if (rows.length === MAX_LIST_DEVICES) throw new ListError(MANY);
    rows.push({
      id: rows.length,
      name,
      host,
      port: own ? get('httpPort') : '',
      ownPort: own ? '' : get('port'),
      username: own ? get('username') : get('username', 'user'),
      password: own ? (el.getAttribute('password') ?? '') : '',
      vendor: own ? vendorOf(get('vendor')) : 'dahua',
    });
  }
  if (!rows.some((r) => r.host)) throw new ListError(NONE);
  return rows;
}

export type RowCheck =
  | { kind: 'ok' }
  /** No address yet. */
  | { kind: 'empty' }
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
    if (!r.host.trim()) return { kind: 'empty' };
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
