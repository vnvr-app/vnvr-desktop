// Remote access in the mock core: role, relay, pairing with a made-up device
// that asks to join a few seconds after the link appears, paired devices,
// sessions that watch real mock tracks, and the client role with a remote Hub
// whose cameras join the device list with the "r-" prefix.
//
// Demo rules: a link containing "expired" is refused as used or expired, one
// containing "reject" is rejected on the Hub, any other vnvr://pair link pairs.
// The link pairs as an operator; one containing "owner" as an owner who can
// manage the Hub's devices, "owner-some" as an owner of some cameras only, and
// "owner-old" with a Hub whose VNVR is too old for that.
// VNVR Cloud: the free plan shows 4.2 of 5 GB used; a licence key "vnvr1.…"
// switches to Cloud (one containing "expired" or "other" is refused), and
// __vnvrMock.hub.cloudFull() uses up the free quota.

import { RpcError } from '../client.ts';
import {
  CLOUD_RELAY_URL,
  ErrorCode,
  type AccessEntry,
  type AddDeviceParams,
  type DeviceUpdate,
  type Found,
  type Device,
  type HubChan,
  type HubClient,
  type CloudLicence,
  type HubCloud,
  type HubConfigSet,
  type HubRole,
  type HubSession,
  type HubStatus,
  type Notification,
  type PairingState,
  type RelayMode,
  type RemoteHub,
  type Role,
} from '../types.ts';
import { makeChannel } from './fixtures.ts';

const CLOUD_RELAY = CLOUD_RELAY_URL;

export interface HubHost {
  emit(n: Notification): void;
  devices(): Device[];
  /** Live tracks open on this mock, to show as watched by a remote session. */
  tracks(): Array<{ deviceId: string; channel: number }>;
  setting(key: string): string | undefined;
  save(key: string, value: string): void;
  /** Timers stop when the mock is disposed. */
  later(ms: number, fn: () => void): void;
}

const ROLE_KEY = 'mock.hub.role';
const NAME_KEY = 'mock.hub.name';
const DISCOVERABLE_KEY = 'mock.hub.discoverable';
const RELAY_KEY = 'mock.hub.relay';
const REMOTE_KEY = 'mock.hub.remote';
const CLIENTS_KEY = 'mock.hub.clients';
const LICENCE_KEY = 'mock.hub.licence';
const EMAIL_KEY = 'mock.hub.email';
const OWN_TURN_KEY = 'mock.hub.ownTurn';
const GB = 1e9;

const HUB_ID = 'k7q2m4x9a3b5c8d1';
/** What the Hub's scan finds: its network is not this computer's. */
const HUB_FOUND: Found[] = [
  { via: 'dhip', vendor: 'dahua', host: '192.168.50.21', port: 80, mac: '02:00:00:00:50:21', model: 'NVR-8', interface: 'en0' },
  { via: 'sadp', vendor: 'hikvision', host: '192.168.50.31', port: 80, mac: '02:00:00:00:50:31', model: 'IPC-4MP', interface: 'en0', activated: true },
  { via: 'onvif', vendor: 'onvif', host: '192.168.50.32', port: 80, model: 'IPC-5MP', interface: 'en0' },
];
const ROLES: HubRole[] = ['owner', 'operator', 'viewer'];

export class MockHub {
  role: Role;
  name: string;
  discoverable: boolean;
  relay: { mode: RelayMode; url: string };
  relayState: HubStatus['relayState'] = 'off';
  remote: RemoteHub | null;
  clients: HubClient[];
  sessions: HubSession[] = [];
  pairing: PairingState | null = null;
  licence: string;
  private ownTurn = '';
  private email: string;
  private login?: { url: string; code: string; expires: string };
  freeUsed = 4.2 * GB;
  private pairGen = 0;
  /** Why an owner cannot manage the Hub's devices (demo links). */
  private access?: 'cameras' | 'version';
  /** Set by the mock core: pairings made while it is on are tagged "installer". */
  installerMode?: () => boolean;
  private sessionSeq = 0;
  private readonly h: HubHost;
  /** Set by the mock core: records an audit entry. */
  onAudit: (kind: string, target?: string, detail?: Record<string, unknown>) => void = () => {};
  /** The Hub's cameras and recorders (ids as on the Hub). */
  private hubDevices: Device[] = [
    {
      id: 'dhome1', name: 'Home NVR', host: '192.168.50.10', port: 80,
      info: { vendor: 'dahua', model: 'NVR', channelCount: 4 },
      channels: [1, 2, 3, 4].map((i) => ({ ...makeChannel(i, ['Gate', 'Garage', 'Kitchen', 'Backyard'][i - 1]), hasPtz: false })),
    },
  ];
  /** The Hub's other devices, as its owner sees them from this computer (client role). */
  private remoteAccess: AccessEntry[] = [
    { id: 'i9n2s4t6a8l1l3e5', name: 'Installer laptop', platform: 'desktop', role: 'operator', access: 'maintenance', expiresAt: Math.floor(Date.now() / 1000) + 30 * 86400, pairedAt: Math.floor(Date.now() / 1000) - 86400, online: false },
    { id: 'self000000000000', name: 'This computer', platform: 'desktop', role: 'owner', pairedAt: Math.floor(Date.now() / 1000), online: true, self: true },
  ];

  constructor(h: HubHost) {
    this.h = h;
    this.role = (h.setting(ROLE_KEY) as Role) || 'standalone';
    this.name = h.setting(NAME_KEY) || 'Office';
    this.discoverable = h.setting(DISCOVERABLE_KEY) !== 'false';
    this.relay = parse(h.setting(RELAY_KEY), { mode: 'cloud' as RelayMode, url: CLOUD_RELAY });
    this.remote = parse<RemoteHub | null>(h.setting(REMOTE_KEY), null);
    this.licence = h.setting(LICENCE_KEY) || '';
    this.ownTurn = h.setting(OWN_TURN_KEY) || '';
    this.email = h.setting(EMAIL_KEY) || '';
    this.clients = parse<HubClient[]>(h.setting(CLIENTS_KEY), [
      { id: 'p3n8w2k5r7t1y4u6', name: 'Lan’s laptop', platform: 'desktop', role: 'operator', pairedAt: iso(-9 * 864e5), lastSeen: iso(-3600e3), online: false },
      { id: 'h6v9b2n4m8q1w3e5', name: 'Front desk', platform: 'desktop', role: 'viewer', channels: [], pairedAt: iso(-30 * 864e5), lastSeen: iso(-60e3), online: true },
    ]);
    if (this.role === 'hub') this.goOnline();
    if (this.role === 'client' && this.remote) this.connectRemote();
    if (this.role === 'hub') h.later(1500, () => this.startDemoSession());
  }

  status(): HubStatus {
    return {
      role: this.role,
      name: this.name,
      hubId: HUB_ID,
      relay: { ...this.relay, url: this.relay.mode === 'lan' ? '' : this.relay.url },
      relayState: this.role === 'hub' ? this.relayState : 'off',
      discoverable: this.discoverable,
      ...(this.ownTurn ? { ownTurn: { keyId: this.ownTurn, state: 'ok' as const } } : {}),
      ...(this.role === 'hub' && this.pairing ? { pairing: structuredClone(this.pairing) } : {}),
      ...(this.remote ? { remote: this.role === 'client' ? { ...this.remote } : { hubId: this.remote.hubId, name: this.remote.name, role: this.remote.role, state: 'off' as const } } : {}),
    };
  }

  /** Remote devices for devices.list, while this computer views another Hub. */
  remoteDevices(): Device[] {
    if (this.role !== 'client' || !this.remote || this.remote.state === 'revoked') return [];
    const online = this.remote.state === 'online';
    const ref = { hubId: this.remote.hubId, hubName: this.remote.name };
    // As the core: the r- id, and nothing of how the Hub reaches the device.
    return this.hubDevices.map(({ rtspUrl: _u, cloudSerial: _s, ...d }) => ({
      ...structuredClone(d), id: `r-${d.id}`, host: '', port: 0, remote: ref,
      capabilities: [...(d.capabilities ?? ['playback', 'ptz', 'speed']), 'computer-recordings'],
      channels: d.channels.map((c) => ({ ...c, online: c.online && online })),
    }));
  }

  private managed(): void {
    if (this.role !== 'client' || this.remote?.state !== 'online') throw new RpcError(ErrorCode.Unreachable, 'The Hub is not connected');
    if (this.remote.manage === 'ok') return;
    if (this.remote.manage === 'version') throw new RpcError(ErrorCode.Unsupported, 'The Hub runs an older VNVR that cannot do this. Update VNVR on the Hub');
    throw new RpcError(ErrorCode.Forbidden, 'Only an owner of the Hub can manage its devices');
  }

  private hubDevice(id: string): Device {
    const d = this.hubDevices.find((x) => `r-${x.id}` === id);
    if (!d) throw new RpcError(ErrorCode.NotFound, 'Device not found');
    return d;
  }

  /** devices.update of an r- device: password "wrong" is refused, 10.255.x does not answer. */
  updateDevice(p: DeviceUpdate): Device {
    this.managed();
    const d = this.hubDevice(p.deviceId);
    const moved = p.host !== undefined || p.port !== undefined || p.rtspUrl !== undefined || p.serial !== undefined;
    if (moved && !p.password) throw new RpcError(ErrorCode.Invalid, 'Enter the password again to change the address');
    this.checkLogin(p.host ?? '', p.password);
    if (p.name) {
      d.name = p.name;
      if (d.channels.length === 1) d.channels[0].name = p.name;
    }
    if (p.host) d.host = p.host;
    if (p.port) d.port = p.port;
    this.h.emit({ method: 'devices.changed' });
    return this.remoteDevices().find((x) => x.id === p.deviceId)!;
  }

  removeDevice(id: string): void {
    this.managed();
    this.hubDevice(id);
    this.hubDevices = this.hubDevices.filter((x) => `r-${x.id}` !== id);
    this.h.emit({ method: 'devices.changed' });
  }

  private checkLogin(host: string, password?: string): void {
    if (password === 'wrong') throw new RpcError(ErrorCode.DeviceAuth, 'Wrong user name or password.');
    if (host.startsWith('10.255.')) throw new RpcError(ErrorCode.Unreachable, 'Cannot connect to the device.');
  }

  private addToHub(p: AddDeviceParams): Device {
    this.managed();
    if (p.groupId) throw new RpcError(ErrorCode.Invalid, 'Camera groups are not shared with the Hub');
    if (p.host && this.hubDevices.some((d) => d.host === p.host)) throw new RpcError(ErrorCode.Invalid, 'Device already added');
    this.checkLogin(p.host, p.password);
    const found = HUB_FOUND.find((f) => f.host === p.host);
    const count = p.link || found?.model?.includes('NVR') ? 8 : 1;
    const id = `h${++this.sessionSeq}${Date.now().toString(36)}`;
    const name = p.name || found?.model || p.host || 'NVR';
    this.hubDevices.push({
      id, name, host: p.host, port: p.port ?? 80, ...(p.link ? { link: p.link, cloudSerial: p.serial } : {}),
      info: { vendor: p.vendor || 'onvif', model: found?.model, channelCount: count },
      channels: Array.from({ length: count }, (_, i) => makeChannel(i + 1, count === 1 ? name : `Camera ${i + 1}`)),
    });
    this.h.emit({ method: 'devices.changed' });
    return this.remoteDevices().at(-1)!;
  }

  cloud(): HubCloud {
    const now = new Date();
    const periodStart = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), 1)).toISOString();
    const resetAt = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() + 1, 1)).toISOString();
    const out: HubCloud = { relayMode: this.relay.mode, relayState: 'off', plan: '', upgradeUrl: 'https://vnvr.app/cloud' };
    const lic: CloudLicence | undefined = this.licence
      ? { id: 'lic_demo', plan: 'cloud', turnBytes: 100 * GB, turnSessions: 8, expires: iso(20 * 864e5), status: 'ok' }
      : undefined;
    if (lic) out.licence = lic;
    out.account = { email: this.email, login: this.login };
    if (this.role !== 'hub' || this.relay.mode === 'lan') return out;
    // Signed out, the Hub does not use VNVR's relay: no plan to report.
    if (this.relay.mode === 'cloud' && !this.email) return { ...out, relayState: 'off' };
    out.relayState = this.relayState;
    if (this.relayState !== 'online') return out;
    if (this.relay.mode === 'self') {
      if (lic) lic.status = 'unsupported';
      return { ...out, plan: 'unlimited', usage: { metered: false, turnBytesUsed: 0, turnBytesCap: 0, turnSessions: 0, turnSessionsCap: 0, periodStart, resetAt } };
    }
    if (lic) {
      return { ...out, plan: 'cloud', usage: { metered: true, turnBytesUsed: 12.6 * GB, turnBytesCap: 100 * GB, turnSessions: 1, turnSessionsCap: 8, periodStart, resetAt } };
    }
    const full = this.freeUsed >= 5 * GB;
    return {
      ...out,
      plan: 'free',
      usage: { metered: true, turnBytesUsed: this.freeUsed, turnBytesCap: 5 * GB, turnSessions: 0, turnSessionsCap: 2, periodStart, resetAt },
      ...(full ? { lastLimit: 'turn_quota' as const, lastLimitAt: iso(-40 * 60e3) } : {}),
    };
  }

  /** Demo: the person finishes the sign-in in the browser. */
  cloudSignedIn(email = 'owner@example.com'): void {
    this.email = email;
    this.login = undefined;
    this.h.save(EMAIL_KEY, email);
    this.cloudChanged();
  }

  /** Demo: the free TURN quota is used up. */
  cloudFull(): void {
    this.freeUsed = 5.02 * GB;
    this.h.emit({ method: 'hub.cloud.changed', params: this.cloud() });
  }

  private cloudChanged(): void {
    this.h.emit({ method: 'hub.cloud.changed', params: this.cloud() });
  }

  readonly handlers: Record<string, (p: any) => unknown> = {
    'hub.cloud': () => this.cloud(),
    'hub.cloud.login': () => {
      this.login = { url: 'https://api.vnvr.app/login?id=demo', code: 'BCDF-GHJK', expires: iso(10 * 60e3) };
      this.cloudChanged();
      return this.cloud();
    },
    'hub.cloud.login.cancel': () => {
      this.login = undefined;
      this.cloudChanged();
      return this.cloud();
    },
    'hub.cloud.signout': () => {
      this.email = '';
      this.login = undefined;
      this.h.save(EMAIL_KEY, '');
      this.cloudChanged();
      return this.cloud();
    },
    'hub.cloud.licence': (p: { licence: string }) => {
      const v = (p?.licence ?? '').trim();
      if (v && !/^vnvr1\.[\w-]+\.[\w-]+$/.test(v)) throw new RpcError(ErrorCode.Invalid, 'This is not a VNVR Cloud licence key');
      if (v.includes('expired')) throw new RpcError(ErrorCode.Invalid, 'This licence key has expired');
      if (v.includes('other')) throw new RpcError(ErrorCode.Invalid, 'This licence key is for another Hub');
      if (v && this.role !== 'hub') throw new RpcError(ErrorCode.Invalid, 'Make this computer a Hub first');
      this.licence = v;
      this.h.save(LICENCE_KEY, v);
      this.cloudChanged();
      return this.cloud();
    },
    'hub.status': () => this.status(),
    'hub.config.set': (p: HubConfigSet) => {
      if (p?.role !== undefined) {
        if (!['standalone', 'hub', 'client'].includes(p.role)) throw invalid();
        if (p.role === 'client' && !this.remote) throw new RpcError(ErrorCode.Invalid, 'Pair with a Hub first');
      }
      let relay = this.relay;
      if (p?.relayMode !== undefined) {
        if (!['cloud', 'self', 'lan'].includes(p.relayMode)) throw invalid();
        const url = p.relayMode === 'cloud' ? CLOUD_RELAY : p.relayMode === 'self' ? (p.relayUrl ?? this.relay.url).trim() : this.relay.url;
        if (p.relayMode === 'self' && !/^wss:\/\/[^\s/]+/.test(url) && !/^ws:\/\/(localhost|127\.0\.0\.1|\[::1\])(:\d+)?(\/|$)/.test(url))
          throw new RpcError(ErrorCode.Invalid, 'Relay address must start with wss://');
        if (p.relayMode === 'self' && /^wss:\/\/relay\.vnvr\.app\.?([:/]|$)/i.test(url))
          throw new RpcError(ErrorCode.Invalid, "That is VNVR Cloud's relay. Choose VNVR Cloud and sign in");
        relay = { mode: p.relayMode, url };
      } else if (p?.relayUrl !== undefined) throw invalid();
      if (p?.discoverable !== undefined) {
        this.discoverable = !!p.discoverable;
        this.h.save(DISCOVERABLE_KEY, String(this.discoverable));
      }
      if (p?.name !== undefined) {
        const n = p.name.trim();
        if (!n || n.length > 64) throw new RpcError(ErrorCode.Invalid, 'Invalid name');
        this.name = n;
        this.h.save(NAME_KEY, n);
      }
      const relayChanged = relay.mode !== this.relay.mode || relay.url !== this.relay.url;
      this.relay = relay;
      this.h.save(RELAY_KEY, JSON.stringify(relay));
      if (p?.role !== undefined && p.role !== this.role) this.setRole(p.role);
      else if (relayChanged && this.role === 'hub') this.goOnline();
      this.changed();
      return this.status();
    },
    // A token containing "wrong" is refused, as Cloudflare would.
    'hub.turn.set': (p: { keyId: string; token: string }) => {
      const id = (p?.keyId ?? '').trim();
      const token = (p?.token ?? '').trim();
      if (id || token) {
        if (!/^[0-9a-f]{32}$/.test(id)) throw new RpcError(ErrorCode.Invalid, 'This is not a Cloudflare TURN key ID (32 letters and digits)');
        if (!token) throw new RpcError(ErrorCode.Invalid, 'This is not a Cloudflare TURN API token');
        if (token.includes('wrong')) throw new RpcError(ErrorCode.Invalid, 'Cloudflare did not accept this key. Check the key ID and the API token');
      }
      this.ownTurn = id;
      this.h.save(OWN_TURN_KEY, id);
      this.changed();
      return this.status();
    },
    'hub.pair.start': (p: { role: HubRole; channels?: HubChan[] }) => {
      if (this.role !== 'hub') throw new RpcError(ErrorCode.Invalid, 'This computer is not a Hub');
      if (!ROLES.includes(p?.role)) throw invalid();
      for (const c of p.channels ?? []) this.checkChannel(c);
      const gen = ++this.pairGen;
      const token = Math.random().toString(36).slice(2, 12);
      const link = `vnvr://pair?v=1&hub=${HUB_ID}&pk=mockKey&t=${token}&lan=192.168.1.10:47123&n=${encodeURIComponent(this.name)}`;
      this.pairing = { link, ...fakeQr(link), expiresAt: iso(5 * 60e3), role: p.role, ...(p.channels?.length ? { channels: p.channels } : {}) };
      this.changed();
      // A device opens the link a few seconds later and waits for the owner.
      this.h.later(4000, () => {
        if (this.pairGen !== gen || !this.pairing) return;
        this.pairing.request = { name: 'Minh’s laptop', platform: 'desktop', sas: '482 913' };
        this.changed();
      });
      this.h.later(5 * 60e3, () => {
        if (this.pairGen !== gen || !this.pairing || this.pairing.done) return;
        this.pairing = null;
        this.changed();
      });
      return structuredClone(this.pairing);
    },
    'hub.handover.start': (p: { maintenanceDays: number; installer?: string }) => {
      if (this.role !== 'hub') throw new RpcError(ErrorCode.Invalid, 'This computer is not a Hub');
      if (![0, 7, 30, 90].includes(p?.maintenanceDays)) throw invalid();
      const gen = ++this.pairGen;
      const token = Math.random().toString(36).slice(2, 12);
      const inst = p.installer?.trim() ?? '';
      const link = `vnvr://pair?v=1&hub=${HUB_ID}&pk=mockKey&t=${token}&lan=192.168.1.10:47123&n=${encodeURIComponent(this.name)}&ho=1&md=${p.maintenanceDays}${inst ? `&in=${encodeURIComponent(inst)}` : ''}`;
      this.pairing = { link, ...fakeQr(link), expiresAt: iso(5 * 60e3), role: 'owner', handover: { maintenanceDays: p.maintenanceDays, ...(inst ? { installer: inst } : {}) } };
      this.changed();
      // The customer's phone or computer opens the link and agrees to keep maintenance.
      this.h.later(4000, () => {
        if (this.pairGen !== gen || !this.pairing?.handover) return;
        this.pairing.request = { name: 'Customer’s computer', platform: 'desktop', sas: '615 204' };
        this.pairing.handover.maintenanceAllowed = p.maintenanceDays > 0;
        this.changed();
      });
      return structuredClone(this.pairing);
    },
    'hub.pair.confirm': (p: { accept: boolean }) => {
      if (!this.pairing?.request) throw new RpcError(ErrorCode.NotFound, 'No device is waiting');
      if (typeof p?.accept !== 'boolean') throw invalid();
      if (!p.accept) {
        this.pairing = null;
        this.changed();
        return {};
      }
      const c: HubClient = {
        id: Math.random().toString(36).slice(2, 18).padEnd(16, 'a'),
        name: this.pairing.request.name,
        platform: this.pairing.request.platform,
        role: this.pairing.role,
        channels: this.pairing.channels ?? [],
        pairedAt: iso(0),
        online: false,
      };
      const ho = this.pairing.handover;
      if (ho) {
        // Like hub/handover.go: installer and owner devices become maintenance or go.
        const until = ho.maintenanceAllowed && ho.maintenanceDays ? iso(ho.maintenanceDays * 864e5) : undefined;
        let removed = 0;
        this.clients = this.clients.flatMap((x) => {
          if (x.role !== 'owner' && !x.access) return [x];
          if (until) return [{ ...x, role: 'operator' as HubRole, access: 'maintenance' as const, expiresAt: until }];
          removed++;
          return [];
        });
        this.pairing.handover = { ...ho, done: true, removed, ...(until ? { maintenanceUntil: until } : {}) };
        this.onAudit('hub.handover', c.id, { owner: c.name, maintenanceDays: until ? ho.maintenanceDays : 0, removed });
      } else this.onAudit('hub.pair', c.id, { name: c.name, role: c.role });
      if (!ho && this.installerMode?.()) c.access = 'installer';
      this.clients.push(c);
      this.saveClients();
      this.pairing = { ...this.pairing, request: undefined, done: c };
      this.changed();
      this.clientsChanged();
      return {};
    },
    'hub.pair.cancel': () => {
      this.pairGen++;
      this.pairing = null;
      this.changed();
      return {};
    },
    'hub.clients.list': () => ({ clients: structuredClone(this.clients) }),
    'hub.clients.update': (p: { id: string; role: HubRole; channels: HubChan[] }) => {
      const c = this.client(p?.id);
      if (!ROLES.includes(p.role) || !Array.isArray(p.channels)) throw invalid();
      for (const ch of p.channels) this.checkChannel(ch);
      c.role = p.role;
      c.channels = p.channels;
      this.saveClients();
      this.clientsChanged();
      return {};
    },
    'hub.clients.revoke': (p: { id: string }) => {
      this.client(p?.id);
      this.clients = this.clients.filter((c) => c.id !== p.id);
      this.saveClients();
      const before = this.sessions.length;
      this.sessions = this.sessions.filter((s) => s.clientId !== p.id);
      this.clientsChanged();
      if (before !== this.sessions.length) this.sessionsChanged();
      return {};
    },
    'hub.sessions.list': () => ({ sessions: this.liveSessions() }),
    'hub.sessions.close': (p: { id: string }) => {
      if (!this.sessions.some((s) => s.id === p?.id)) throw new RpcError(ErrorCode.NotFound, 'Session not found');
      const s = this.sessions.find((x) => x.id === p.id)!;
      this.sessions = this.sessions.filter((x) => x.id !== p.id);
      this.sessionsChanged();
      // Like a real client, it comes back on its own a little later.
      this.h.later(20_000, () => {
        if (this.role === 'hub' && this.clients.some((c) => c.id === s.clientId)) this.startDemoSession();
      });
      return {};
    },
    'hub.connect.preview': (p: { link: string }) => {
      const l = parseLink(p?.link);
      return { hubId: l.hub, hubName: l.name || 'VNVR Hub', sas: '730 158', ...(l.handover ? { handover: l.handover } : {}) };
    },
    'hub.connect.pair': async (p: { link: string; allowMaintenance?: boolean }) => {
      const l = parseLink(p?.link);
      // The owner compares the code on the Hub and accepts.
      await new Promise((r) => setTimeout(r, 2500));
      if (p.link.includes('expired')) throw new RpcError(ErrorCode.Invalid, 'The pairing link is wrong, used or expired');
      if (p.link.includes('reject')) throw new RpcError(ErrorCode.Forbidden, 'Pairing was rejected on the Hub');
      const md = l.handover && p.allowMaintenance ? l.handover.maintenanceDays : 0;
      this.remote = {
        hubId: l.hub,
        name: l.name || 'VNVR Hub',
        state: 'connecting',
        role: l.handover || p.link.includes('owner') ? 'owner' : 'operator',
        ...(l.handover ? { handover: { at: iso(0), ...(l.handover.installer ? { installer: l.handover.installer } : {}), ...(md ? { maintenanceUntil: iso(md * 864e5) } : {}) } } : {}),
      };
      this.access = p.link.includes('owner-old') ? 'version' : p.link.includes('owner-some') ? 'cameras' : undefined;
      if (l.handover && !md) this.remoteAccess = this.remoteAccess.filter((a) => a.self);
      this.onAudit('hub.connect', l.hub, { name: this.remote.name, role: this.remote.role, handover: l.handover ? true : undefined });
      this.h.save(REMOTE_KEY, JSON.stringify(this.remote));
      this.setRole('client');
      this.changed();
      return this.status();
    },
    'hub.remote.access.list': () => {
      if (this.role !== 'client' || this.remote?.state !== 'online') throw new RpcError(ErrorCode.Unreachable, 'The Hub is not connected');
      if (this.remote.role !== 'owner') throw new RpcError(ErrorCode.Forbidden, 'Not allowed');
      return { clients: structuredClone(this.remoteAccess) };
    },
    'hub.remote.access.revoke': (p: { id: string }) => {
      if (this.role !== 'client' || this.remote?.state !== 'online') throw new RpcError(ErrorCode.Unreachable, 'The Hub is not connected');
      if (this.remote.role !== 'owner') throw new RpcError(ErrorCode.Forbidden, 'Not allowed');
      const a = this.remoteAccess.find((x) => x.id === p?.id);
      if (!a) throw new RpcError(ErrorCode.NotFound, 'Device not found');
      if (a.self) throw new RpcError(ErrorCode.Invalid, 'This computer cannot remove itself');
      this.remoteAccess = this.remoteAccess.filter((x) => x.id !== p.id);
      this.onAudit('hub.clientRevoke', p.id, { name: a.name, remote: true });
      return {};
    },
    'hub.remote.devices.scan': async () => {
      this.managed();
      await new Promise((r) => setTimeout(r, 1200));
      return { found: structuredClone(HUB_FOUND) };
    },
    'hub.remote.devices.add': (p: AddDeviceParams) => ({ device: this.addToHub(p) }),
    'hub.connect.forget': () => {
      this.remote = null;
      this.h.save(REMOTE_KEY, '');
      if (this.role === 'client') this.setRole('standalone');
      this.changed();
      return this.status();
    },
  };

  /** For tests and the demo: the Hub removes this computer. */
  revokeThis(): void {
    if (!this.remote) return;
    this.remote = { ...this.remote, state: 'revoked', path: undefined, error: 'This computer was removed from the Hub; pair again' };
    this.changed();
    this.h.emit({ method: 'devices.changed' });
  }

  /** Like the core: sessions are re-sent when a watched track opens or closes. */
  tracksChanged(): void {
    if (this.role === 'hub' && this.sessions.length) this.sessionsChanged();
  }

  // ---- internals ----

  private setRole(role: Role): void {
    const was = this.role;
    this.role = role;
    this.h.save(ROLE_KEY, role);
    if (role === 'hub') this.goOnline();
    else {
      this.pairing = null;
      if (this.sessions.length) {
        this.sessions = [];
        this.sessionsChanged();
      }
    }
    if (role === 'client') this.connectRemote();
    if (was === 'client' || role === 'client') this.h.emit({ method: 'devices.changed' });
  }

  private goOnline(): void {
    if (this.relay.mode === 'lan') {
      this.relayState = 'off';
      return;
    }
    this.relayState = 'connecting';
    this.h.later(900, () => {
      if (this.role !== 'hub' || this.relay.mode === 'lan') return;
      this.relayState = this.relay.url.includes('down') ? 'error' : 'online';
      this.changed();
    });
  }

  private connectRemote(): void {
    if (!this.remote) return;
    this.remote = { ...this.remote, state: 'connecting', error: undefined };
    this.h.later(1200, () => {
      if (this.role !== 'client' || !this.remote || this.remote.state === 'revoked') return;
      this.remote = { ...this.remote, state: 'online', path: 'p2p', manage: this.remote.role !== 'owner' ? 'role' : (this.access ?? 'ok') };
      this.changed();
      this.h.emit({ method: 'devices.changed' });
    });
  }

  private startDemoSession(): void {
    const c = this.clients.find((x) => x.online) ?? this.clients[0];
    if (!c || this.role !== 'hub' || this.sessions.some((s) => s.clientId === c.id)) return;
    this.sessions.push({ id: `s${++this.sessionSeq}`, clientId: c.id, name: c.name, path: 'relay', rttMs: 84, since: iso(0), tracks: [] });
    this.sessionsChanged();
  }

  /** The demo session watches the first two tracks open on this mock. */
  private liveSessions(): HubSession[] {
    const watched = this.h.tracks().slice(0, 2).map((t) => ({ deviceId: t.deviceId, channel: t.channel, kind: 'live' as const }));
    return this.sessions.map((s, i) => ({ ...structuredClone(s), tracks: i === 0 ? watched : [] }));
  }

  private checkChannel(c: HubChan): void {
    const d = this.h.devices().find((x) => x.id === c?.deviceId);
    if (!d || !d.channels.some((x) => x.index === c.channel)) throw invalid();
  }

  private client(id: string): HubClient {
    const c = this.clients.find((x) => x.id === id);
    if (!c) throw new RpcError(ErrorCode.NotFound, 'Device not found');
    return c;
  }

  private saveClients(): void {
    this.h.save(CLIENTS_KEY, JSON.stringify(this.clients));
  }

  changed(): void {
    this.h.emit({ method: 'hub.changed', params: this.status() });
    this.cloudChanged();
  }

  private clientsChanged(): void {
    this.h.emit({ method: 'hub.clients.changed', params: { clients: structuredClone(this.clients) } });
  }

  sessionsChanged(): void {
    this.h.emit({ method: 'hub.sessions.changed', params: { sessions: this.liveSessions() } });
  }
}

function invalid(): RpcError {
  return new RpcError(ErrorCode.Invalid, 'Invalid parameters');
}

function iso(offsetMs: number): string {
  return new Date(Date.now() + offsetMs).toISOString();
}

function parse<T>(raw: string | undefined, fallback: T): T {
  if (!raw) return fallback;
  try {
    return JSON.parse(raw) as T;
  } catch {
    return fallback;
  }
}

function parseLink(link: string): { hub: string; name: string; handover?: { installer?: string; maintenanceDays: number } } {
  let u: URL;
  try {
    u = new URL(String(link ?? '').trim());
  } catch {
    throw new RpcError(ErrorCode.Invalid, 'This is not a valid pairing link');
  }
  const hub = u.searchParams.get('hub') ?? '';
  if (u.protocol !== 'vnvr:' || !/^[a-z2-7]{16}$/.test(hub) || !u.searchParams.get('t'))
    throw new RpcError(ErrorCode.Invalid, 'This is not a valid pairing link');
  if (u.searchParams.get('v') !== '1') throw new RpcError(ErrorCode.Invalid, 'This pairing link needs a newer VNVR');
  if (hub === HUB_ID) throw new RpcError(ErrorCode.Invalid, 'This is the link of this computer');
  const inst = u.searchParams.get('in') ?? '';
  const md = Number(u.searchParams.get('md') ?? 0);
  const handover = u.searchParams.get('ho') === '1' ? { maintenanceDays: [0, 7, 30, 90].includes(md) ? md : 0, ...(inst ? { installer: inst } : {}) } : undefined;
  return { hub, name: u.searchParams.get('n') ?? '', ...(handover ? { handover } : {}) };
}

/** A QR-looking pattern (not a real code: the mock has no encoder). */
function fakeQr(link: string): { qr: string; qrSize: number } {
  const n = 29;
  let h = 2166136261;
  for (const c of link) h = Math.imul(h ^ c.charCodeAt(0), 16777619);
  const parts: string[] = [];
  const finder = (x: number, y: number) => {
    parts.push(`M${x} ${y}h7v7h-7z`, `M${x + 1} ${y + 1}v5h5v-5z`, `M${x + 2} ${y + 2}h3v3h-3z`);
  };
  finder(0, 0);
  finder(n - 7, 0);
  finder(0, n - 7);
  for (let y = 0; y < n; y++)
    for (let x = 0; x < n; x++) {
      if ((x < 8 && y < 8) || (x > n - 9 && y < 8) || (x < 8 && y > n - 9)) continue;
      h = Math.imul(h ^ (x * 31 + y), 16777619);
      if ((h >>> 13) & 1) parts.push(`M${x} ${y}h1v1h-1z`);
    }
  return { qr: parts.join(''), qrSize: n };
}
