import { describe, expect, it } from 'vitest';
import { diagnostics, guideUrl, issueUrl, shortcuts } from './help.ts';
import { shouldOfferSetup } from './setup.ts';
import { seedDevices } from '../core/mock/fixtures.ts';
import type { HubStatus } from '../core/types.ts';

describe('diagnostics', () => {
  const devices = seedDevices().map((d) => ({ ...d, info: { ...d.info, serial: 'SERIAL123XYZ' }, cloudSerial: 'CLOUD999', rtspUrl: 'rtsp://user:secret@10.1.2.3/stream' }));
  const hub: HubStatus = { role: 'hub', name: 'Office Hub', hubId: 'hub-abc', relay: { mode: 'self', url: 'wss://relay.example.org' }, relayState: 'online', discoverable: true };
  const text = diagnostics({
    appVersion: '0.1.0',
    hello: { proto: 1, coreVersion: '0.3.0', role: 'hub' },
    platform: 'macos aarch64',
    language: 'vi',
    devices,
    hub,
    hubClients: [{ id: 'c1', name: 'Phone of Lan', platform: 'ios', role: 'viewer', pairedAt: '', online: true }],
    recording: null,
    coreError: 'dial tcp 192.168.1.20:80: timeout',
    mock: false,
  });

  it('has versions, counts and modes', () => {
    expect(text).toContain('VNVR 0.1.0');
    expect(text).toContain('Service: 0.3.0 (protocol 1)');
    expect(text).toContain(`Devices: ${devices.length}`);
    expect(text).toContain('Relay: self, online');
    expect(text).toContain('Paired devices: 1 (viewer 1)');
  });

  it('leaves out addresses, serials, names and passwords', () => {
    for (const d of devices) {
      expect(text).not.toContain(d.host);
      expect(text).not.toContain(d.name);
      for (const c of d.channels) expect(text).not.toContain(c.name);
    }
    for (const s of ['SERIAL123XYZ', 'CLOUD999', 'secret', '10.1.2.3', '192.168', 'Office Hub', 'hub-abc', 'relay.example.org', 'Phone of Lan']) expect(text).not.toContain(s);
  });
});

describe('help links', () => {
  it('opens the guide in the right language', () => {
    expect(guideUrl('vi')).toMatch(/docs\/guide\/vi$/);
    expect(guideUrl('fr')).toMatch(/docs\/guide\/en$/);
  });

  it('encodes the issue body', () => {
    const u = issueUrl('', 'a b\n&c');
    expect(u).toContain('body=a%20b%0A%26c');
    expect(u).not.toMatch(/\s/);
  });

  it('lists every shortcut group', () => {
    expect(shortcuts((k) => k).map((g) => g.title)).toEqual(['Live wall', 'Zoom into the picture', 'Pan, tilt and zoom', 'Mouse on the live wall', 'Playback timeline']);
  });
});

describe('first-run setup', () => {
  it('shows only with no devices and never finished', () => {
    expect(shouldOfferSetup(false, 0)).toBe(true);
    expect(shouldOfferSetup(true, 0)).toBe(false);
    expect(shouldOfferSetup(false, 2)).toBe(false);
  });
});
