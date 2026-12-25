import { describe, expect, it } from 'vitest';
import { deviceFromQr, serialFromQr } from './qr.ts';

describe('serialFromQr', () => {
  it('reads the shapes recorders use', () => {
    expect(serialFromQr('7j0a1b2paz00123')).toBe('7J0A1B2PAZ00123');
    expect(serialFromQr('SN:7J0A1B2PAZ00123')).toBe('7J0A1B2PAZ00123');
    expect(serialFromQr('https://x.example/a?sn=7J0A1B2PAZ00123&v=1')).toBe('7J0A1B2PAZ00123');
    expect(serialFromQr('{"SN":"7J0A1B2PAZ00123"}')).toBe('7J0A1B2PAZ00123');
  });
  it('refuses other codes', () => {
    expect(serialFromQr('https://vnvr.app')).toBeNull();
    expect(serialFromQr('')).toBeNull();
  });
});

describe('deviceFromQr', () => {
  const pack = async (v: unknown) => {
    const gz = new Response(JSON.stringify(v)).body!.pipeThrough(new CompressionStream('gzip'));
    const bytes = new Uint8Array(await new Response(gz).arrayBuffer());
    return btoa(String.fromCharCode(...bytes)).replace(/.{64}/g, '$&\n');
  };

  it('reads a device export with its login', async () => {
    const d = { ip: '8K00000PAJC0000', userName: 'admin', passWord: 'secret-1', deviceName: 'Nhà', port: 37777 };
    expect(await deviceFromQr(await pack([d, d]))).toEqual({ serial: '8K00000PAJC0000', username: 'admin', password: 'secret-1', name: 'Nhà', more: 1 });
    expect((await deviceFromQr(await pack([{ ...d, ip: '192.168.1.9' }])))?.host).toBe('192.168.1.9');
  });

  it('takes the safety code of a label', async () => {
    expect(await deviceFromQr('{SN:7L0000EPAZ00000,DT:IPC-F22-D,SC:L0000000}')).toEqual({ serial: '7L0000EPAZ00000', password: 'L0000000', safetyCode: true });
    expect(await deviceFromQr('7L0000EPAZ00000')).toEqual({ serial: '7L0000EPAZ00000' });
    expect(await deviceFromQr('H4sInotreally')).toBe(null);
  });
});
