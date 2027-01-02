import { describe, expect, it } from 'vitest';
import sample from './device-list-sample.xml?raw';
import csvSample from './device-list-sample.csv?raw';
import { MAX_LIST_BYTES, MAX_LIST_DEVICES, checkRows, emptyRow, importParams, isBlank, loginOf, parseDeviceList, sameSerial, type ImportRow } from './device-import.ts';
import { runQueue, type BatchState } from './device-batch.ts';
import { CoreClient, ErrorCode, RpcError } from '../core/index.ts';
import { MockCore } from '../core/mock/index.ts';
import type { Device } from '../core/types.ts';

const bytes = (s: string) => new TextEncoder().encode(s);
const parse = (s: string) => parseDeviceList(bytes(s));
const dahua = (...lines: string[]) => `<?xml version="1.0" encoding="UTF-8"?><Devices>${lines.join('')}</Devices>`;
const line = (name: string, domain: string, port = '37777') => `<Device name="${name}" domain="${domain}" port="${port}" username="admin" password="ENCODED" protocol="1" connect="0"/>`;
const utf16 = (s: string, big = false) => {
  const out = new Uint8Array(s.length * 2);
  const v = new DataView(out.buffer);
  for (let i = 0; i < s.length; i++) v.setUint16(i * 2, s.charCodeAt(i), !big);
  return out;
};
const device = (o: Partial<Device>): Device => ({ id: 'x', name: 'Kho', host: '', port: 80, info: { vendor: 'dahua', channelCount: 1 }, channels: [], ...o }) as Device;

describe('reading a device list', () => {
  it('reads the sample file', () => {
    const rows = parse(sample);
    expect(rows).toHaveLength(3);
    expect(rows[0]).toMatchObject({ name: 'Kho hàng', host: '192.0.2.10', port: '80', username: 'admin', password: 'example-password', vendor: 'dahua' });
    expect(rows[1].password).toBe('');
    expect(rows[2].vendor).toBe('hikvision');
    expect(checkRows(rows, []).every((c) => c.kind === 'ok')).toBe(true);
  });

  it('reads a Dahua line without its password, and keeps its port apart', () => {
    const rows = parse(dahua(line('ABC &amp; D', '192.0.2.20', '37800')));
    expect(rows[0]).toEqual({ id: 0, name: 'ABC & D', host: '192.0.2.20', port: '', ownPort: '37800', username: 'admin', password: '', vendor: 'dahua' });
    expect(importParams(rows[0], 'typed')).toEqual({ host: '192.0.2.20', vendor: 'dahua', username: 'admin', password: 'typed', name: 'ABC & D', source: 'bulk' });
  });

  it('reads devices inside groups, with the other names for the same fields', () => {
    const rows = parse('<Organization><Department name="root"><Device title="Kho" ip="192.0.2.21" port="37777" user="viewer" password="x"></Device></Department></Organization>');
    expect(rows[0]).toMatchObject({ name: 'Kho', host: '192.0.2.21', username: 'viewer', password: '' });
  });

  it('reads other encodings', () => {
    const text = dahua(line('Cổng sau', '192.0.2.22')).replace('UTF-8', 'UTF-16');
    expect(parseDeviceList(utf16(`\uFEFF${text}`))[0].name).toBe('Cổng sau');
    expect(parseDeviceList(utf16(`\uFEFF${text}`, true))[0].name).toBe('Cổng sau');
    expect(parseDeviceList(utf16(text))[0].name).toBe('Cổng sau');
    expect(parse(`\uFEFF${dahua(line('Cổng', '192.0.2.22'))}`)[0].name).toBe('Cổng');
    // "仓库" in GB2312.
    const [a, b] = dahua(line('@', '192.0.2.22')).replace('UTF-8', 'GB2312').split('@');
    expect(parseDeviceList(new Uint8Array([...bytes(a), 0xb2, 0xd6, 0xbf, 0xe2, ...bytes(b)]))[0].name).toBe('仓库');
    // Not what it says it is.
    expect(() => parseDeviceList(new Uint8Array([...bytes('<a>'), 0xb2, 0xd6, ...bytes('</a>')]))).toThrow(/encoding/);
    expect(() => parse('<?xml version="1.0" encoding="x-none"?><a/>')).toThrow(/encoding/);
  });

  it('says what is wrong with other files', () => {
    expect(() => parse('')).toThrow(/No devices/);
    expect(() => parse('Dear all,\nsee you on Monday, as agreed.')).toThrow(/No devices/);
    expect(() => parse('A,"192.0.2.1')).toThrow(/quotation/);
    expect(() => parse('PK\u0003\u0004')).toThrow(/Excel/);
    expect(() => parse(dahua(line('A', '192.0.2.1')).slice(0, -12))).toThrow(/damaged/);
    expect(() => parse('<html><body>Hi</body></html>')).toThrow(/No devices/);
    expect(() => parse('<Devices><Device id="1"/></Devices>')).toThrow(/No devices/);
  });

  it('refuses entities, and files or lists that are too large', () => {
    expect(() => parse('<!DOCTYPE a [<!ENTITY x SYSTEM "file:///etc/passwd">]><a><Device name="&x;" domain="192.0.2.1"/></a>')).toThrow(/DOCTYPE/);
    expect(() => parse('<a>&x;</a>')).toThrow(/damaged/);
    expect(() => parseDeviceList(new Uint8Array(MAX_LIST_BYTES + 1))).toThrow(/too large/);
    const many = (n: number) => dahua(...Array.from({ length: n }, (_, i) => line(`A${i}`, `a${i}.example.com`)));
    expect(parse(many(MAX_LIST_DEVICES))).toHaveLength(MAX_LIST_DEVICES);
    expect(() => parse(many(MAX_LIST_DEVICES + 1))).toThrow(/500/);
  });
});

describe('reading a CSV or TXT list', () => {
  it('reads the sample file as the XML one', () => {
    expect(parse(`\uFEFF${csvSample}`)).toEqual(parse(sample));
  });

  it('reads lines without names in the fixed order, with any separator', () => {
    const want = { name: 'Kho', host: '192.0.2.10', port: '8080', username: 'viewer', password: 'p', vendor: 'onvif', ownPort: '' };
    for (const sep of [',', ';', '\t']) expect(parse(['Kho', '192.0.2.10', '8080', 'viewer', 'p', 'ONVIF'].join(sep) + '\r\n\r\n')).toEqual([{ id: 0, ...want }]);
    expect(parse('Kho,192.0.2.10')[0]).toMatchObject({ port: '', username: 'admin', password: '', vendor: '' });
    expect(parse('192.0.2.10\n192.0.2.11\n').map((r) => r.host)).toEqual(['192.0.2.10', '192.0.2.11']);
  });

  it('takes columns by their names, in any order', () => {
    expect(parse('Địa chỉ;Tên;Mật khẩu;Cổng HTTP\n192.0.2.10;Kho;p;81')[0]).toMatchObject({ name: 'Kho', host: '192.0.2.10', password: 'p', port: '81' });
    // A plain "port" may be the device's own.
    expect(parse('IP,Port\n192.0.2.10,37777')[0]).toMatchObject({ port: '', ownPort: '37777' });
  });

  it('keeps what is in quotes', () => {
    expect(parse('"Kho, tầng ""2""",192.0.2.10,80,admin," a,b;c "')[0]).toMatchObject({ name: 'Kho, tầng "2"', password: ' a,b;c ' });
  });

  it('limits the number of lines', () => {
    expect(() => parse(Array.from({ length: MAX_LIST_DEVICES + 1 }, (_, i) => `a${i}.example.com`).join('\n'))).toThrow(/500/);
  });
});

describe('checking the list', () => {
  const kinds = (rows: ImportRow[], devices: Device[] = []) => checkRows(rows, devices).map((c) => c.kind);

  it('marks what VNVR has, whatever port it found', () => {
    const rows = parse(dahua(line('A', 'NVR.example.com'), line('B', '192.0.2.2')));
    const here = [device({ host: 'nvr.example.com', port: 8081 })];
    expect(checkRows(rows, here)).toEqual([{ kind: 'here', name: 'Kho' }, { kind: 'ok' }]);
    // Another recorder behind the same address.
    rows[0].port = '8082';
    expect(kinds(rows, here)).toEqual(['ok', 'ok']);
    // Devices of a Hub, or reached by serial, are not at this address.
    rows[0].port = '';
    expect(kinds(rows, [device({ host: 'nvr.example.com', remote: { hubId: 'h', hubName: 'Hub' } }), device({ link: 'dahua-p2p' })])).toEqual(['ok', 'ok']);
  });

  it('marks a line that is there twice, and asks for HTTP ports behind one address', () => {
    expect(kinds(parse(dahua(line('A', '192.0.2.2'), line('B', '192.0.2.2'))))).toEqual(['ok', 'repeated']);
    const rows = parse(dahua(line('A', 'shop.example.com', '37777'), line('B', 'shop.example.com', '37800')));
    expect(kinds(rows)).toEqual(['fix', 'fix']);
    rows[0].port = '8081';
    rows[1].port = '8082';
    expect(kinds(rows)).toEqual(['ok', 'ok']);
    rows[1].port = '8081';
    expect(kinds(rows)).toEqual(['ok', 'repeated']);
  });

  it('asks to correct an address, port or user name', () => {
    const rows = parse(dahua(line('A', 'not an address'), line('B', '192.0.2.3'), line('C', '192.0.2.4')));
    rows[1].port = '70000';
    rows[2].username = '';
    expect(kinds(rows)).toEqual(['fix', 'fix', 'fix']);
  });

  it('leaves out lines without an address, and starts a new one like the last', () => {
    const a = emptyRow(0);
    expect(isBlank(a)).toBe(true);
    const b = emptyRow(1, { ...a, name: 'A', username: 'viewer', vendor: 'dahua' });
    expect(b).toMatchObject({ name: '', username: 'viewer', vendor: 'dahua' });
    expect(kinds([a, b, { ...b, id: 2, name: 'Kho' }])).toEqual(['empty', 'empty', 'empty']);
  });

  it('finds a device that was added under another address', () => {
    const old = device({ id: 'a', link: 'dahua-p2p', cloudSerial: 'EXAMPLE0001' });
    const added = device({ id: 'b', host: '192.0.2.5', info: { vendor: 'dahua', channelCount: 1, serial: 'example0001' } });
    expect(sameSerial(added, [old, added])).toBe(old);
    expect(sameSerial(device({ id: 'c' }), [old, device({ id: 'd' })])).toBeUndefined();
  });
});

it('adds one after another and goes on after a refused login', async () => {
  const core = new CoreClient(new MockCore());
  const rows = parse(dahua(line('A', '192.0.2.31'), line('B', '192.0.2.32'), line('C', '192.0.2.33')));
  rows[1].password = 'wrong';
  const states: Record<number, BatchState> = {};
  const before = (await core.listDevices()).length;
  const done = await runQueue(rows, (r) => r.id, (r) => core.addDevice(importParams(r, 'typed')), (id, s) => (states[id] = s));
  expect(done).toEqual({ added: 2, failed: 1 });
  expect(rows.map((r) => states[r.id].state)).toEqual(['added', 'failed', 'added']);
  const failed = states[1] as { error: unknown };
  expect(RpcError.from(failed.error).code).toBe(ErrorCode.DeviceAuth);
  expect(await core.listDevices()).toHaveLength(before + 2);
  // The refused login is known by its parts: any change makes it a new one.
  const login = loginOf(rows[1], 'typed');
  expect(loginOf(rows[1], 'other')).toBe(login); // its own password counts, not the shared one
  rows[1].password = 'right';
  expect(loginOf(rows[1], 'typed')).not.toBe(login);
});
