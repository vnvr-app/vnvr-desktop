// Device configuration in the mock core: one
// made-up configuration per device, the same checks the core makes, and a
// device that "moves" to its new address after a few seconds.
//
// Demo rules: an address ending in .99 "answers on the LAN" (warning); a
// device whose host starts with 10.255. cannot be configured (unreachable).

import { RpcError } from '../client.ts';
import {
  ErrorCode,
  type ConfigCheck,
  type ConfigSetParams,
  type ConfigSetResult,
  type Device,
  type DeviceConfig,
  type DiscoveryNetworkParams,
  type DiscoveryNetworkResult,
  type EncodeConfig,
  type FollowState,
  type NetConfig,
  type Notification,
  type PortConfig,
  type TimeConfig,
} from '../types.ts';
import { checkEncoding, checkNetwork, checkPorts, checkTime, checkTitle, passwordProblem } from '../../lib/device-config.ts';

export interface ConfigHost {
  devices(): Device[];
  emit(n: Notification): void;
  later(ms: number, fn: () => void): void;
  changed(): void;
}

interface State {
  net: NetConfig;
  ports: PortConfig;
  name: string;
  titles: Map<number, string>;
  time: TimeConfig;
  enc: Map<number, EncodeConfig>;
  password: string;
}

const OPTIONS = {
  codecs: ['h264', 'h265'],
  resolutions: [
    { w: 3840, h: 2160 },
    { w: 2560, h: 1440 },
    { w: 1920, h: 1080 },
    { w: 1280, h: 720 },
  ],
  maxFps: 25,
  minKbps: 256,
  maxKbps: 16384,
  maxGop: 250,
};
const SUB_OPTIONS = { ...OPTIONS, resolutions: [{ w: 704, h: 576 }, { w: 640, h: 480 }, { w: 640, h: 360 }, { w: 352, h: 288 }], minKbps: 32, maxKbps: 2048 };

const invalid = (m = 'Invalid parameters') => new RpcError(ErrorCode.Invalid, m);

export class MockConfig {
  /** Found (not added) devices moved by bulk IP: old host → new host. */
  readonly foundMoved = new Map<string, string>();
  private readonly states = new Map<string, State>();
  private readonly following = new Set<string>();
  private readonly h: ConfigHost;

  constructor(h: ConfigHost) {
    this.h = h;
  }

  private device(id: string): Device {
    const d = this.h.devices().find((x) => x.id === id);
    if (!d) throw new RpcError(ErrorCode.NotFound, 'Device not found');
    if (d.remote || d.link || d.info.vendor === 'rtsp') throw new RpcError(ErrorCode.Unsupported, 'Not supported by this device');
    if (d.host.startsWith('10.255.')) throw new RpcError(ErrorCode.Unreachable, 'Device not reachable');
    return d;
  }

  private state(d: Device): State {
    let s = this.states.get(d.id);
    if (!s) {
      const gw = d.host.replace(/\.\d+$/, '.1');
      s = {
        net: { dhcp: false, address: d.host, mask: '255.255.255.0', gateway: gw, dns1: gw, dns2: '8.8.8.8', mac: '00:00:5e:00:53:' + d.id.slice(0, 2).replace(/[^0-9a-f]/g, '0'), mtu: 1500 },
        ports: { http: d.port || 80, https: 443, rtsp: 554, sdk: d.info.vendor === 'dahua' ? 37777 : 8000 },
        name: d.info.model ?? d.name,
        titles: new Map(),
        time: { ntpEnabled: true, ntpServer: 'pool.ntp.org', ntpPort: 123, ntpIntervalMin: 60, offsetSec: 7 * 3600, hasOffset: true, dst: false, hasDst: true },
        enc: new Map(),
        password: '',
      };
      this.states.set(d.id, s);
    }
    return s;
  }

  private encoding(s: State, ch: number): EncodeConfig {
    return (
      s.enc.get(ch) ?? {
        main: { codec: 'h265', width: 2560, height: 1440, fps: 20, bitrateKbps: 4096, bitrateMode: 'vbr', gop: 40 },
        sub: { codec: 'h264', width: 640, height: 360, fps: 15, bitrateKbps: 512, bitrateMode: 'vbr', gop: 30 },
      }
    );
  }

  private get(d: Device, channel?: number): DeviceConfig {
    const s = this.state(d);
    const ch = channel && d.channels.some((c) => c.index === channel) ? channel : undefined;
    const cfg: DeviceConfig = {
      deviceId: d.id,
      channel: ch,
      caps: { network: true, ports: true, name: true, channelTitle: !!ch, time: true, encoding: !!ch, password: true, reboot: true },
      network: structuredClone(s.net),
      ports: { ...s.ports },
      name: s.name,
      time: { ...s.time },
    };
    if (ch) {
      cfg.channelTitle = s.titles.get(ch) ?? d.channels.find((c) => c.index === ch)?.name ?? `Camera ${ch}`;
      cfg.encoding = { ...structuredClone(this.encoding(s, ch)), mainOptions: OPTIONS, subOptions: SUB_OPTIONS };
    }
    // ONVIF devices have no device name in the standard.
    if (d.info.vendor === 'onvif') {
      cfg.caps.name = false;
      delete cfg.name;
    }
    return cfg;
  }

  private check(d: Device, p: ConfigSetParams): ConfigCheck {
    const s = this.state(d);
    switch (p.section) {
      case 'network': {
        const others = this.h.devices().filter((x) => x.id !== d.id).map((x) => x.host);
        const n = p.values as NetConfig;
        const c = checkNetwork(s.net, n, others);
        if (!n.dhcp && n.address.endsWith('.99') && n.address !== s.net.address) {
          c.warnings.push({ field: 'address', message: 'Something on the network already answers at {address}. Two devices on one address both stop working.', params: { address: n.address } });
        }
        if (!n.dhcp && !n.address.startsWith('192.168.')) {
          c.warnings.push({ field: 'address', message: 'This computer is not on the {subnet} network, so VNVR will not reach the device at its new address.', params: { subnet: n.address.replace(/\.\d+$/, '.0/24') } });
        }
        return c;
      }
      case 'ports':
        return checkPorts(s.ports, p.values as PortConfig);
      case 'name':
      case 'channelTitle':
        return checkTitle(p.section, String(p.values ?? ''));
      case 'time':
        return checkTime(p.values as TimeConfig);
      case 'encoding':
        return checkEncoding(p.values as EncodeConfig, { ...this.encoding(s, p.channel ?? 1), mainOptions: OPTIONS, subOptions: SUB_OPTIONS });
    }
    throw invalid();
  }

  private follow(d: Device, reason: FollowState['reason'], host: string, port: number): FollowState {
    const now = Date.now();
    const f: FollowState = { deviceId: d.id, reason, state: 'waiting', host, port, fromHost: d.host, fromPort: d.port, since: new Date(now).toISOString(), until: new Date(now + 180000).toISOString() };
    this.following.add(d.id);
    this.h.emit({ method: 'devices.follow', params: f });
    this.h.later(reason === 'reboot' ? 6000 : 3500, () => {
      this.following.delete(d.id);
      // An address outside 192.168.x.x is "lost" in the demo: this
      // computer is not on that network.
      const lost = !host.startsWith('192.168.');
      const done: FollowState = { ...f, state: lost ? 'lost' : 'back' };
      d.host = host;
      d.port = port;
      const s = this.states.get(d.id);
      if (s) s.net.address = host;
      this.h.emit({ method: 'devices.follow', params: done });
      this.h.changed();
    });
    return f;
  }

  readonly handlers = {
    'devices.config.get': (p: { deviceId: string; channel?: number }) => this.get(this.device(p?.deviceId), p?.channel),
    'devices.config.check': (p: ConfigSetParams) => this.check(this.device(p?.deviceId), p),
    'devices.config.set': (p: ConfigSetParams): ConfigSetResult => {
      const d = this.device(p?.deviceId);
      if (this.following.has(d.id)) throw invalid('The device is moving to a new address. Wait until VNVR finds it.');
      const check = this.check(d, p);
      if (!check.ok || (check.warnings.length && !p.force)) return { check, applied: false };
      const s = this.state(d);
      let follow: FollowState | undefined;
      switch (p.section) {
        case 'network': {
          const n = p.values as NetConfig;
          const moved = (!n.dhcp && n.address !== s.net.address) || (n.dhcp && !s.net.dhcp);
          const old = s.net.address;
          s.net = { ...n, mac: s.net.mac, mtu: s.net.mtu, address: n.dhcp ? s.net.address : n.address };
          if (moved) {
            s.net.address = old;
            follow = this.follow(d, 'network', n.dhcp ? old.replace(/\.\d+$/, '.150') : n.address, d.port);
          }
          break;
        }
        case 'ports': {
          const n = p.values as PortConfig;
          const old = s.ports.http;
          s.ports = { http: n.http || s.ports.http, https: n.https || s.ports.https, rtsp: n.rtsp || s.ports.rtsp, sdk: n.sdk || s.ports.sdk };
          if (n.http && n.http !== old) follow = this.follow(d, 'ports', d.host, n.http);
          break;
        }
        case 'name':
          s.name = String(p.values).trim();
          break;
        case 'channelTitle': {
          const v = String(p.values).trim();
          s.titles.set(p.channel ?? 1, v);
          const c = d.channels.find((x) => x.index === p.channel);
          if (c) c.name = v;
          this.h.changed();
          break;
        }
        case 'time':
          s.time = { ...(p.values as TimeConfig) };
          break;
        case 'encoding': {
          const e = structuredClone(p.values as EncodeConfig);
          delete e.mainOptions;
          delete e.subOptions;
          s.enc.set(p.channel ?? 1, e);
          break;
        }
      }
      return { check, applied: true, follow, config: follow ? undefined : this.get(d, p.channel) };
    },
    'devices.password.change': (p: { deviceId: string; password: string }) => {
      const d = this.device(p?.deviceId);
      const msg = passwordProblem(p.password ?? '', 'admin');
      if (msg) throw invalid(msg);
      this.state(d).password = p.password;
      return { device: structuredClone(d) };
    },
    'discovery.network.set': async (p: DiscoveryNetworkParams): Promise<DiscoveryNetworkResult> => {
      if (!p?.host || !p.vendor || p.network?.dhcp) throw invalid('Invalid parameters');
      const old: NetConfig = { dhcp: false, address: p.host, mask: '255.255.255.0', gateway: p.host.replace(/\.\d+$/, '.1'), dns1: '', dns2: '' };
      const others = this.h.devices().map((d) => d.host).concat([...this.foundMoved.values()]);
      const check = checkNetwork(old, p.network, others);
      if (p.network.address.endsWith('.99')) check.warnings.push({ field: 'address', message: 'Something on the network already answers at {address}. Two devices on one address both stop working.', params: { address: p.network.address } });
      if (!check.ok || (check.warnings.length && !p.force)) return { check, applied: false };
      await new Promise((r) => setTimeout(r, 900));
      this.foundMoved.set(p.host, p.network.address);
      return { check, applied: true, state: 'back', host: p.network.address };
    },
    'devices.reboot': (p: { deviceId: string }) => {
      const d = this.device(p?.deviceId);
      if (this.following.has(d.id)) throw invalid('The device is moving to a new address. Wait until VNVR finds it.');
      return this.follow(d, 'reboot', d.host, d.port);
    },
  };
}
