// Mock core: the same Transport as the Tauri shell, backed by fake devices and a
// looping local test video, so the interface runs without vnvr-core
// (`pnpm dev` in a browser, or `VITE_CORE=mock pnpm tauri dev`).
//
// Playback: live.open returns `mock:<video url>` as mseUrl; the real MSE player
// reads it through MockMseSocket (mse-socket.ts), which streams the fragmented
// test video with the gateway's WebSocket protocol.

import type { Transport } from '../client.ts';
import { MockAlerts } from './alerts.ts';
import { MockNotify } from './notify.ts';
import { MockScan } from './scan.ts';
import { MockStats } from './stats.ts';
import { MockRules } from './rules.ts';
import { MockPlates } from './plates.ts';
import { MockSeen } from './seen.ts';
import { MockGates } from './gates.ts';
import { MockPeople } from './people.ts';
import { mcpHandlers } from './mcp.ts';
import { MockFlows } from './flows.ts';
import { MockLab } from './lab.ts';
import { MockBackup } from './backup.ts';
import { MockOffsite } from './offsite.ts';
import { MockOutages } from './outages.ts';
import { MockSpeed } from './speed.ts';
import { receiveHandlers } from './handover.ts';
import { siteHandlers } from './site.ts';
import { partFor } from '../../lib/alert-rules.ts';
import { usesEvents } from '../../lib/schedule.ts';
import { STANDARD_CLASSES } from '../../lib/ai.ts';
import { areasOf, centroid, contains } from '../../lib/zones.ts';
import { RpcError } from '../client.ts';
import {
  ErrorCode,
  PROTOCOL_VERSION,
  type AddDeviceParams,
  type DiagDebug,
  type Stats,
  type DiagReportParams,
  type AIPlatesSearchParams,
  type AISearchResult,
  type DeviceEventsInfo,
  type DeviceGroup,
  type GroupChannel,
  type DeviceUpdate,
  type LocalRecording,
  type LocalRecordingSettings,
  type LocalRecordingPatch,
  type PictureKind,
  type RecordingConfig,
  type RecordingConfigPatch,
  type StreamKind,
  type NoticeItem,
  type Channel,
  type Device,
  type DeviceEvent,
  type Zone,
  type ZonePoint,
  type EventKind,
  type EventsListParams,
  EVENT_KINDS,
  type Found,
  type LiveOpenParams,
  type PlaybackOpenParams,
  type Recording,
  type RecordingsSearchParams,
  type LiveTicket,
  type Notification,
  type PtzChannelParams,
  type PtzMoveParams,
  type PtzPresetParams,
  type StreamState,
  type Vendor,
  type ToolsConnectParams,
  type ToolsActivateParams,
  type ToolsActivateResult,
  type ToolsConnectResult,
  type OutageConfig,
} from '../types.ts';
import { makeChannel, seedDevices, seedEvents, seedFound, seedHosts } from './fixtures.ts';
import { MockHub } from './hub.ts';
import { MockStorage } from './storage.ts';
import { MockSecurity } from './security.ts';
import { MockConfig } from './config.ts';
import { passwordProblem } from '../../lib/device-config.ts';
import { MockInstaller } from './installer.ts';
import { MockAI, seedAIEvents } from './ai.ts';

export interface MockOptions {
  /** Simulated latency per call, in ms. 0 in tests. */
  latencyMs?: number;
  /** URL of the looping test video. */
  videoUrl?: string;
  /** Dev server only: a folder with a real AI lab run (vite serves /__lab-sample). */
  labSample?: string;
  /** Persist settings in localStorage (browser only). */
  persist?: boolean;
  /** Start with these devices instead of the demo set. */
  devices?: Device[];
  /** Every this many ms one live track drops and reconnects (0: never). */
  flakyEveryMs?: number;
  /** Every this many ms a made-up motion event starts and ends a few seconds later (0: never). */
  eventEveryMs?: number;
  /** Start with AI on for a few channels, a model pack, a plugin and past detections (browser demo). */
  aiDemo?: boolean;
}

type Handler = (params: any) => unknown;

const REC_DIR = '/Users/demo/Movies/VNVR/Recordings';
/** Folders the demo takes for a NAS. */
const NET_DIR = /^(\/Volumes\/|\\\\)/;
const STORAGE_KEY = 'vnvr.mock.settings';

const MOCK_WEBCAMS = [{ id: 'cam-built-in', name: 'FaceTime HD Camera' }, { id: 'cam-usb', name: 'USB Camera' }, { id: 'cam-busy', name: 'Webcam (Busy)' }];

/** Opens the video of a mock device added with the password "encrypted". */
export const MOCK_VIDEO_KEY = 'ABCDEF';

export class MockCore implements Transport {
  private failedAdd: string | null = null;
  private debugMode: DiagDebug = { on: false };
  private statsChoice: Stats = { available: true, asked: false, enabled: false };
  devices: Device[];
  /** Camera groups (groups.*). */
  groups: DeviceGroup[] = [];
  /** Arranged cameras by recorder or group (devices.order.set). */
  order: Record<string, string[]> = {};
  /** Tools page logins to devices not added (tools.connect). */
  private tools = new Map<string, Device>();
  /** Factory-new hosts activated in this session (tools.activate). */
  private activated = new Set<string>();
  private toolSeq = 0;
  readonly settings = new Map<string, string>();
  readonly tracks = new Map<string, { deviceId: string; channel: number; state: StreamState }>();
  /** Every PTZ command received, for tests and the demo. */
  readonly ptzLog: Array<{ method: string } & Record<string, unknown>> = [];
  private readonly listeners = new Set<(n: Notification) => void>();
  private readonly opts: Required<Omit<MockOptions, 'devices'>>;
  private seq = 0;
  private flakyTimer: ReturnType<typeof setInterval> | undefined;
  private eventTimer: ReturnType<typeof setInterval> | undefined;
  private zoneTimer: ReturnType<typeof setInterval> | undefined;
  private gateTimer: ReturnType<typeof setInterval> | undefined;
  private plateTimer: ReturnType<typeof setInterval> | undefined;
  gates!: MockGates;
  people!: MockPeople;
  flows!: MockFlows;
  private readonly eventEnds = new Set<ReturnType<typeof setTimeout>>();
  /** Stored events, any order. */
  events: DeviceEvent[];
  private eventSeq = 0;
  private liveSeq = 0;
  private liveWatches = new Map<string, ReturnType<typeof setInterval>>();
  /** Channels that just dropped: reopening them takes a moment, like a real reconnect. */
  private readonly recovering = new Map<string, number>();
  private readonly clips = new Map<string, number>();
  /** Recording on this computer: channel key -> stream. */
  private readonly recOn = new Map<string, StreamKind>();
  /** Mode, schedule and event settings per channel (kept while off, as the core does). */
  private readonly recPrefs = new Map<string, Omit<LocalRecordingSettings, 'enabled' | 'stream' | 'state'>>();
  /** Notification providers (Telegram, Zalo, webhook); secrets stay there. */
  readonly notify = new MockNotify();
  readonly stats: MockStats = new MockStats({
    channelOk: (id, ch) => {
      try {
        this.channel(id, ch);
        return true;
      } catch {
        return false;
      }
    },
  });
  readonly rules: MockRules = new MockRules({
    channels: () => this.ai.ruleChannels(),
    channelOk: (id, ch) => {
      try {
        this.channel(id, ch);
        return true;
      } catch {
        return false;
      }
    },
  });
  readonly seen: MockSeen = new MockSeen({
    plates: () => this.plates.live,
    fleet: () => this.gates.fleet,
    person: () => this.people.people[0],
    channelOk: (id, ch) => {
      try {
        this.channel(id, ch);
        return true;
      } catch {
        return false;
      }
    },
    start: (id, ch, kind) => this.startEvent(id, ch, kind, kind === 'person' ? 'person' : 'car', 'ai').id,
    end: (id) => this.endEvent(id),
    emit: (deviceId, channel) => this.emit({ method: 'ai.seen.new', params: { deviceId, channel } }),
    later: (ms, fn) => {
      const t = setTimeout(() => {
        this.timers.delete(t);
        fn();
      }, ms);
      this.timers.add(t);
    },
  });
  readonly plates: MockPlates = new MockPlates({
    emit: () => this.emitLater({ method: 'ai.plates.changed', params: {} }),
    fleet: () => this.gates.fleet,
    cameras: () => this.devices.flatMap((d) => d.channels.slice(0, 2).map((c) => ({ deviceId: d.id, channel: c.index }))),
    channelOk: (id, ch) => {
      try {
        this.channel(id, ch);
        return true;
      } catch {
        return false;
      }
    },
  });
  readonly scan: MockScan = new MockScan({
    emit: (n) => this.emit(n),
    channelOk: (id, ch) => {
      try {
        this.channel(id, ch);
        return true;
      } catch {
        return false;
      }
    },
  });
  /** Per-camera alert rules and the check of each event. */
  readonly alerts: MockAlerts;
  /** Demo: the next zone detection is inside (true) or outside the zones. */
  private zoneDemoInside = true;
  private recCfg = { enabled: false, dir: REC_DIR, retentionDays: 30, minFreePercent: 15 };
  private clipSeq = 0;
  /** Clips that get a copy with the AI's boxes, and how far it is. */
  private readonly boxClips = new Map<string, number>();
  private drawBoxes(clipId: string): void {
    const step = () => {
      const progress = this.boxClips.get(clipId);
      if (progress === undefined) return;
      if (progress >= 1) {
        this.boxClips.delete(clipId);
        this.emit({ method: 'clip.boxes', params: { clipId, state: 'done', progress: 1, path: `/Users/demo/Movies/VNVR/demo-${clipId}-AI.mp4`, bytes: 6_400_000 } });
        return;
      }
      this.emit({ method: 'clip.boxes', params: { clipId, state: 'running', progress } });
      this.boxClips.set(clipId, Math.min(1, progress + 0.07));
      setTimeout(step, 500);
    };
    setTimeout(step, 0);
  }
  /** The notification center, newest last. */
  private notices: NoticeItem[] = [];
  private noticeSeq = 0;
  private readonly handlers: Record<string, Handler>;
  /** Remote access: role, pairing, sessions and the Hub this computer views. */
  readonly hub: MockHub;
  /** Security health check. */
  readonly security: MockSecurity;
  /** Device configuration. */
  readonly config: MockConfig;
  /** What pictures and recordings take, and clearing pictures. */
  readonly storage: MockStorage;
  /** Installer mode and the audit log. */
  readonly installer: MockInstaller;
  /** VNVR's own detection: switches, AI files, detectors. */
  readonly ai: MockAI;
  /** The AI video lab (ai.lab.*). */
  readonly lab: MockLab;
  readonly backup: MockBackup;
  readonly offsite: MockOffsite;
  readonly outages: MockOutages;
  readonly speed: MockSpeed;
  private readonly timers = new Set<ReturnType<typeof setTimeout>>();

  constructor(opts: MockOptions = {}) {
    this.opts = {
      latencyMs: opts.latencyMs ?? 0,
      videoUrl: opts.videoUrl ?? '',
      persist: opts.persist ?? false,
      flakyEveryMs: opts.flakyEveryMs ?? 0,
      eventEveryMs: opts.eventEveryMs ?? 0,
      aiDemo: opts.aiDemo ?? false,
      labSample: opts.labSample ?? '',
    };
    this.devices = structuredClone(opts.devices ?? seedDevices());
    this.events = opts.devices ? [] : seedEvents(this.devices, Date.now());
    this.eventSeq = this.events.reduce((n, e) => Math.max(n, e.id), 0);
    if (!opts.devices) this.seedNotices(Date.now());
    if (this.opts.eventEveryMs > 0) {
      this.eventTimer = setInterval(() => this.randomEvent(), this.opts.eventEveryMs);
      this.zoneTimer = setInterval(() => this.zoneDemo(), ZONE_DEMO_MS);
    }
    if (this.opts.persist) this.loadSettings();
    if (this.opts.flakyEveryMs > 0) this.flakyTimer = setInterval(() => this.dropOneTrack(), this.opts.flakyEveryMs);

    this.hub = new MockHub({
      emit: (n) => this.emitLater(n),
      devices: () => this.devices,
      tracks: () => [...this.tracks.values()].filter((t) => !t.deviceId.startsWith('r-')),
      setting: (k) => this.settings.get(k),
      save: (k, v) => {
        this.settings.set(k, v);
        this.saveSettings();
      },
      later: (ms, fn) => {
        const t = setTimeout(() => {
          this.timers.delete(t);
          fn();
        }, ms);
        this.timers.add(t);
      },
    });

    this.outages = new MockOutages(() => this.devices, () => this.emit({ method: 'outages.changed' }));
    this.backup = new MockBackup({ emit: (n) => this.emit(n), devices: () => this.devices.length });
    this.offsite = new MockOffsite({ emit: (n) => this.emit(n), clouds: () => this.backup.clouds, video: opts.videoUrl ?? '',
      cameras: () => this.devices.filter((d) => !d.remote).flatMap((d) => d.channels.map((c) => ({ deviceId: d.id, channel: c.index,
        name: d.channels.length > 1 && c.name ? `${d.name} - ${c.name}` : d.name, recorded: this.recCfg.enabled && this.recOn.has(`${d.id}:${c.index}`) }))) });
    this.speed = new MockSpeed({ emit: (n) => this.emit(n) });
    this.lab = new MockLab({ emit: (n) => this.emit(n), videoUrl: opts.videoUrl ?? '', sample: opts.labSample });
    this.ai = new MockAI({
      emit: (n) => this.emitLater(n),
      devices: () => this.devices,
      events: () => this.events,
      zonesChanged: (id, ch, ids) => this.alerts.pruneZones(id, ch, ids),
      slow: (ms) => (this.opts.latencyMs ? sleep(ms) : Promise.resolve()),
      later: (ms, fn) => {
        const t = setTimeout(() => {
          this.timers.delete(t);
          fn();
        }, ms);
        this.timers.add(t);
      },
    });
    this.gates = new MockGates({
      channelOk: (id, ch) => {
        try {
          this.channel(id, ch);
          return true;
        } catch {
          return false;
        }
      },
      channel: (id, ch) => {
        const c = this.ai.config(id, ch);
        return { ai: this.ai.on.has(`${id}:${ch}`), plates: !!c.plates, line: c.zones.some((z) => z.type === 'line') };
      },
      turnOnPlates: (id, ch) => this.ai.turnOnPlates(id, ch),
      emit: (n) => this.emitLater(n),
      paused: () => this.ai.paused,
    });
    this.notify.usedBy = (id) => this.flows.usedBy(id);
    this.people = new MockPeople({ emit: (n) => this.emitLater(n), ready: () => this.notify.readyNames() });
    this.flows = new MockFlows({
      emit: (n) => this.emitLater(n),
      slow: (ms) => (this.opts.latencyMs ? sleep(ms) : Promise.resolve()),
      config: (id, ch) => this.ai.config(id, ch),
      enabled: (id, ch) => this.ai.on.has(`${id}:${ch}`),
      detectors: () => ({ list: this.ai.detectors, active: this.ai.active }),
      services: () => this.ai.extra.serviceList,
      paused: () => this.ai.paused,
      identities: () => this.notify.identities(),
      camera: (id, ch) => {
        const d = this.devices.find((x) => x.id === id);
        return d?.channels.find((x) => x.index === ch)?.name || d?.name || '';
      },
    });
    this.ai.peopleState = () => (this.people.people.some((p) => p.faces.length) ? 'on' : 'empty');
    this.ai.gateFeature = () => this.gates.feature(this.ai.paused);
    if (this.opts.aiDemo && !opts.devices) {
      this.ai.seedDemo();
      this.gates.seedDemo();
      this.plates.seedDemo();
      if (this.opts.eventEveryMs > 0) this.plateTimer = setInterval(() => !this.ai.paused && this.plates.tick(), 9e3);
      this.people.seedDemo();
      this.flows.seedDemo();
      this.seen.seedDemo();
      if (this.opts.eventEveryMs > 0) this.gateTimer = setInterval(() => !this.ai.paused && this.gates.tick(), 40e3);
      this.events.push(...seedAIEvents(Date.now(), this.eventSeq + 1));
      // Who was recognised, on a few person events.
      const known = this.people.people;
      this.events.filter((e) => e.source === 'ai' && e.kind === 'person').forEach((e, i) => {
        if (i % 3 === 0) e.people = [{ id: known[i % 2].id, name: known[i % 2].name }];
      });
      this.eventSeq = this.events.reduce((n, e) => Math.max(n, e.id), 0);
    }

    this.security = new MockSecurity(() => this.devices, (n) => this.emitLater(n));
    this.config = new MockConfig({
      devices: () => [...this.devices, ...this.tools.values()],
      emit: (n) => this.emitLater(n),
      later: (ms, fn) => {
        const t = setTimeout(() => {
          this.timers.delete(t);
          fn();
        }, ms);
        this.timers.add(t);
      },
      changed: () => this.emitLater({ method: 'devices.changed' }),
    });

    this.storage = new MockStorage({
      slow: this.opts.latencyMs ? 500 : 0,
      later: (ms, fn) => {
        const t = setTimeout(() => {
          this.timers.delete(t);
          fn();
        }, ms);
        this.timers.add(t);
      },
      clear: (kind, before) => this.dropPictures(kind, before),
      record: (d) => this.installer.record('pictures.clear', '', d),
    });

    this.installer = new MockInstaller({
      emit: (n) => this.emitLater(n),
      devices: () => this.devices,
      add: (p) => this.add(p),
      hubStatus: () => this.hub.status(),
      hubClients: () => this.hub.clients,
      recordingEnabled: (id, ch) => this.recOn.has(`${id}:${ch}`),
      setting: (k) => this.settings.get(k),
      save: (k, v) => {
        this.settings.set(k, v);
        this.saveSettings();
      },
      later: (ms, fn) => {
        const t = setTimeout(() => {
          this.timers.delete(t);
          fn();
        }, ms);
        this.timers.add(t);
      },
    });
    this.hub.onAudit = (kind, target, detail) => this.installer.record(kind, target, detail);
    this.hub.installerMode = () => this.installer.enabled;

    this.alerts = new MockAlerts({
      devices: () => this.devices,
      zoneIds: (id, ch) => this.ai.config(id, ch).zones.map((z) => z.id),
      providersReady: () => this.notify.ready().length > 0,
      quiet: (now) => this.notify.allQuiet(now),
    });

    this.handlers = {
      ...this.alerts.handlers,
      ...this.notify.handlers,
      ...this.scan.handlers,
      ...this.stats.handlers,
      ...this.rules.handlers,
      ...this.plates.handlers,
      ...this.seen.handlers,
      'ai.plates.search': (p: AIPlatesSearchParams) => {
        const found = this.plates.search(p);
        if (!p.scan) return found;
        const s = this.scan.handlers['ai.search']!({ channels: p.channels, from: p.from, to: p.to }) as AISearchResult;
        return { ...found, jobId: s.jobId, coverage: s.coverage };
      },
      ...this.gates.handlers,
      ...this.people.handlers,
      ...this.flows.handlers,
      ...mcpHandlers(),
      ...this.hub.handlers,
      ...this.security.handlers,
      ...this.config.handlers,
      ...this.installer.handlers,
      ...receiveHandlers(),
      ...siteHandlers((p) => ({ device: structuredClone(this.add(p)) })),
      ...this.ai.handlers,
      ...this.lab.handlers,
      ...this.backup.handlers,
      ...this.offsite.handlers,
      ...this.speed.handlers,
      'devices.update': (p: DeviceUpdate) => ({ device: structuredClone(p?.deviceId?.startsWith('r-') ? this.hub.updateDevice(p) : this.update(p)) }),
      'groups.add': (p: { name: string; deviceIds?: string[]; channels?: GroupChannel[] }) => {
        const name = groupName(p?.name);
        const cams = (p.deviceIds ?? []).map((id) => this.device(id));
        if (cams.some((d) => d.channels.length !== 1)) throw new RpcError(ErrorCode.Invalid, 'Only a single camera can join a group, not a recorder');
        const channels = this.groupChannels(p.channels ?? []);
        const group: DeviceGroup = { id: `g${Date.now().toString(36)}${(this.seq++).toString(36)}`, name, ...(channels.length ? { channels } : {}) };
        this.groups.push(group);
        for (const d of cams) d.groupId = group.id;
        this.installer.record('device.group', name, { action: 'add', cameras: cams.length + channels.length });
        this.emitLater({ method: 'devices.changed' });
        return { group: { ...group } };
      },
      'groups.update': (p: { groupId: string; name: string; channels?: GroupChannel[] }) => {
        const name = groupName(p?.name);
        const g = this.groups.find((x) => x.id === p?.groupId);
        if (!g) throw new RpcError(ErrorCode.NotFound, 'Group not found');
        if (p.channels) {
          const have = this.recorderKeys();
          const channels = [...this.groupChannels(p.channels), ...(g.channels ?? []).filter((c) => !have.has(`${c.deviceId}:${c.channel}`))];
          if (JSON.stringify(channels) !== JSON.stringify(g.channels ?? [])) {
            g.channels = channels;
            this.installer.record('device.group', name, { action: 'cameras', to: channels.length });
            this.emitLater({ method: 'devices.changed' });
          }
        }
        if (g.name !== name) {
          this.installer.record('device.group', name, { action: 'rename', from: g.name, to: name });
          g.name = name;
          this.emitLater({ method: 'devices.changed' });
        }
        return { group: { ...g } };
      },
      'groups.remove': (p: { groupId: string }) => {
        const g = this.groups.find((x) => x.id === p?.groupId);
        if (!g) throw new RpcError(ErrorCode.NotFound, 'Group not found');
        this.groups = this.groups.filter((x) => x !== g);
        for (const d of this.devices) if (d.groupId === g.id) delete d.groupId;
        this.installer.record('device.group', g.name, { action: 'remove' });
        this.emitLater({ method: 'devices.changed' });
        return {};
      },
      // Live search: someone or a vehicle shows up on a watched camera every
      // few seconds, as an ordinary AI event (events.new).
      'ai.live.start': (p: { channels: { deviceId: string; channel: number }[] }) => {
        const chans = p?.channels ?? [];
        if (!chans.length || chans.length > 64) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
        for (const c of chans) if (!this.devices.some((d) => d.id === c.deviceId && d.channels.some((x) => x.index === c.channel))) throw new RpcError(ErrorCode.NotFound, 'Not found');
        const watchId = `w${++this.liveSeq}`;
        let n = 0;
        const timer = setInterval(() => {
          const c = chans[n++ % chans.length];
          const e = this.startEvent(c.deviceId, c.channel, n % 3 ? 'person' : 'vehicle', n % 3 ? 'person' : 'car', 'ai');
          setTimeout(() => this.endEvent(e.id), 3000);
        }, 5000);
        this.liveWatches.set(watchId, timer);
        return { watchId, since: new Date().toISOString() };
      },
      'ai.live.list': () => ({ watchIds: [...this.liveWatches.keys()] }),
      'ai.live.stop': (p: { watchId: string }) => {
        const t = this.liveWatches.get(p?.watchId);
        if (!t) throw new RpcError(ErrorCode.NotFound, 'Not found');
        clearInterval(t);
        this.liveWatches.delete(p.watchId);
        return {};
      },
      hello: (p: { proto: number }) => {
        if (p?.proto !== PROTOCOL_VERSION) throw new RpcError(ErrorCode.Invalid, 'Unsupported protocol version.');
        return { proto: PROTOCOL_VERSION, coreVersion: '0.1.0-mock', role: this.hub.role };
      },
      'devices.list': () => ({ devices: structuredClone([...this.devices, ...this.hub.remoteDevices()]), groups: structuredClone(this.listedGroups()), order: structuredClone(this.order) }),
      'devices.order.set': (p: { unitId: string; keys: string[] }) => {
        this.order[p.unitId] = [...p.keys];
        this.emitLater({ method: 'devices.changed' });
        return {};
      },
      'devices.add': (p: AddDeviceParams) => {
        try {
          const device = structuredClone(this.add(p));
          this.failedAdd = null;
          return { device };
        } catch (e) {
          this.failedAdd = e instanceof RpcError && e.code !== ErrorCode.Invalid ? `${e.message} (${e.code})` : null;
          throw e;
        }
      },
      // The built-in camera is always there; "Busy" shows the error path.
      'webcams.list': () => ({
        supported: true,
        webcams: MOCK_WEBCAMS.map((w) => ({ ...w, deviceId: this.devices.find((d) => d.info.vendor === 'webcam' && d.info.serial === w.id)?.id })),
      }),
      'diag.report': (p: DiagReportParams) => {
        const id = p.reportId ?? (p.deviceId ? `dev-${this.device(p.deviceId).id}` : 'add');
        const d = id.startsWith('dev-') ? this.device(id.slice(4)) : undefined;
        if (!d && !this.failedAdd) throw new RpcError(ErrorCode.NotFound, 'There is no report. Try the action again, then copy the report.');
        const lines = ['VNVR camera report (demo data)', `Report: ${id}`, `Kind: ${d ? 'device in the list' : 'adding a device failed'}`];
        if (d) lines.push('', '[Device]', `Driver: ${d.info.vendor}`, `Model: ${d.info.model ?? 'unknown'}`, `Channels: ${d.channels.length}`);
        else lines.push('', '[Adding the device]', `Result: ${this.failedAdd}`);
        if (p.labelModel || p.symptom) lines.push('', '[From the technician]');
        if (p.labelModel) lines.push(`Model on the label: ${p.labelModel}`);
        if (p.symptom) lines.push(`What goes wrong: ${p.symptom}`);
        return { reportId: id, text: lines.join('\n') };
      },
      'stats.get': () => ({ ...this.statsChoice }),
      'stats.set': (p: { enabled: boolean }) => {
        this.statsChoice = { available: true, asked: true, enabled: p.enabled };
        return { ...this.statsChoice };
      },
      'diag.debug.get': () => ({ ...this.debugMode }),
      'diag.debug.set': (p: { on: boolean }) => {
        this.debugMode = p.on ? { on: true, until: new Date(Date.now() + 24 * 3600_000).toISOString() } : { on: false };
        return { ...this.debugMode };
      },
      'devices.exportQr': (p: { deviceId: string }) => ({ qr: 'M0 0h7v7h-7zM14 0h7v7h-7zM0 14h7v7h-7z', qrSize: 21, serial: '8K00000PAJC0000', name: this.devices.find((d) => d.id === p.deviceId)?.name ?? '' }),
      'devices.channels.set': (p: { deviceId: string; remove?: number[]; restore?: boolean }) => {
        const d = this.device(p.deviceId);
        const gone = d.info.removed ?? [];
        if (p.restore) {
          const back = gone.map((index) => ({ ...d.channels[0], index, name: `Channel ${index}` }));
          d.channels = [...d.channels, ...back].sort((a, b) => a.index - b.index);
          d.info = { ...d.info, removed: undefined };
        } else {
          d.channels = d.channels.filter((c) => !p.remove!.includes(c.index));
          d.info = { ...d.info, removed: [...gone, ...p.remove!] };
        }
        return { device: d };
      },
      'devices.events.get': (p: { deviceId: string }): DeviceEventsInfo => {
        const d = this.device(p?.deviceId);
        const on = d.channels.map((c) => c.index);
        const key = (n: number) => `${d.id}:${n}`;
        const clips = this.offsite.config;
        return {
          on: !d.eventsOff,
          recording: on
            .filter((n) => this.recCfg.enabled && this.recOn.has(key(n)) && usesEvents(this.recPref(key(n))))
            .map((channel) => ({ channel, ai: this.ai.runningChannels().some((c) => c.deviceId === d.id && c.channel === channel) })),
          alerts: on.filter((n) => { const r = partFor(this.alerts.rules, d.id, n, 'camera').part; return !!r?.enabled && r.kinds.length > 0; }),
          flows: this.flows.hearing(d.id),
          clips: clips.enabled && clips.groups.length ? on.filter((n) => !clips.cameras.length || clips.cameras.some((c) => c.deviceId === d.id && c.channel === n)) : [],
        };
      },
      'devices.events.set': (p: { deviceId: string; on: boolean }) => {
        const d = this.device(p?.deviceId);
        d.eventsOff = p.on ? undefined : true;
        if (!p.on) for (const e of this.events) if (e.deviceId === d.id && e.source !== 'ai') this.endEvent(e.id);
        this.installer.record('device.edit', d.id, { deviceEvents: p.on });
        this.emitLater({ method: 'devices.changed' });
        return { device: structuredClone(d) };
      },
      'devices.remove': (p: { deviceId: string }) => {
        if (p?.deviceId?.startsWith('r-')) {
          this.hub.removeDevice(p.deviceId);
          return {};
        }
        const gone = this.device(p?.deviceId);
        this.devices = this.devices.filter((d) => d.id !== p.deviceId);
        for (const g of this.groups) g.channels = g.channels?.filter((c) => c.deviceId !== p.deviceId);
        this.installer.record('device.remove', gone.id, { name: gone.name, host: gone.host });
        this.events = this.events.filter((e) => e.deviceId !== p.deviceId);
        this.security.forget(p.deviceId);
        this.alerts.forgetDevice(p.deviceId);
        this.rules.forgetDevice(p.deviceId);
        for (const [id, t] of this.tracks) if (t.deviceId === p.deviceId) this.closeTrack(id);
        this.emitLater({ method: 'devices.changed' });
        return {};
      },
      'devices.refresh': (p: { deviceId: string }) => ({ device: structuredClone(this.device(p?.deviceId)) }),
      'tools.scan': async (p: { timeoutMs?: number }) => {
        const t = p?.timeoutMs ?? 3000;
        if (t < 0 || t > 10000) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters.');
        if (this.opts.latencyMs) await sleep(Math.min(t, 1500));
        const added = new Map(this.devices.filter((d) => !d.remote && !d.link).map((d) => [d.host, d.id]));
        const moved = (h: string) => this.config.foundMoved.get(h) ?? h;
        return { hosts: seedHosts().map((h) => ({ ...h, ip: moved(h.ip), deviceId: added.get(moved(h.ip)), activated: this.activated.has(h.ip) ? true : h.activated })) };
      },
      'tools.connect': async (p: ToolsConnectParams): Promise<ToolsConnectResult> => {
        if (!p || !/^\d{1,3}(\.\d{1,3}){3}$/.test(p.host?.trim() ?? '')) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
        if (this.opts.latencyMs) await sleep(600);
        const host = p.host.trim();
        const dev = this.devices.find((d) => d.host === host && !d.remote && !d.link);
        const caps = { network: true, ports: true, name: true, channelTitle: true, time: true, encoding: true, password: true, reboot: true };
        if (dev) return { deviceId: dev.id, vendor: dev.info.vendor, info: dev.info, host: dev.host, port: dev.port, caps };
        if (host.startsWith('10.255.')) throw new RpcError(ErrorCode.Unreachable, 'Device not reachable');
        if (!p.password || p.password === 'wrong') throw new RpcError(ErrorCode.DeviceAuth, 'Wrong username or password');
        const seen = seedHosts().find((h) => h.ip === host);
        const vendor = p.vendor ?? seen?.vendor ?? 'onvif';
        const id = `tool-${++this.toolSeq}`;
        const info = { vendor, model: seen?.model ?? 'IPC', serial: seen?.serial, firmware: 'V5.7.3', channelCount: 1 };
        this.tools.set(id, { id, name: host, host, port: p.port ?? 80, info, channels: [] });
        return { id, vendor, info, host, port: p.port ?? 80, caps: { ...caps, channelTitle: false, encoding: false } };
      },
      'tools.activate': async (p: ToolsActivateParams): Promise<ToolsActivateResult> => {
        if (p?.vendor !== 'hikvision' && p?.vendor !== 'dahua') {
          throw new RpcError(ErrorCode.Unsupported, "Only Hikvision and Dahua devices can be activated here. Use the maker's tool for this one.");
        }
        const problem = passwordProblem(p.password ?? '', 'admin') || (p.vendor === 'hikvision' && p.password.length > 16 ? 'Hikvision devices take 8 to 16 characters.' : '');
        if (problem) throw new RpcError(ErrorCode.Invalid, problem);
        const h = seedHosts().find((x) => x.ip === p.host);
        if (!h || h.activated !== false || this.activated.has(p.host)) {
          throw new RpcError(ErrorCode.Invalid, 'This device is already activated. Log in with its password.');
        }
        if (this.opts.latencyMs) await sleep(800);
        this.activated.add(p.host);
        return { username: 'admin' };
      },
      'tools.close': (p: { id: string }) => {
        this.tools.delete(p?.id);
        return {};
      },
      'discovery.scan': async (p: { timeoutMs?: number }) => {
        const t = p?.timeoutMs ?? 3000;
        if (t < 0 || t > 10000) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters.');
        if (this.opts.latencyMs) await sleep(Math.min(t, 1500));
        const added = new Set(this.devices.map((d) => d.host));
        return { found: seedFound().map((f) => ({ ...f, host: this.config.foundMoved.get(f.host) ?? f.host })).filter((f) => !added.has(f.host)) };
      },
      'live.open': async (p: LiveOpenParams) => {
        const until = this.recovering.get(`${p?.deviceId}:${p?.channel}`) ?? 0;
        if (this.opts.latencyMs && until > Date.now()) await sleep(until - Date.now());
        return this.open(p);
      },
      'recordings.search': (p: RecordingsSearchParams) => {
        this.channel(p?.deviceId, p?.channel);
        const from = Date.parse(p.from);
        const to = Math.min(Date.parse(p.to), Date.now());
        if (!(to > from)) return { recordings: [] };
        // The Hub's computer recorded the working day, with a break at noon.
        if (p.source === 'computer') {
          const part = (a: number, b: number) => ({ start: new Date(from + a * 3600e3).toISOString(), end: new Date(Math.min(from + b * 3600e3, to)).toISOString(), event: false });
          return { recordings: [[6, 12], [13, 18]].filter(([a]) => from + a * 3600e3 < to).map(([a, b]) => part(a, b)) };
        }
        // Continuous recording with a gap at 03:00–04:00 and a few event clips.
        const recs: Recording[] = [];
        const gapStart = from + 3 * 3600e3;
        const gapEnd = from + 4 * 3600e3;
        if (gapStart > from) recs.push({ start: new Date(from).toISOString(), end: new Date(Math.min(gapStart, to)).toISOString(), event: false });
        if (to > gapEnd) recs.push({ start: new Date(gapEnd).toISOString(), end: new Date(to).toISOString(), event: false });
        for (const h of [8, 13.5, 19]) {
          const s = from + h * 3600e3;
          if (s + 300e3 < to) recs.push({ start: new Date(s).toISOString(), end: new Date(s + 300e3).toISOString(), event: true });
        }
        recs.sort((a, b) => a.start.localeCompare(b.start));
        return { recordings: recs };
      },
      'playback.open': async (p: PlaybackOpenParams) => {
        if (!p?.start || Number.isNaN(Date.parse(p.start))) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters.');
        return this.open({ deviceId: p.deviceId, channel: p.channel, stream: p.stream, compat: p.compat });
      },
      'clip.start': (p: { trackId: string; boxes?: unknown }) => {
        if (!this.tracks.has(p?.trackId)) throw new RpcError(ErrorCode.NotFound, 'Not found.');
        const clipId = `clip${++this.clipSeq}`;
        this.clips.set(clipId, Date.now());
        if (p.boxes) this.boxClips.set(clipId, 0);
        return { clipId, path: `/Users/demo/Movies/VNVR/demo-${clipId}.mp4` };
      },
      'clip.stop': (p: { clipId: string }) => {
        const at = this.clips.get(p?.clipId);
        if (at === undefined) throw new RpcError(ErrorCode.NotFound, 'Not found.');
        this.clips.delete(p.clipId);
        const boxes = this.boxClips.has(p.clipId);
        if (boxes) this.drawBoxes(p.clipId);
        return { boxes, path: `/Users/demo/Movies/VNVR/demo-${p.clipId}.mp4`, bytes: Math.max(1, Date.now() - at) * 250 };
      },
      'clip.boxes.cancel': (p: { clipId: string }) => {
        if (!this.boxClips.delete(p?.clipId)) throw new RpcError(ErrorCode.NotFound, 'Not found.');
        this.emit({ method: 'clip.boxes', params: { clipId: p.clipId, state: 'cancelled', progress: 0 } });
        return {};
      },
      'image.save': (p: { deviceId: string; channel: number; data: string }) => {
        this.channel(p?.deviceId, p?.channel);
        if (!p.data) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters.');
        return { path: `/Users/demo/Pictures/VNVR/demo-${Date.now()}.jpg` };
      },
      'events.list': (p: EventsListParams) => {
        const from = Date.parse(p?.from);
        const to = Date.parse(p?.to);
        const limit = p?.limit ?? 200;
        if (
          !(to > from) || to - from > 31 * 24 * 3600e3 || (p.channel && !p.deviceId) ||
          (p.kind && !EVENT_KINDS.includes(p.kind)) || (p.source !== undefined && p.source !== 'ai' && p.source !== 'device') || !(limit >= 0 && limit <= 1000)
        )
          throw new RpcError(ErrorCode.Invalid, 'Invalid parameters.');
        const list = this.events
          .filter((e) => {
            const at = Date.parse(e.start);
            return at >= from && at < to && (!p.deviceId || e.deviceId === p.deviceId) &&
              (!p.channel || e.channel === p.channel) && (!p.kind || e.kind === p.kind) && (!p.source || (e.source === 'ai') === (p.source === 'ai'));
          })
          .sort((a, b) => Date.parse(b.start) - Date.parse(a.start) || b.id - a.id)
          .slice(0, limit || 200);
        return { events: structuredClone(list) };
      },
      'live.close': (p: { trackId: string }) => {
        if (!this.tracks.has(p?.trackId)) throw new RpcError(ErrorCode.NotFound, 'Not found.');
        this.closeTrack(p.trackId);
        return {};
      },
      'outages.get': () => this.outages.get(),
      'outages.history': (p: { before?: number; limit?: number }) => this.outages.history(p),
      'outages.config.set': (p: OutageConfig) => this.outages.set(p),
      'notifications.list': (p: { limit?: number }) => {
        const items = [...this.notices].reverse().slice(0, p?.limit && p.limit > 0 ? p.limit : 100);
        return { items: structuredClone(items), unread: this.unreadNotices() };
      },
      'notifications.add': (p: { kind: string; level: NoticeItem['level']; params?: Record<string, string>; link?: string; key?: string }) => {
        if (!p?.kind) throw new RpcError(ErrorCode.Invalid, 'Invalid notification.');
        return { item: this.addNotice(p.kind, p.level ?? 'info', p.params ?? {}, p.link ?? '') };
      },
      'notifications.markRead': (p: { ids?: number[] }) => {
        const ids = p?.ids?.length ? new Set(p.ids) : undefined;
        for (const n of this.notices) if (!ids || ids.has(n.id)) n.read = true;
        return this.noticesChanged();
      },
      'notifications.clear': () => {
        this.notices = [];
        return this.noticesChanged();
      },
      'system.info': () => ({ coreVersion: '0.1.0-mock', go2rtcVersion: '1.9.9', clipBoxes: true }),
      ...this.storage.handlers,
      'recording.config.get': () => this.recConfig(),
      'recording.folder.check': (p: { dir: string }) => {
        if (!NET_DIR.test(p.dir) && !p.dir.startsWith('/')) throw new RpcError(ErrorCode.Invalid, 'This folder cannot be used for recordings. Choose another folder.');
        const network = NET_DIR.test(p.dir);
        return { dir: p.dir, network, ...(network ? { free: 5.2e12, total: 8e12, speed: 62e6 } : { free: 312e9, total: 1000e9, speed: 900e6 }) };
      },
      'recording.config.set': ({ login: _, ...p }: RecordingConfigPatch) => {
        if (p.dir !== undefined && !NET_DIR.test(p.dir) && !p.dir.startsWith('/')) throw new RpcError(ErrorCode.Invalid, 'This folder cannot be used for recordings. Choose another folder.');
        if (p.retentionDays !== undefined && (p.retentionDays < 0 || p.retentionDays > 3650)) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters.');
        this.recCfg = { ...this.recCfg, ...Object.fromEntries(Object.entries(p).filter(([, v]) => v !== undefined)) };
        return this.recConfig();
      },
      'recording.settings.get': (p: { deviceId: string; channel: number }) => {
        this.channel(p?.deviceId, p?.channel);
        return this.recSettings(`${p.deviceId}:${p.channel}`);
      },
      'recording.settings.set': (p: { deviceId: string; channel: number; enabled: boolean } & LocalRecordingPatch) => {
        this.channel(p?.deviceId, p?.channel);
        const k = `${p.deviceId}:${p.channel}`;
        const bad = () => new RpcError(ErrorCode.Invalid, 'Invalid parameters.');
        if (p.mode !== undefined && !['continuous', 'schedule', 'events'].includes(p.mode)) throw bad();
        if (p.schedule !== undefined && !(p.schedule === '' || /^[-ce]{168}$/.test(p.schedule))) throw bad();
        if (p.preSeconds !== undefined && !(Number.isInteger(p.preSeconds) && p.preSeconds >= 0 && p.preSeconds <= 30)) throw bad();
        if (p.postSeconds !== undefined && !(Number.isInteger(p.postSeconds) && p.postSeconds >= 0 && p.postSeconds <= 120)) throw bad();
        if (p.eventKinds !== undefined && !p.eventKinds.every((x) => EVENT_KINDS.includes(x))) throw bad();
        const cur = this.recPref(k);
        this.recPrefs.set(k, {
          mode: p.mode ?? cur.mode,
          schedule: p.schedule === undefined ? cur.schedule : p.schedule || 'c'.repeat(168),
          eventKinds: p.eventKinds ?? cur.eventKinds,
          preSeconds: p.preSeconds ?? cur.preSeconds,
          postSeconds: p.postSeconds ?? cur.postSeconds,
        });
        if (p.enabled) this.recOn.set(k, p.stream ?? this.recOn.get(k) ?? 'main');
        else this.recOn.delete(k);
        return this.recSettings(k);
      },
      'recording.list': (p: { deviceId: string; channel: number; from: string; to: string }) => {
        this.channel(p?.deviceId, p?.channel);
        const k = `${p.deviceId}:${p.channel}`;
        if (!this.recOn.has(k)) return { files: [] };
        // Ten-minute files over the last three hours; in an events mode, a
        // half-minute file around an event every quarter hour instead.
        const files: LocalRecording[] = [];
        const end = Date.now();
        const from = Math.max(Date.parse(p.from), end - 3 * 3600e3);
        const events = this.recPref(k).mode !== 'continuous';
        for (let s = from - (from % 600e3); s < Math.min(end, Date.parse(p.to)); s += 600e3) {
          const id = files.length + 1 + p.channel * 1000;
          const stream = this.recOn.get(k)!;
          if (events) {
            if ((s / 600e3) % 3 !== 0) continue;
            const at = s + 240e3;
            if (at + 30e3 <= end) files.push({ id, start: new Date(at).toISOString(), end: new Date(at + 30e3).toISOString(), size: 4e6, stream, trigger: 'event' });
            continue;
          }
          files.push({ id, start: new Date(s).toISOString(), end: new Date(Math.min(s + 600e3, end)).toISOString(), size: 75e6, stream, trigger: 'continuous' });
        }
        return { files };
      },
      'recording.open': (p: { id: number }) => {
        if (!(Number.isInteger(p?.id) && p.id > 0)) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters.');
        return { url: this.opts.videoUrl || 'about:blank', mime: 'video/mp4' };
      },
      'events.snapshot': (p: { id: number }) => {
        if (!(Number.isInteger(p?.id) && p.id > 0)) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters.');
        const e = this.events.find((x) => x.id === p.id);
        if (!e?.snapshot) throw new RpcError(ErrorCode.NotFound, 'No picture for this event.');
        return { mime: 'image/svg+xml', data: btoa(eventPictureSvg(e)) };
      },
      'snapshot.get': (p: { deviceId: string; channel: number }) => {
        this.channel(p?.deviceId, p?.channel);
        // A 1×1 dark PNG: enough for the interface to show and save something.
        return { mime: 'image/png', data: 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=' };
      },
      'ptz.move': (p: PtzMoveParams) => {
        this.ptzChannel(p);
        const ok = (v: unknown) => typeof v === 'number' && v >= -1 && v <= 1;
        if (!ok(p.pan) || !ok(p.tilt) || !ok(p.zoom)) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters.');
        this.ptzLog.push({ method: 'ptz.move', ...p });
        return {};
      },
      'ptz.stop': (p: PtzChannelParams) => {
        this.ptzChannel(p);
        this.ptzLog.push({ method: 'ptz.stop', ...p });
        return {};
      },
      'talk.open': (p: { deviceId: string; channel: number }) => {
        this.channel(p?.deviceId, p?.channel);
        return { talkId: 't-mock', sampleRate: 8000 };
      },
      'talk.data': () => ({}),
      'talk.close': () => ({}),
      'ptz.preset.goto': (p: PtzPresetParams) => {
        this.ptzChannel(p);
        if (!Number.isInteger(p.preset) || p.preset < 1) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters.');
        this.ptzLog.push({ method: 'ptz.preset.goto', ...p });
        return {};
      },
      'settings.get': (p: { key: string }) => {
        if (!p?.key) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters.');
        return { value: this.settings.get(p.key) ?? '' };
      },
      'settings.set': (p: { key: string; value: string }) => {
        if (!p?.key || typeof p.value !== 'string') throw new RpcError(ErrorCode.Invalid, 'Invalid parameters.');
        this.settings.set(p.key, p.value);
        this.saveSettings();
        return {};
      },
    };
  }

  async call(method: string, params: unknown): Promise<unknown> {
    if (this.opts.latencyMs) await sleep(this.opts.latencyMs);
    const h = this.handlers[method];
    if (!h) throw new RpcError(-32601, 'Method not found.');
    const deviceId = (params as { deviceId?: unknown } | null)?.deviceId;
    if (typeof deviceId === 'string' && deviceId.startsWith('r-')) {
      if (!REMOTE_METHODS.has(method)) throw new RpcError(ErrorCode.Unsupported, 'Not supported by this device');
      if (this.hub.remote?.state !== 'online') throw new RpcError(ErrorCode.Unreachable, 'The Hub is not connected');
    }
    const r = await h(params);
    this.installer.after(method, params, r);
    return this.withoutCleared(method, r);
  }

  subscribe(fn: (n: Notification) => void): () => void {
    this.listeners.add(fn);
    return () => {
      this.listeners.delete(fn);
    };
  }

  dispose(): void {
    this.scan.dispose();
    this.lab.dispose();
    this.liveWatches.forEach((t) => clearInterval(t));
    this.liveWatches.clear();
    this.timers.forEach((t) => clearTimeout(t));
    this.timers.clear();
    clearInterval(this.flakyTimer);
    clearInterval(this.eventTimer);
    clearInterval(this.zoneTimer);
    clearInterval(this.gateTimer);
    clearInterval(this.plateTimer);
    this.eventEnds.forEach((t) => clearTimeout(t));
    this.eventEnds.clear();
    this.listeners.clear();
  }

  /** Adds a notification and pushes it. Exposed for tests and the demo. */
  addNotice(kind: string, level: NoticeItem['level'], params: Record<string, string> = {}, link = ''): NoticeItem {
    const item: NoticeItem = { id: ++this.noticeSeq, kind, level, params, link: link || undefined, at: new Date().toISOString(), read: false };
    this.notices.push(item);
    this.emitLater({ method: 'notification', params: { item: structuredClone(item), unread: this.unreadNotices() } });
    return structuredClone(item);
  }

  private unreadNotices(): number {
    return this.notices.filter((n) => !n.read).length;
  }

  private noticesChanged(): { unread: number } {
    const unread = this.unreadNotices();
    this.emitLater({ method: 'notifications.changed', params: { unread } });
    return { unread };
  }

  private seedNotices(now: number): void {
    const at = (min: number) => new Date(now - min * 60_000).toISOString();
    this.notices = [
      { id: 1, kind: 'update.installed', level: 'ok', params: { version: '0.1.0' }, link: 'settings/about', at: at(60 * 26), read: true },
      { id: 2, kind: 'relay.disconnected', level: 'warn', params: { error: 'connection timed out' }, link: 'hub', at: at(90), read: false },
      { id: 3, kind: 'update.available', level: 'info', params: { version: '0.2.0' }, link: 'settings/about', at: at(12), read: false },
    ];
    this.noticeSeq = 3;
  }

  /** Demo: by device id, the media server's words when it cannot get the video. */
  readonly videoErrors = new Map<string, string>();
  private refusedLogin = new Set<string>();

  /** Makes the device refuse its stored login on a checked live.open (as when
   *  the password was changed on the camera). Exposed for tests and the demo. */
  refuseLogin(deviceId: string, refused = true): void {
    if (refused) this.refusedLogin.add(deviceId);
    else this.refusedLogin.delete(deviceId);
  }

  /** Sends a stream.state notice. Exposed for tests and the demo. */
  setTrackState(trackId: string, state: StreamState, reason?: string): void {
    const t = this.tracks.get(trackId);
    if (!t) return;
    t.state = state;
    if (state === 'reconnecting') this.recovering.set(`${t.deviceId}:${t.channel}`, Date.now() + 2500);
    if (state === 'closed') this.tracks.delete(trackId);
    this.emit({ method: 'stream.state', params: { trackId, state, ...(reason ? { reason } : {}) } });
  }

  /**
   * Starts an event now and sends events.new, like a device alarm reaching the
   * core. Exposed for tests and the demo; end it with endEvent.
   */
  startEvent(deviceId: string, channel: number, kind: EventKind, raw = 'MockMotion', source?: 'ai', zones?: string[]): DeviceEvent {
    const e: DeviceEvent = { id: ++this.eventSeq, deviceId, channel, kind, start: new Date().toISOString(), raw, ...(source ? { source } : {}) };
    this.events.push(e);
    this.emit({ method: 'events.new', params: { event: structuredClone(e) } });
    this.alerts.observe({ ...e, zones });
    // Like the core: a picture follows shortly, and the event is sent again.
    if (source || !['videoloss', 'motion', 'other'].includes(kind))
      setTimeout(() => {
        if (!source && this.devices.find((d) => d.id === deviceId)?.eventsOff) return;
        e.snapshot = true;
        this.emit({ method: 'events.new', params: { event: structuredClone(e) } });
      }, 600);
    return e;
  }

  endEvent(id: number): void {
    const e = this.events.find((x) => x.id === id);
    if (!e || e.end) return;
    e.end = new Date().toISOString();
    this.emit({ method: 'events.new', params: { event: structuredClone(e) } });
  }

  /**
   * A detection by VNVR's AI of class cls whose box touches the ground at
   * `at` (normalised): it goes through the channel's filter like in vnvr-ai,
   * and becomes an AI event (ended a few seconds later) unless it is dropped.
   * Exposed for tests and the demo (__vnvrMock.detect).
   */
  detect(deviceId: string, channel: number, cls: string, at: ZonePoint): DeviceEvent | null {
    const f = this.ai.filter(deviceId, channel, cls, at);
    const kind: EventKind = cls === 'person' ? 'person' : (STANDARD_CLASSES as readonly string[]).includes(cls) ? 'vehicle' : 'other';
    if ('dropped' in f) {
      if (f.dropped === 'zone') this.alerts.droppedOutside(deviceId, channel, kind);
      return null;
    }
    const e = this.startEvent(deviceId, channel, kind, cls, 'ai', f.zones);
    const t = setTimeout(() => {
      this.eventEnds.delete(t);
      this.endEvent(e.id);
    }, 3000);
    this.eventEnds.add(t);
    return e;
  }

  /**
   * Demo: on channels where AI runs and zones are drawn, a person shows up
   * every few seconds, in turn inside the first zone and outside every zone.
   */
  private zoneDemo(): void {
    const on = this.ai.runningChannels().filter((c) => this.ai.config(c.deviceId, c.channel).zones.length);
    const inside = this.zoneDemoInside;
    this.zoneDemoInside = !inside;
    for (const c of on) {
      const zones = this.ai.config(c.deviceId, c.channel).zones;
      const at = inside ? centroid(zones[0].points) : outsidePoint(zones);
      if (at) this.detect(c.deviceId, c.channel, 'person', at);
    }
  }

  // ---- internals ----

  private randomEvent(): void {
    const chans = this.devices.filter((d) => !d.eventsOff).flatMap((d) => d.channels.filter((c) => c.online).map((c) => [d.id, c.index] as const));
    const ai = this.ai.runningChannels();
    if (!chans.length && !ai.length) return;
    let e: DeviceEvent;
    if (ai.length && (!chans.length || Math.random() < 0.5)) {
      // VNVR's own detection on a channel where it runs.
      const c = ai[Math.floor(Math.random() * ai.length)];
      const det = this.ai.randomDetection(Math.random());
      const got = this.detect(c.deviceId, c.channel, det.raw, { x: 0.15 + Math.random() * 0.7, y: 0.45 + Math.random() * 0.5 });
      if (!got) return;
      e = got;
    } else {
      const [deviceId, channel] = chans[Math.floor(Math.random() * chans.length)];
      const kind: EventKind = Math.random() < 0.75 ? 'motion' : 'line';
      e = this.startEvent(deviceId, channel, kind, kind === 'motion' ? 'VideoMotion' : 'CrossLineDetection');
    }
    const t = setTimeout(() => {
      this.eventEnds.delete(t);
      this.endEvent(e.id);
    }, 2000 + Math.random() * 6000);
    this.eventEnds.add(t);
  }


  private device(id: string): Device {
    const d = this.devices.find((x) => x.id === id) ?? this.hub.remoteDevices().find((x) => x.id === id);
    if (!d) throw new RpcError(ErrorCode.NotFound, 'Not found.');
    return d;
  }

  private channel(deviceId: string, index: number): Channel {
    const c = this.device(deviceId).channels.find((x) => x.index === index);
    if (!c) throw new RpcError(ErrorCode.NotFound, 'Not found.');
    return c;
  }

  /**
   * PTZ needs `hasPtz`. Like a v0.1 core whose driver has no PTZ yet, the mock
   * answers 1104 for Hikvision devices, so the "unavailable" state can be seen.
   */
  private ptzChannel(p: PtzChannelParams): Channel {
    const ch = this.channel(p?.deviceId, p?.channel);
    if (!ch.hasPtz || this.device(p.deviceId).info.vendor === 'hikvision')
      throw new RpcError(ErrorCode.Unsupported, 'PTZ is not supported on this device.');
    return ch;
  }

  /** Channels that can be in groups on their own: those of this computer's recorders. */
  private recorderKeys(): Set<string> {
    return new Set(this.devices.filter((d) => d.channels.length > 1).flatMap((d) => d.channels.map((c) => `${d.id}:${c.index}`)));
  }

  private groupChannels(want: GroupChannel[]): GroupChannel[] {
    const have = this.recorderKeys();
    if (want.some((c) => !have.has(`${c.deviceId}:${c.channel}`))) throw new RpcError(ErrorCode.NotFound, 'Camera not found');
    return want.filter((c, i) => want.findIndex((x) => x.deviceId === c.deviceId && x.channel === c.channel) === i);
  }

  private listedGroups(): DeviceGroup[] {
    const have = this.recorderKeys();
    return this.groups.map(({ channels, ...g }) => {
      const shown = (channels ?? []).filter((c) => have.has(`${c.deviceId}:${c.channel}`));
      return shown.length ? { ...g, channels: shown } : g;
    });
  }

  private add(p: AddDeviceParams): Device {
    if (p?.groupId && !this.groups.some((g) => g.id === p.groupId)) throw new RpcError(ErrorCode.NotFound, 'Group not found');
    const d = p?.vendor === 'webcam' ? this.addWebcam(p) : p?.link === 'dahua-p2p' ? this.addCloud(p) : this.addDirect(p);
    if (p.groupId) {
      if (d.channels.length !== 1) {
        this.devices = this.devices.filter((x) => x !== d);
        throw new RpcError(ErrorCode.Invalid, 'Only a single camera can join a group, not a recorder');
      }
      d.groupId = p.groupId;
    }
    return d;
  }

  /**
   * devices.update: name, address (host and port, stream address or serial),
   * login and camera group. Scripted like add: password "wrong" is refused,
   * a host in 10.255.x does not answer.
   */
  private update(p: DeviceUpdate): Device {
    const d = this.devices.find((x) => x.id === p?.deviceId);
    if (!d) throw new RpcError(ErrorCode.NotFound, 'Device not found');
    const next: Device = structuredClone(d);
    if (p.name !== undefined) {
      const n = p.name.trim();
      if (!n || n.length > 100) throw new RpcError(ErrorCode.Invalid, 'Invalid name');
      next.name = n;
    }
    if (p.password === 'wrong') throw new RpcError(ErrorCode.DeviceAuth, 'Wrong user name or password.');
    if (d.link) {
      if (p.host !== undefined || p.port !== undefined || p.rtspUrl !== undefined) throw new RpcError(ErrorCode.Invalid, 'This device is reached by its serial number');
      if (p.serial !== undefined) {
        const serial = p.serial.replace(/\s+/g, '').toUpperCase();
        if (!/^[A-Z0-9]{8,32}$/.test(serial)) throw new RpcError(ErrorCode.Invalid, 'Invalid serial number');
        if (serial.startsWith('OFFL')) throw new RpcError(ErrorCode.Unreachable, 'Could not connect to the device through P2P. Try again, or from another network.');
        next.cloudSerial = serial;
      }
    } else if (d.info.vendor === 'rtsp') {
      if (p.host !== undefined || p.port !== undefined || p.serial !== undefined) throw new RpcError(ErrorCode.Invalid, 'An RTSP camera is reached by its stream address');
      if (p.rtspUrl !== undefined) {
        let u: URL;
        try {
          u = new URL(p.rtspUrl.trim());
        } catch {
          throw new RpcError(ErrorCode.Invalid, 'Invalid RTSP URL');
        }
        if (u.protocol !== 'rtsp:' && u.protocol !== 'rtsps:') throw new RpcError(ErrorCode.Invalid, 'Invalid RTSP URL');
        u.username = '';
        u.password = '';
        next.rtspUrl = u.toString();
        next.host = u.hostname;
        next.port = Number(u.port) || 554;
      }
    } else {
      if (p.rtspUrl !== undefined || p.serial !== undefined) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
      if (p.host !== undefined) {
        const h = p.host.trim();
        if (!h || /[/@ ]/.test(h)) throw new RpcError(ErrorCode.Invalid, 'Invalid host');
        next.host = h;
      }
      if (p.port !== undefined) {
        if (!Number.isInteger(p.port) || p.port < 0 || p.port > 65535) throw new RpcError(ErrorCode.Invalid, 'Invalid port');
        next.port = p.port || 80;
      }
    }
    const moved = next.host !== d.host || next.port !== d.port || next.rtspUrl !== d.rtspUrl || next.cloudSerial !== d.cloudSerial;
    if (moved) {
      if (next.host.startsWith('10.255.')) throw new RpcError(ErrorCode.Unreachable, 'Cannot connect to the device.');
      const dup = this.devices.some(
        (e) => e.id !== d.id && (next.link ? e.cloudSerial === next.cloudSerial : next.rtspUrl ? e.rtspUrl === next.rtspUrl : !e.rtspUrl && e.host === next.host && e.port === next.port),
      );
      if (dup) throw new RpcError(ErrorCode.Invalid, 'Device already added');
    }
    if (p.groupId !== undefined && p.groupId !== (d.groupId ?? '')) {
      if (p.groupId) {
        if (!this.groups.some((g) => g.id === p.groupId)) throw new RpcError(ErrorCode.NotFound, 'Group not found');
        if (d.channels.length !== 1) throw new RpcError(ErrorCode.Invalid, 'Only a single camera can join a group, not a recorder');
        next.groupId = p.groupId;
      } else delete next.groupId;
    }
    if (p.videoKey) {
      if (next.info.videoLock && p.videoKey !== MOCK_VIDEO_KEY) throw new RpcError(ErrorCode.VideoKey, 'The stream encryption password is wrong.');
      if (next.info.videoLock) next.info.videoLock = 'open';
      this.installer.record('device.videokey', d.id, { name: next.name });
    }
    if (next.channels.length === 1) next.channels[0].name = next.name;
    if (next.name !== d.name || moved || next.groupId !== d.groupId) this.installer.record('device.edit', d.id, { name: next.name });
    if (p.password !== undefined || p.username !== undefined) this.installer.record('device.credentials', d.id, { name: next.name, username: p.username });
    Object.assign(d, next);
    if (!next.groupId) delete d.groupId;
    if (moved || p.password !== undefined) for (const [id, t] of this.tracks) if (t.deviceId === d.id) this.closeTrack(id);
    this.emitLater({ method: 'devices.changed' });
    return d;
  }

  private addWebcam(p: AddDeviceParams): Device {
    const cam = MOCK_WEBCAMS.find((w) => w.id === p.serial);
    if (!cam) throw new RpcError(ErrorCode.Unreachable, 'This camera is not connected to this computer.');
    if (this.devices.some((d) => d.info.serial === cam.id)) throw new RpcError(ErrorCode.Invalid, 'Device already added');
    if (cam.id === 'cam-busy') throw new RpcError(ErrorCode.Unreachable, 'Another app is using this camera. Close it, then try again.');
    const device: Device = {
      id: `d${Date.now().toString(36)}${(this.seq++).toString(36)}`,
      name: p.name || cam.name,
      host: '',
      port: 0,
      info: { vendor: 'webcam', model: cam.name, serial: cam.id, channelCount: 1 },
      capabilities: [],
      channels: [{ index: 1, name: p.name || cam.name, online: true, main: { codec: 'h264', width: 1280, height: 720 }, sub: { codec: 'h264', width: 1280, height: 720 }, hasPtz: false, hasAudio: false }],
    };
    this.devices.push(device);
    this.emitLater({ method: 'devices.changed' });
    return device;
  }

  private addDirect(p: AddDeviceParams): Device {
    if (!p?.host || !p.username || p.password === undefined) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters.');
    if (this.devices.some((d) => d.host === p.host && d.port === (p.port ?? 80)))
      throw new RpcError(ErrorCode.Invalid, 'This device is already added.');
    // Scripted failures, so every error path of the dialog can be tried.
    if (p.password === 'wrong') throw new RpcError(ErrorCode.DeviceAuth, 'Wrong user name or password.');
    if (p.password === 'locked') throw new RpcError(ErrorCode.DeviceLocked, 'The device has locked this account.');
    if (p.host.startsWith('10.255.')) throw new RpcError(ErrorCode.Unreachable, 'Cannot connect to the device.');
    if (p.vendor === 'rtsp' && !p.rtspUrl) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters.');
    // Password "encrypted": the device encrypts its video with MOCK_VIDEO_KEY.
    const sealed = p.password === 'encrypted';
    if (sealed && p.videoKey && p.videoKey !== MOCK_VIDEO_KEY) throw new RpcError(ErrorCode.VideoKey, 'The stream encryption password is wrong.');
    if (sealed && !p.videoKey && p.askVideoKey) throw new RpcError(ErrorCode.VideoKey, 'This device encrypts its video. Enter the stream encryption password.');

    const vendor: Vendor = p.vendor ?? 'onvif';
    const found = seedFound().find((f) => f.host === p.host);
    const count = vendor === 'rtsp' ? 1 : found?.model?.includes('NVR') ? 8 : 1;
    const id = `d${Date.now().toString(36)}${(this.seq++).toString(36)}`;
    const device: Device = {
      id,
      name: p.name || found?.model || p.host,
      host: p.host,
      port: p.port ?? 80,
      info: { vendor, model: found?.model, channelCount: count, ...(sealed ? { videoLock: p.videoKey ? ('open' as const) : ('needed' as const) } : {}) },
      // As the core: an RTSP link is live only.
      ...(vendor === 'rtsp' ? { capabilities: [] } : {}),
      channels: Array.from({ length: count }, (_, i) => makeChannel(i + 1, count === 1 ? p.name || 'Camera' : `Camera ${i + 1}`)),
      ...(vendor === 'rtsp' && p.rtspUrl ? { rtspUrl: p.rtspUrl.replace(/\/\/[^@/]*@/, '//') } : {}),
    };
    this.devices.push(device);
    this.emitLater({ method: 'devices.changed' });
    return device;
  }

  // Dahua P2P by serial. Scripted failures: serial starting with ZZZZ is not
  // known to the cloud, OFFL cannot be reached, password "wrong" is refused.
  private addCloud(p: AddDeviceParams): Device {
    const serial = (p.serial ?? '').toUpperCase();
    if (!/^[A-Z0-9]{8,32}$/.test(serial) || !p.username) throw new RpcError(ErrorCode.Invalid, 'Invalid serial number');
    if (this.devices.some((d) => d.cloudSerial === serial)) throw new RpcError(ErrorCode.Invalid, 'Device already added');
    if (serial.startsWith('ZZZZ'))
      throw new RpcError(ErrorCode.Unreachable, 'The vendor cloud does not know this serial number, or the device is offline. Check the serial number and that P2P is on in the device.');
    if (serial.startsWith('OFFL')) throw new RpcError(ErrorCode.Unreachable, 'Could not connect to the device through P2P. Try again, or from another network.');
    if (p.password === 'wrong') throw new RpcError(ErrorCode.DeviceAuth, 'Wrong user name or password.');
    const count = 8;
    const device: Device = {
      id: `d${Date.now().toString(36)}${(this.seq++).toString(36)}`,
      name: p.name || 'DHI-NVR2108HS',
      host: '',
      port: 0,
      link: 'dahua-p2p',
      cloudSerial: serial,
      info: { vendor: 'dahua', model: 'DHI-NVR2108HS', channelCount: count },
      channels: Array.from({ length: count }, (_, i) => makeChannel(i + 1, `Camera ${i + 1}`)),
    };
    this.devices.push(device);
    this.emitLater({ method: 'devices.changed' });
    return device;
  }

  private open(p: LiveOpenParams): LiveTicket {
    const ch = this.channel(p?.deviceId, p?.channel);
    if (p.stream !== 'main' && p.stream !== 'sub') throw new RpcError(ErrorCode.Invalid, 'Invalid parameters.');
    if (!ch.online) throw new RpcError(ErrorCode.Unreachable, 'Cannot connect to the device.');
    const lock = this.device(p.deviceId).info.videoLock;
    if (lock === 'needed') throw new RpcError(ErrorCode.VideoKey, 'This device encrypts its video. Enter the stream encryption password.');
    if (p.check && this.refusedLogin.has(p.deviceId)) throw new RpcError(ErrorCode.DeviceAuth, 'Wrong user name or password.');
    const trackId = `t${++this.seq}`;
    this.tracks.set(trackId, { deviceId: p.deviceId, channel: p.channel, state: 'playing' });
    const broken = this.videoErrors.get(p.deviceId);
    const url = broken ? `mock:error:${encodeURIComponent(broken)}` : `mock:${this.opts.videoUrl}`;
    if (!broken) this.emitLater({ method: 'stream.state', params: { trackId, state: 'playing' } });
    this.hub.tracksChanged();
    return {
      trackId,
      // A remote camera is served by the local gateway over MSE only.
      webrtcUrl: p.deviceId.startsWith('r-') ? '' : url,
      mseUrl: p.compat ? 'mock:compat' : url,
      ...(p.compat ? { compat: true } : {}),
      token: `mock-${trackId}`,
      expiresAt: new Date(Date.now() + 60_000).toISOString(),
      codec: ch[p.stream].codec ?? '',
      // Over the Hub's limit through the relay, a remote Hub sends standard quality.
      ...(p.deviceId.startsWith('r-') && p.stream === 'main' && this.hub.remote?.path === 'relay' ? { quality: 'standard' as const } : {}),
    };
  }

  private closeTrack(trackId: string): void {
    this.tracks.delete(trackId);
    this.hub.tracksChanged();
  }

  private dropOneTrack(): void {
    const ids = [...this.tracks.entries()].filter(([, t]) => t.state === 'playing').map(([id]) => id);
    if (!ids.length) return;
    this.setTrackState(ids[Math.floor(Math.random() * ids.length)], 'reconnecting', 'Connection to the device was lost.');
  }

  /** storage.pictures.clear: these records have no picture any more. */
  private dropPictures(kind: PictureKind, before: number): void {
    if (kind === 'events') for (const e of this.events) if (Date.parse(e.start) < before) delete e.snapshot;
    if (kind === 'violations') for (const v of this.rules.violations) if (v.status !== 'confirmed' && Date.parse(v.at) < before) v.pictures = 0;
    if (kind === 'scan') for (const a of this.scan.found) if (Date.parse(a.start) < before) a.picture = false;
    if (kind === 'people') for (const s of this.people.seen) if (s.status !== 'review' && Date.parse(s.at) < before) delete s.picture;
  }

  /** Objects, plates and visits are made up on each call, so their cleared pictures are left out of the answer. */
  private withoutCleared(method: string, r: any): unknown {
    const gone = this.storage.goneBefore;
    const old = (at: string | undefined, kind: 'objects' | 'plates') => !!at && Date.parse(at) < (gone[kind] ?? 0);
    if (method === 'ai.objects.list' && gone.objects) for (const o of r.objects) if (old(o.first, 'objects')) delete o.thumb;
    if (method === 'ai.plates.search' && gone.plates)
      for (const h of [...r.results, ...(r.unread ?? [])]) if (old(h.first, 'plates')) { delete h.plateJpeg; delete h.vehicleJpeg; }
    if (method === 'ai.visits.list' && gone.plates)
      for (const v of r.visits) {
        if (old(v.inAt, 'plates')) { delete v.inPlateJpeg; delete v.inVehicleJpeg; }
        if (old(v.outAt, 'plates')) { delete v.outPlateJpeg; delete v.outVehicleJpeg; }
      }
    return r;
  }

  private recConfig(): RecordingConfig {
    // A folder with "offline" in its name plays a NAS that is not connected.
    const network = NET_DIR.test(this.recCfg.dir);
    const offline = network && /offline/i.test(this.recCfg.dir);
    const disk = network && !offline ? { free: 5.2e12, total: 8e12, network } : { free: 312e9, total: 1000e9 };
    return { ...this.recCfg, defaultDir: REC_DIR, ...(offline && { offline, fallback: REC_DIR }), ...disk, used: 86e9, channels: this.recOn.size, keepAwake: this.recCfg.enabled && this.recOn.size > 0, background: 'login' };
  }

  private recPref(k: string): Omit<LocalRecordingSettings, 'enabled' | 'stream' | 'state'> {
    return structuredClone(
      this.recPrefs.get(k) ?? { mode: 'continuous', schedule: 'c'.repeat(168), eventKinds: ['person', 'vehicle', 'motion', 'line', 'intrusion'], preSeconds: 5, postSeconds: 10 },
    );
  }

  private recSettings(k: string): LocalRecordingSettings {
    const s = this.recOn.get(k);
    const pref = this.recPref(k);
    if (!s) return { enabled: false, stream: 'main', state: 'off', ...pref };
    if (!this.recCfg.enabled) return { enabled: true, stream: s, state: 'off', ...pref };
    // The window this hour, as the core decides it.
    const now = new Date();
    const cell = pref.mode === 'events' ? 'e' : pref.mode === 'schedule' ? pref.schedule[((now.getDay() + 6) % 7) * 24 + now.getHours()] : 'c';
    if (cell === '-') return { enabled: true, stream: s, state: 'idle', ...pref };
    if (cell === 'e') return { enabled: true, stream: s, state: 'waiting', ...pref };
    return { enabled: true, stream: s, state: 'recording', bitrate: s === 'main' ? 2_100_000 : 420_000, ...pref };
  }

  private emit(n: Notification): void {
    this.listeners.forEach((l) => l(n));
  }

  private emitLater(n: Notification): void {
    queueMicrotask(() => this.emit(n));
  }

  private loadSettings(): void {
    try {
      const raw = globalThis.localStorage?.getItem(STORAGE_KEY);
      if (raw) for (const [k, v] of Object.entries(JSON.parse(raw) as Record<string, string>)) this.settings.set(k, v);
    } catch {
      // Ignore a broken store.
    }
  }

  private saveSettings(): void {
    if (!this.opts.persist) return;
    try {
      globalThis.localStorage?.setItem(STORAGE_KEY, JSON.stringify(Object.fromEntries(this.settings)));
    } catch {
      // Storage full or disabled: settings stay in memory.
    }
  }
}

/** What a client may ask the Hub about its cameras (route.go in the core). */
const REMOTE_METHODS = new Set(['devices.update', 'devices.remove', 'live.open', 'playback.open', 'snapshot.get', 'recordings.search', 'ptz.move', 'ptz.stop', 'ptz.preset.goto', 'events.list', 'image.save']);

function groupName(raw: unknown): string {
  const n = String(raw ?? '').trim();
  if (!n || n.length > 100) throw new RpcError(ErrorCode.Invalid, 'Invalid name');
  return n;
}

function sleep(ms: number): Promise<void> {
  return new Promise((r) => setTimeout(r, ms));
}

export type { Found };

/** A stand-in event picture: a dark scene with a figure, labelled with the kind. */
function eventPictureSvg(e: DeviceEvent): string {
  const hue = (e.channel * 47 + e.id * 13) % 360;
  const x = 20 + ((e.id * 37) % 60);
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 160 90"><defs><linearGradient id="g" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="hsl(${hue} 25% 30%)"/><stop offset="1" stop-color="hsl(${hue} 20% 12%)"/></linearGradient></defs><rect width="160" height="90" fill="url(#g)"/><rect x="0" y="62" width="160" height="28" fill="rgb(0 0 0 / .25)"/><g fill="rgb(255 255 255 / .75)"><circle cx="${x + 6}" cy="38" r="5"/><rect x="${x}" y="44" width="12" height="22" rx="4"/></g><rect x="${x - 6}" y="30" width="24" height="40" fill="none" stroke="#f5a524" stroke-width="1.5"/><text x="6" y="12" font-family="monospace" font-size="8" fill="rgb(255 255 255 / .8)">CH${e.channel} ${e.source === 'ai' && e.raw ? e.raw : e.kind}</text></svg>`;
}

const ZONE_DEMO_MS = 6000;

/** A point on a coarse grid outside every zone (lowest row first: feet are low), or null. */
function outsidePoint(zones: readonly Zone[]): ZonePoint | null {
  for (let y = 0.95; y > 0.3; y -= 0.1)
    for (let x = 0.05; x < 1; x += 0.1) {
      const p = { x: Math.round(x * 100) / 100, y: Math.round(y * 100) / 100 };
      if (!areasOf(zones).some((z) => contains(z.points, p))) return p;
    }
  return null;
}

