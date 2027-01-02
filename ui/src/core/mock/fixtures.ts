// Fake devices for the mock core. Private addresses and made-up models and
// names only: no real serials, public IPs or footage (CONTRIBUTING).

import type { Channel, Device, DeviceEvent, EventKind, Found, NetHost } from '../types.ts';

export function makeChannel(index: number, name: string, opts: Partial<Channel> = {}): Channel {
  return {
    index,
    name,
    online: true,
    main: { codec: 'h264', width: 2560, height: 1440 },
    sub: { codec: 'h264', width: 640, height: 360 },
    hasPtz: false,
    hasAudio: false,
    ...opts,
  };
}

const warehouse = [
  'Front gate', 'Loading dock', 'Aisle 1', 'Aisle 2', 'Aisle 3', 'Aisle 4', 'Office door', 'Parking',
  'Back yard', 'Fence east', 'Fence west', 'Cold room', 'Packing', 'Stairs', 'Roof', 'Reception',
];
const shop = ['Cashier', 'Entrance', 'Shelves A', 'Shelves B', 'Storage', 'Back door', 'Street', 'Counter'];

export function seedDevices(): Device[] {
  return [
    {
      id: 'dwh01',
      name: 'Warehouse recorder',
      host: '192.168.1.20',
      port: 80,
      info: { vendor: 'hikvision', model: 'NVR-16P', channelCount: 16 },
      capabilities: ['playback', 'ptz', 'speed', 'talk', 'events'],
      channels: warehouse.map((name, i) =>
        makeChannel(i + 1, name, {
          online: i !== 8,
          hasPtz: i === 7,
          main: { codec: i === 3 ? 'h265' : 'h264', width: 2560, height: 1440 },
        }),
      ),
    },
    {
      id: 'dsh01',
      name: 'Shop recorder',
      host: '192.168.1.30',
      port: 80,
      info: { vendor: 'dahua', model: 'XVR-8', channelCount: 8 },
      capabilities: ['playback', 'ptz', 'speed', 'talk', 'events'],
      channels: shop.map((name, i) =>
        makeChannel(i + 1, name, { main: { codec: 'h265', width: 1920, height: 1080 }, sub: { codec: 'h264', width: 704, height: 576 } }),
      ),
    },
    {
      id: 'dip01',
      name: 'Garage camera',
      host: '192.168.1.41',
      port: 80,
      info: { vendor: 'onvif', model: 'IPC-4MP', channelCount: 1 },
      capabilities: ['ptz'],
      channels: [makeChannel(1, 'Garage', { hasPtz: true, hasAudio: true })],
    },
  ];
}

/** The Tools scan: seedFound's devices plus the rest of a small office LAN. */
export function seedHosts(): NetHost[] {
  const cams: NetHost[] = seedFound().map((f) => ({
    ip: f.host,
    mac: f.mac,
    kind: /NVR|XVR|DVR/.test(f.model ?? '') ? 'recorder' : 'camera',
    vendor: f.vendor,
    brand: f.brand,
    model: f.model,
    port: f.port,
    ports: [80, 554],
    activated: f.activated,
    via: [f.via, 'tcp', 'arp'],
    interface: f.interface,
  }));
  return [
    { ip: '192.168.1.1', mac: '02:00:00:00:00:01', maker: 'TP-Link', hostname: 'router.lan', kind: 'router', ports: [53, 80, 443], server: 'Linux UPnP/1.0 miniupnpd/2.2', via: ['ssdp', 'tcp', 'arp'], interface: 'en0' },
    { ip: '192.168.1.10', mac: '02:00:00:00:00:10', kind: 'computer', hostname: 'this-pc', via: ['self'], interface: 'en0', self: true },
    { ip: '192.168.1.12', mac: '02:00:00:00:00:12', maker: 'Intel', hostname: 'ke-toan', kind: 'computer', ports: [445, 3389], via: ['tcp', 'arp'], interface: 'en0' },
    { ip: '192.168.1.15', mac: '02:00:00:00:00:15', maker: 'Brother', kind: 'printer', ports: [80, 443, 9100], via: ['tcp', 'arp'], interface: 'en0' },
    { ip: '192.168.1.33', mac: '6a:00:00:00:00:33', kind: 'phone', ports: [62078], via: ['tcp', 'arp'], interface: 'en0' },
    { ip: '192.168.1.50', mac: '02:00:00:00:00:50', maker: 'Espressif', kind: 'other', via: ['arp'], interface: 'en0' },
    ...cams,
  ];
}

export function seedFound(): Found[] {
  return [
    { via: 'sadp', vendor: 'hikvision', host: '192.168.1.20', port: 80, mac: '02:00:00:00:10:20', model: 'NVR-16P', interface: 'en0', activated: true },
    { via: 'dhip', vendor: 'dahua', host: '192.168.1.30', port: 80, mac: '02:00:00:00:10:30', model: 'XVR-8', interface: 'en0' },
    { via: 'onvif', vendor: 'onvif', host: '192.168.1.41', port: 80, model: 'IPC-4MP', interface: 'en0' },
    { via: 'sadp', vendor: 'hikvision', host: '192.168.1.64', port: 80, mac: '02:00:00:00:10:64', model: 'IPC-2MP', interface: 'en0', activated: false },
    { via: 'dhip', vendor: 'dahua', host: '192.168.1.108', port: 80, mac: '02:00:00:00:11:08', model: 'NVR-8', interface: 'en0' },
    { via: 'onvif', vendor: 'onvif', host: '192.168.1.77', port: 8080, model: 'IPC-5MP', interface: 'en0' },
    { via: 'port', brand: 'xmeye', host: '192.168.1.90', port: 80, interface: 'en0' },
    { via: 'port', brand: 'tapo', vendor: 'onvif', host: '192.168.1.91', port: 2020, interface: 'en0' },
    { via: 'vnvr', host: '192.168.1.15', interface: 'en0', hub: { id: 'k3fq2m7xw4ajd5rn', name: 'Cửa hàng 2', verified: true } },
  ];
}

/**
 * Events over the three days before `now`, the same on every run: mostly
 * motion, some line crossing and intrusion, one video loss on the offline
 * channel, one tamper. Ids count from 1, oldest first.
 */
export function seedEvents(devices: Device[], now: number): DeviceEvent[] {
  let seed = 7;
  const rnd = () => ((seed = (seed * 48271) % 2147483647) / 2147483647);
  const chans = devices.flatMap((d) => d.channels.filter((c) => c.online).map((c) => [d.id, c.index] as const));
  const out: Omit<DeviceEvent, 'id'>[] = [];
  const raw: Record<EventKind, string> = {
    motion: 'VideoMotion', line: 'CrossLineDetection', intrusion: 'CrossRegionDetection',
    videoloss: 'VideoLoss', tamper: 'VideoBlind', person: 'SmartMotionHuman', vehicle: 'SmartMotionVehicle', other: 'AlarmLocal', violation: 'loiter',
  };
  const add = (deviceId: string, channel: number, kind: EventKind, start: number, sec: number) =>
    out.push({ deviceId, channel, kind, raw: raw[kind], start: new Date(start).toISOString(), end: new Date(start + sec * 1000).toISOString(), snapshot: !['videoloss', 'motion', 'other'].includes(kind) });
  if (!chans.length) return [];
  for (let at = now - 3 * 24 * 3600e3; at < now - 60e3; at += 4 * 60e3 + rnd() * 50 * 60e3) {
    const [deviceId, channel] = chans[Math.floor(rnd() * chans.length)];
    const r = rnd();
    const kind: EventKind = r < 0.6 ? 'motion' : r < 0.72 ? 'line' : r < 0.8 ? 'intrusion' : r < 0.9 ? 'person' : r < 0.96 ? 'vehicle' : 'other';
    add(deviceId, channel, kind, at, 3 + Math.floor(rnd() * 60));
  }
  const off = devices.flatMap((d) => d.channels.filter((c) => !c.online).map((c) => [d.id, c.index] as const))[0];
  if (off) add(off[0], off[1], 'videoloss', now - 26 * 3600e3, 3 * 3600);
  add(chans[0][0], chans[0][1], 'tamper', now - 5 * 3600e3, 40);
  return out
    .sort((a, b) => a.start.localeCompare(b.start))
    .map((e, i) => ({ id: i + 1, ...e }));
}
