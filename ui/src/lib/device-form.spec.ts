import { describe, expect, it } from 'vitest';
import { LAN_BRANDS, applyBrand, deviceAddress, deviceKind, editFormOf, editPlan, emptyForm, lanBrand, oneCameraHint, hasVideoKey, fromFound, scanBrand, splitRtspUrl, toCloudParams, toParams, unreachableHint, validate, validateCloud, validateEdit } from './device-form.ts';
import type { Device } from '../core/types.ts';

describe('add-device form', () => {
  it('requires an address and a user name', () => {
    const e = validate({ ...emptyForm(), username: '' });
    expect(e.host).toBeTruthy();
    expect(e.username).toBeTruthy();
  });

  it('checks the port range', () => {
    expect(validate({ ...emptyForm(), host: '192.168.1.2', port: '70000' }).port).toBeTruthy();
    expect(validate({ ...emptyForm(), host: '192.168.1.2', port: '8000' })).toEqual({});
  });

  it('prefills from a discovery result', () => {
    const f = fromFound({ via: 'sadp', vendor: 'hikvision', host: '192.168.1.64', port: 8000, model: 'IPC', interface: 'en0' });
    expect(f).toMatchObject({ vendor: 'hikvision', host: '192.168.1.64', port: '8000', name: 'IPC' });
  });

  it('moves credentials out of a pasted RTSP URL', () => {
    expect(splitRtspUrl('rtsp://admin:p%40ss@192.168.1.9:554/stream1')).toEqual({
      url: 'rtsp://192.168.1.9:554/stream1',
      host: '192.168.1.9',
      username: 'admin',
      password: 'p@ss',
    });
    expect(splitRtspUrl('http://x')).toBeNull();
  });

  it('builds devices.add params without empty fields', () => {
    expect(toParams({ ...emptyForm(), host: ' 192.168.1.2 ', password: 'x' })).toEqual({ host: '192.168.1.2', username: 'admin', password: 'x' });
    expect(toParams({ ...emptyForm(), vendor: 'rtsp', rtspUrl: 'rtsp://192.168.1.9/s', password: 'x' })).toMatchObject({
      vendor: 'rtsp',
      host: '192.168.1.9',
      rtspUrl: 'rtsp://192.168.1.9/s',
    });
  });

  it('checks a serial number for the vendor cloud tab', () => {
    expect(validateCloud({ ...emptyForm() }).serial).toBeTruthy();
    expect(validateCloud({ ...emptyForm(), serial: 'abc' }).serial).toBeTruthy();
    expect(validateCloud({ ...emptyForm(), serial: 'ABCD-1234-EFGH' }).serial).toBeTruthy();
    expect(validateCloud({ ...emptyForm(), serial: ' abcd 1234 efgh 5678 ', password: 'x' })).toEqual({});
    expect(validateCloud({ ...emptyForm(), serial: 'ABCD1234EFGH5678' }).password).toBeTruthy();
  });

  it('builds Dahua P2P parameters without a host', () => {
    const p = toCloudParams({ ...emptyForm(), serial: 'abcd 1234efgh5678', password: 'x', name: ' Shop ' });
    expect(p).toEqual({ host: '', link: 'dahua-p2p', serial: 'ABCD1234EFGH5678', vendor: 'dahua', username: 'admin', password: 'x', name: 'Shop' });
  });

  it('shows the cloud instead of an empty address', () => {
    const tr = (k: string) => `[${k}]`;
    expect(deviceAddress({ host: '', port: 0, link: 'dahua-p2p' }, tr)).toEqual({ text: '[Via Dahua cloud]', cloud: true });
    expect(deviceAddress({ host: '192.168.1.9', port: 8080 }, tr)).toEqual({ text: '192.168.1.9:8080', cloud: false });
  });

  it('fills driver, port and RTSP template from a LAN brand', () => {
    const base = { ...emptyForm(), host: '192.168.1.40' };
    expect(applyBrand(base, lanBrand('imou'))).toMatchObject({ brand: 'imou', vendor: 'dahua', port: '' });
    expect(applyBrand(base, lanBrand('tapo'))).toMatchObject({ vendor: 'onvif', port: '2020' });
    expect(applyBrand(base, lanBrand('yoosee'))).toMatchObject({ vendor: 'rtsp', rtspUrl: 'rtsp://192.168.1.40:554/onvif1' });
    // No host yet: the template stays a placeholder.
    expect(applyBrand(emptyForm(), lanBrand('yoosee')).rtspUrl).toBe('');
    expect(applyBrand({ ...base, brand: 'imou' }, undefined).brand).toBe('');
    for (const b of LAN_BRANDS) expect(b.hint.length).toBeGreaterThan(10);
  });

  it('prefills the brand from a port hint in a scan result', () => {
    const f = fromFound({ via: 'port', brand: 'tapo', vendor: 'onvif', host: '192.168.1.50', port: 2020, interface: 'en0' });
    expect(f).toMatchObject({ brand: 'tapo', vendor: 'onvif', port: '2020', host: '192.168.1.50' });
    expect(fromFound({ via: 'port', brand: 'xmeye', host: '192.168.1.51', port: 80, interface: 'en0' })).toMatchObject({ vendor: 'onvif', port: '8899' });
  });
});

describe('EZVIZ cameras', () => {
  const found = { via: 'sadp' as const, vendor: 'hikvision' as const, host: '192.168.1.60', port: 8000, model: 'CS-C6N-TEST', interface: 'en0' };

  it('takes a CS- model for EZVIZ instead of Hikvision', () => {
    expect(scanBrand(found)?.id).toBe('ezviz');
    expect(scanBrand({ ...found, model: 'DS-2CD1023' })).toBeUndefined();
    expect(scanBrand({ ...found, vendor: 'dahua' })).toBeUndefined();
    expect(scanBrand({ ...found, model: undefined })).toBeUndefined();
  });

  it('prefills the RTSP stream of a scanned camera', () => {
    const f = fromFound(found);
    expect(f).toMatchObject({ brand: 'ezviz', vendor: 'rtsp', port: '', name: 'CS-C6N-TEST', rtspUrl: 'rtsp://192.168.1.60:554/Streaming/Channels/101' });
    expect(toParams({ ...f, password: 'x' })).toMatchObject({ vendor: 'rtsp', host: '192.168.1.60', rtspUrl: f.rtspUrl });
  });

  it('says what to turn on when it cannot connect', () => {
    expect(unreachableHint({ brand: 'ezviz', vendor: 'rtsp' })).toContain('Turn on RTSP');
    expect(unreachableHint({ brand: 'ezviz', vendor: 'onvif' })).toContain('RTSP stream address');
    expect(unreachableHint({ brand: '', vendor: 'hikvision' })).toBeUndefined();
  });
});

describe('editing a device', () => {
  const ch = { index: 1, name: 'x', online: true, main: {}, sub: {}, hasPtz: false, hasAudio: false };
  const rtsp: Device = { id: 'c1', name: 'Cam', host: '192.168.1.64', port: 554, rtspUrl: 'rtsp://192.168.1.64:554/Streaming/Channels/101', info: { vendor: 'rtsp', channelCount: 1 }, channels: [ch] };
  const nvr: Device = { id: 'n1', name: 'NVR', host: '192.168.1.20', port: 80, info: { vendor: 'hikvision', channelCount: 4 }, channels: [ch, { ...ch, index: 2 }] };
  const p2p: Device = { id: 'p1', name: 'P2P', host: '', port: 0, link: 'dahua-p2p', cloudSerial: 'ABCD1234EFGH5678', info: { vendor: 'dahua', channelCount: 4 }, channels: [ch, { ...ch, index: 2 }] };
  const groups = [{ id: 'g1', name: 'Kho' }];

  it('knows which address fields a device has', () => {
    expect([deviceKind(rtsp), deviceKind(nvr), deviceKind(p2p)]).toEqual(['rtsp', 'direct', 'cloud']);
  });

  it('sends nothing when nothing changed', () => {
    for (const d of [rtsp, nvr, p2p]) {
      const plan = editPlan(d, editFormOf(d), groups, 'None');
      expect(plan.update).toEqual({ deviceId: d.id });
      expect(plan.changes).toEqual([]);
      expect(validateEdit(d, editFormOf(d))).toEqual({});
    }
  });

  it('moves a login typed into a stream address out of it, and never shows the password', () => {
    const f = { ...editFormOf(rtsp), name: ' Cổng ', rtspUrl: 'rtsp://admin:s3cret@192.168.1.65:554/Streaming/Channels/102', groupId: 'g1' };
    const plan = editPlan(rtsp, f, groups, 'None');
    expect(plan.update).toEqual({ deviceId: 'c1', name: 'Cổng', rtspUrl: 'rtsp://192.168.1.65:554/Streaming/Channels/102', username: 'admin', password: 's3cret', groupId: 'g1' });
    expect(plan.reconnects).toBe(true);
    expect(JSON.stringify(plan.changes)).not.toContain('s3cret');
    expect(plan.changes.find((c) => c.label === 'Camera group')).toEqual({ label: 'Camera group', from: 'None', to: 'Kho' });
  });

  it('edits a recorder address and a cloud serial', () => {
    const plan = editPlan(nvr, { ...editFormOf(nvr), host: '192.168.1.21', port: '8080' }, groups, 'None');
    expect(plan.update).toEqual({ deviceId: 'n1', host: '192.168.1.21', port: 8080 });
    expect(plan.changes[0]).toEqual({ label: 'Address', from: '192.168.1.20', to: '192.168.1.21:8080' });
    expect(editPlan(p2p, { ...editFormOf(p2p), serial: 'qqqq 1111 qqqq 1111' }, groups, 'None').update).toEqual({ deviceId: 'p1', serial: 'QQQQ1111QQQQ1111' });
  });

  it('keeps what the Hub hides, and asks for the password with a new address', () => {
    const ref = { hubId: 'h', hubName: 'Home' };
    const far: Device = { ...nvr, id: 'r-n1', host: '', port: 0, remote: ref };
    expect(validateEdit(far, editFormOf(far))).toEqual({});
    expect(editPlan(far, editFormOf(far), groups, 'None').changes).toEqual([]);
    const f = { ...editFormOf(far), host: '192.168.50.9' };
    expect(validateEdit(far, f)).toEqual({ password: expect.any(String) });
    expect(validateEdit(far, { ...editFormOf(far), port: '8080' }).password).toBeTruthy();
    expect(validateEdit(far, { ...f, password: 'pw' })).toEqual({});
    // An empty port is left to the Hub, not sent as 80.
    expect(editPlan(far, { ...f, password: 'pw' }, groups, 'None').update).toEqual({ deviceId: 'r-n1', host: '192.168.50.9', password: 'pw' });
    const farRtsp: Device = { ...rtsp, id: 'r-c1', host: '', port: 0, rtspUrl: undefined, remote: ref };
    expect(editPlan(farRtsp, editFormOf(farRtsp), groups, 'None').changes).toEqual([]);
    expect(validateEdit(farRtsp, { ...editFormOf(farRtsp), rtspUrl: 'http://x', password: 'pw' }).rtspUrl).toBeTruthy();
    const farP2p: Device = { ...p2p, id: 'r-p1', cloudSerial: undefined, remote: ref };
    expect(validateEdit(farP2p, { ...editFormOf(farP2p), serial: 'x', password: 'pw' }).serial).toBeTruthy();
  });

  it('takes the stream encryption password without a new login', () => {
    const plan = editPlan(nvr, { ...editFormOf(nvr), videoKey: 'ABCDEF' }, groups, 'None');
    expect(plan.update).toEqual({ deviceId: 'n1', videoKey: 'ABCDEF' });
    expect(plan).toMatchObject({ reconnects: false, videoKey: true });
    expect(plan.changes).toEqual([{ label: 'Stream encryption password', from: '', to: '', secret: true }]);
  });

  it('asks for the stream encryption password only where it can be used', () => {
    const lock = (d: Device, videoLock: Device['info']['videoLock']): Device => ({ ...d, info: { ...d.info, videoLock } });
    expect(hasVideoKey(rtsp)).toBe(true);
    expect(hasVideoKey(p2p)).toBe(false);
    expect(hasVideoKey(lock(rtsp, 'foreign'))).toBe(false);
    // A Hub that says nothing about encryption may be too old to take it.
    const far = { ...rtsp, remote: { hubId: 'h', hubName: 'Home' } };
    expect(hasVideoKey(far)).toBe(false);
    expect(hasVideoKey(lock(far, 'needed'))).toBe(true);
  });

  it('validates per kind', () => {
    expect(validateEdit(rtsp, { ...editFormOf(rtsp), rtspUrl: 'http://x' }).rtspUrl).toBeTruthy();
    expect(validateEdit(nvr, { ...editFormOf(nvr), host: '', port: '99999' })).toMatchObject({ host: expect.any(String), port: expect.any(String) });
    expect(validateEdit(p2p, { ...editFormOf(p2p), serial: 'x' }).serial).toBeTruthy();
    expect(validateEdit(nvr, { ...editFormOf(nvr), name: '  ' }).name).toBeTruthy();
  });

  it('says why a recorder came in with one camera, by how it is reached', () => {
    const one = { info: { vendor: 'dahua' as const, channelCount: 1, noApi: true }, channels: [nvr.channels[0]] };
    expect(oneCameraHint(one)).toContain('enter the HTTP port');
    expect(oneCameraHint({ ...one, link: 'dahua-p2p' })).toContain('turn off the redirect');
    expect(oneCameraHint({ ...one, info: { ...one.info, noApi: false } })).toBeUndefined();
  });
});
