// Mock of VNVR's own detection: per-channel switches, the one-time download of
// the built-in AI files, detectors (built-in, model packs, HTTP plugins) and
// ai.status (docs/reference/ai-detectors.md).
//
// Demo rules: a pack folder ending in /bad has no valid description, a folder
// ending in /missing does not exist, a plugin at 192.168.1.66 does not answer
// (errors are English t() keys with placeholders in data, as the core sends them)
// and public hosts are refused. __vnvrMock.ai.fail('…') makes the detector fail.

import { RpcError } from '../client.ts';
import {
  ErrorCode,
  type AIChannelState,
  type AIFeature,
  type AIChannelSwitch,
  type AIDetector,
  type AIDownload,
  type AIHttpParams,
  type AIChannelConfig,
  type AIRule,
  type Zone,
  type AISettings,
  type AISettingsPatch,
  type ZonePoint,
  type AIState,
  type AIStatus,
  type AITestResult,
  type Device,
  type DeviceEvent,
  type EventKind,
  type Notification,
} from '../types.ts';
import { STANDARD_CLASSES, channelKey, humanizeClass, isLanUrl, validClassName } from '../../lib/ai.ts';
import { allowsClass, configProblems, MAX_ZONE_NAME, zonesAt } from '../../lib/zones.ts';
import { pruneRules, SCHEDULES } from '../../lib/ai-rules.ts';
import { normalizeRules } from './rules.ts';

export interface MockAIDeps {
  emit: (n: Notification) => void;
  devices: () => Device[];
  /** Runs fn after ms (cleared when the mock is disposed). */
  later: (ms: number, fn: () => void) => void;
  /** Simulated work, e.g. checking a pack (0 in tests). */
  slow: (ms: number) => Promise<void>;
  /** Stored events, for lastAt. */
  events: () => DeviceEvent[];
  /** A channel's zones changed (alert rules drop ids that are gone). */
  zonesChanged?: (deviceId: string, channel: number, ids: string[]) => void;
}

const DEFAULT_CONFIG: AIChannelConfig = { kinds: [], sensitivity: 'medium', zones: [], cooldownSec: 0, rules: [] };

const RESTART_MS = 1500;
const BUILTIN: AIDetector = {
  id: 'builtin',
  kind: 'builtin',
  name: 'YOLOX-Nano',
  version: '1.0',
  license: 'Apache-2.0',
  source: 'https://github.com/Megvii-BaseDetection/YOLOX',
  classes: [...STANDARD_CLASSES],
  bytes: 58_000_000,
};
const DEMO_PACK: AIDetector = {
  id: 'helmet-yolov8n',
  kind: 'pack',
  name: 'Helmet detector',
  version: '1.0.0',
  license: 'AGPL-3.0',
  source: 'https://example.org/helmet',
  classes: ['person', 'helmet', 'no-helmet'],
  bytes: 12_400_000,
};
const DEMO_HTTP: AIDetector = {
  id: 'lab-gpu',
  kind: 'http',
  name: 'GPU box',
  url: 'http://192.168.1.50:32168/v1/vision/detection',
  classes: ['person', 'car', 'truck'],
};

const bad = (msg: string, data?: Record<string, string>) => new RpcError(ErrorCode.Invalid, msg, data);

export class MockAI {
  /** Channels with detection on: "<deviceId>:<channel>". */
  readonly on = new Set<string>();
  /** ai.pause: nothing runs, the settings stay. */
  paused = false;
  off = new Set<string>();
  background = false;
  visitAlerts = { in: false, out: false, unknown: false, overstay: false, notice: false, message: false, picture: false, schedule: '' };
  /** The gates feature (the gates mock sets it). */
  gateFeature: () => { cameras: number; running: number; problems: number } = () => ({ cameras: 0, running: 0, problems: 0 });
  /** Whether anybody is enrolled (the people mock sets it). */
  peopleState: () => 'on' | 'empty' = () => 'empty';
  /** Each channel's filter, kept while AI is off (as the core does). */
  readonly configs = new Map<string, AIChannelConfig>();
  /** The built-in AI files: missing until the first channel turns AI on. */
  files: AIDownload = { state: 'idle', received: 0, total: 0 };
  detectors: AIDetector[] = [structuredClone(BUILTIN)];
  active = 'builtin';
  private starting = false;
  private failure = '';
  private restartSeq = 0;
  private watching: ReturnType<typeof setInterval> | undefined;
  readonly handlers: Record<string, (p: any) => unknown>;

  constructor(private readonly deps: MockAIDeps) {
    this.handlers = {
      // Two objects crossing the picture, for as long as somebody looks.
      'ai.watch': (p: { deviceId: string; channel: number; on: boolean }) => {
        this.channel(p?.deviceId, p?.channel);
        clearInterval(this.watching);
        if (!p.on) return {};
        let step = 0;
        this.watching = setInterval(() => {
          const x = (++step % 60) / 100;
          this.deps.emit({ method: 'ai.tracks', params: { deviceId: p.deviceId, channel: p.channel, boxes: [
            { id: 31, class: 'motorbike', box: [0.1 + x, 0.55, 0.22 + x, 0.85] },
            { id: 46, class: 'person', box: [0.75 - x / 2, 0.4, 0.82 - x / 2, 0.8] },
          ] } });
        }, 200);
        return {};
      },
      'ai.settings.get': (p: { deviceId: string; channel: number }) => {
        this.channel(p?.deviceId, p?.channel);
        return this.settings(p.deviceId, p.channel);
      },
      'ai.settings.set': (p: AISettingsPatch) => {
        this.channel(p?.deviceId, p?.channel);
        if (p.enabled !== undefined && typeof p.enabled !== 'boolean') throw bad('Invalid parameters.');
        const k = channelKey(p.deviceId, p.channel);
        const cur = this.config(p.deviceId, p.channel);
        const next: AIChannelConfig = {
          kinds: p.kinds ? [...new Set(p.kinds.map((c) => (c === 'motorcycle' ? 'motorbike' : c)))] : cur.kinds,
          sensitivity: p.sensitivity ?? cur.sensitivity,
          zones: p.zones ? structuredClone(p.zones) : cur.zones,
          cooldownSec: p.cooldownSec ?? cur.cooldownSec,
          // Like the core: new zones drop the rules whose zone is gone, unless rules come too.
          rules: p.rules ?? (p.zones ? pruneRules(cur.rules ?? [], p.zones) : (cur.rules ?? [])),
          plates: p.plates ?? cur.plates ?? false,
          people: p.people ?? cur.people ?? false,
        };
        const ids = next.zones.map((z) => z.id);
        if (
          configProblems(next).length || !['low', 'medium', 'high'].includes(next.sensitivity) || next.kinds.some((c) => !validClassName(c)) ||
          new Set(ids).size !== ids.length || ids.some((id) => !/^[a-z0-9]{1,16}$/.test(id)) ||
          next.zones.some((z) => (z.name?.length ?? 0) > MAX_ZONE_NAME || z.points.some((q) => !(q.x >= 0 && q.x <= 1 && q.y >= 0 && q.y <= 1)))
        )
          throw bad('Invalid AI settings');
        next.rules = normalizeRules(next.rules ?? [], next.zones);
        this.configs.set(k, next);
        if (p.zones) this.deps.zonesChanged?.(p.deviceId, p.channel, ids);
        if (p.enabled !== undefined) this.apply([{ deviceId: p.deviceId, channel: p.channel, enabled: p.enabled }]);
        return this.settings(p.deviceId, p.channel);
      },
      'ai.download': () => {
        this.startDownload();
        return { ...this.files };
      },
      'ai.status': () => this.status(),
      'ai.pause': (p: { paused: boolean }) => {
        if (typeof p?.paused !== 'boolean') throw bad('Invalid parameters');
        this.paused = p.paused;
        this.changed();
        return this.status();
      },
      'ai.visits.alerts.get': () => ({ ...this.visitAlerts }),
      'ai.visits.alerts.set': (p: MockAI['visitAlerts']) => {
        this.visitAlerts = { ...this.visitAlerts, ...p };
        return { ...this.visitAlerts };
      },
      'ai.background.set': (p: { on: boolean }) => {
        this.background = p.on;
        return this.status();
      },
      'ai.modules.set': (p: { module: string; on: boolean }) => {
        if (!['visits', 'count', 'rules', 'vehicle', 'person', 'people'].includes(p?.module) || typeof p.on !== 'boolean') throw bad('Invalid parameters');
        if (p.on) this.off.delete(p.module);
        else this.off.add(p.module);
        this.changed();
        return this.status();
      },
      'ai.settings.setMany': (p: { items: AIChannelSwitch[] }) => {
        const items = p?.items;
        if (!Array.isArray(items) || items.length > 256 || items.some((i) => typeof i?.enabled !== 'boolean')) throw bad('Invalid parameters.');
        for (const i of items) this.channel(i.deviceId, i.channel);
        this.apply(items);
        return this.status();
      },
      'ai.detectors.list': () => ({ active: this.active, detectors: structuredClone(this.detectors) }),
      'ai.detectors.addPack': async (p: { path: string }) => {
        const path = p?.path?.trim().replace(/[/\\]+$/, '') ?? '';
        if (!path) throw bad('Invalid parameters.');
        await this.deps.slow(900);
        if (!/^(\/|[A-Za-z]:[\\/])/.test(path) || path.endsWith('/missing')) throw new RpcError(ErrorCode.NotFound, 'This folder does not exist.');
        if (path.endsWith('/bad')) throw bad('vnvr-model.json: format must be yolox, yolov5 or yolov8.');
        const base = path.split(/[/\\]/).pop()!.toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 40) || 'model';
        if (base === 'builtin' || this.detectors.some((d) => d.id === base)) throw bad('A detector with this id is already added.');
        const classes = base.includes('fire') ? ['fire', 'smoke'] : base.includes('helmet') ? ['person', 'helmet', 'no-helmet'] : ['person', 'dog', 'cat'];
        const d: AIDetector = { id: base, kind: 'pack', name: humanizeClass(base), version: '1.0.0', license: 'Apache-2.0', source: 'https://example.org/models', classes, bytes: 9_800_000 };
        this.detectors.push(d);
        return structuredClone(d);
      },
      'ai.detectors.addHttp': async (p: AIHttpParams) => {
        const name = p?.name?.trim() ?? '';
        if (!name || name.length > 64 || !p.url) throw bad('Invalid parameters.');
        if (!isLanUrl(p.url)) throw bad('The plugin must be on this computer or in your local network. VNVR does not send video to the internet.');
        const map = p.classes ?? {};
        const badClass = Object.entries(map).find(([k, v]) => !k.trim() || !validClassName(v));
        if (badClass) throw bad('Class names use 1 to 32 lower-case letters, digits, _ or -: {class}.', { class: badClass[1] });
        if (p.minConfidence !== undefined && !(p.minConfidence >= 0.05 && p.minConfidence <= 0.95)) throw bad('Invalid parameters.');
        if (p.timeoutMs !== undefined && !(Number.isInteger(p.timeoutMs) && p.timeoutMs >= 200 && p.timeoutMs <= 10000)) throw bad('Invalid parameters.');
        await this.deps.slow(700);
        if (new URL(p.url).hostname === '192.168.1.66') throw new RpcError(ErrorCode.Invalid, 'The plugin did not answer correctly: {error}', { error: 'dial tcp 192.168.1.66:32168: connect: no route to host' });
        let id = name.toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 40) || 'plugin';
        while (id === 'builtin' || this.detectors.some((d) => d.id === id)) id += '-2';
        const classes = Object.keys(map).length ? [...new Set(Object.values(map))] : [...STANDARD_CLASSES];
        const d: AIDetector = { id, kind: 'http', name, url: p.url.trim(), classes };
        this.detectors.push(d);
        return structuredClone(d);
      },
      'ai.detectors.test': async (p: { id: string }): Promise<AITestResult> => {
        const d = this.detector(p?.id);
        await this.deps.slow(400);
        if (d.kind === 'http' && d.url?.includes('192.168.1.66')) return { ok: false, error: 'dial tcp 192.168.1.66:32168: i/o timeout' };
        return { ok: true, ms: d.kind === 'http' ? 63 : d.kind === 'pack' ? 41 : 24 };
      },
      'ai.detectors.select': (p: { id: string }) => {
        this.detector(p?.id);
        this.active = p.id;
        this.restart();
        return this.status();
      },
      'ai.detectors.remove': (p: { id: string }) => {
        const d = this.detector(p?.id);
        if (d.kind === 'builtin') throw bad('The built-in model cannot be removed.');
        if (d.id === this.active) throw bad('This detector is in use. Choose another one first.');
        this.detectors = this.detectors.filter((x) => x.id !== d.id);
        return {};
      },
      'ai.files.remove': () => {
        if (this.on.size) throw bad('Turn AI off on every camera first.');
        this.files = { state: 'idle', received: 0, total: 0 };
        this.changed();
        return this.status();
      },
    };
  }

  /** The browser demo: files in place, four channels on (one of them offline), a pack and a plugin. */
  seedDemo(): void {
    this.files = { state: 'done', received: BUILTIN.bytes!, total: BUILTIN.bytes! };
    this.detectors.push(structuredClone(DEMO_PACK), structuredClone(DEMO_HTTP));
    for (const [d, ch] of [['dwh01', 1], ['dwh01', 2], ['dwh01', 8], ['dwh01', 9]] as const) this.on.add(channelKey(d, ch));
    // Gate camera: a yard zone, a gate line and three rules.
    this.configs.set(channelKey('dwh01', 1), {
      ...structuredClone(DEFAULT_CONFIG),
      zones: [
        { id: 'z1', name: 'Sân trước', points: [{ x: 0.08, y: 0.55 }, { x: 0.62, y: 0.5 }, { x: 0.7, y: 0.95 }, { x: 0.05, y: 0.97 }] },
        { id: 'l1', type: 'line', name: 'Cổng', points: [{ x: 0.7, y: 0.45 }, { x: 0.95, y: 0.8 }] },
      ],
      rules: [
        { id: 'r1', type: 'loiter', name: 'Lảng vảng trước cổng', zones: ['z1'], classes: ['person'], params: { seconds: 60 }, schedule: '', enabled: true },
        { id: 'r2', type: 'parked', zones: ['z1'], classes: ['car', 'truck', 'bus'], params: { minutes: 10 }, schedule: '', enabled: true },
        { id: 'r3', type: 'line_cross', name: 'Vào cổng ban đêm', zones: ['l1'], classes: ['person'], params: { dir: 'in' }, schedule: SCHEDULES.night, enabled: true },
      ],
      plates: true,
      people: true,
    });
    // Exit camera of the depot (the gates mock): reads plates.
    this.configs.set(channelKey('dwh01', 8), { ...structuredClone(DEFAULT_CONFIG), plates: true });
  }

  /** Every channel's rules and zones (the rules mock). */
  ruleChannels(): { deviceId: string; channel: number; rules: AIRule[]; zones: Zone[] }[] {
    return [...this.configs.entries()].map(([k, c]) => {
      const i = k.lastIndexOf(':');
      return { deviceId: k.slice(0, i), channel: Number(k.slice(i + 1)), rules: c.rules ?? [], zones: c.zones };
    });
  }

  /** Makes the detector fail until it is restarted (demo and tests). */
  fail(error = 'The detector stopped 3 times in a row'): void {
    this.failure = error;
    this.changed();
  }

  /** Channels whose detector produces events now. */
  runningChannels(): Array<{ deviceId: string; channel: number }> {
    return this.status().channels.filter((c) => c.running).map((c) => ({ deviceId: c.deviceId, channel: c.channel }));
  }

  /** The kind and class of a made-up detection by the active detector. */
  randomDetection(r: number): { kind: EventKind; raw: string } {
    const classes = this.detector(this.active).classes;
    const raw = classes[Math.floor(r * classes.length) % classes.length];
    return { kind: raw === 'person' ? 'person' : (STANDARD_CLASSES as readonly string[]).includes(raw) ? 'vehicle' : 'other', raw };
  }

  status(): AIStatus {
    const det = this.detector(this.active);
    const builtin = det.kind === 'builtin';
    const ready = !builtin || this.files.state === 'done';
    const state: AIState = this.failure
      ? 'failed'
      : builtin && this.files.state === 'downloading'
        ? 'downloading'
        : builtin && this.files.state === 'failed'
          ? 'failed'
          : !ready
            ? 'missing'
            : this.paused
              ? 'paused'
              : !this.on.size
              ? 'off'
              : this.starting
                ? 'starting'
                : 'running';
    const provider = det.kind === 'http' ? 'http' : 'cpu';
    const t = Date.now() / 1000;
    const channels: AIChannelState[] = [];
    let idle = 0;
    for (const d of this.deps.devices()) {
      if (d.remote) continue;
      for (const c of d.channels) {
        const k = channelKey(d.id, c.index);
        const enabled = this.on.has(k);
        const cfg = this.config(d.id, c.index);
        const has = {
          ...(cfg.zones.some((z) => z.type === 'line') ? { lines: cfg.zones.filter((z) => z.type === 'line').length } : {}),
          ...(cfg.rules?.length ? { rules: cfg.rules.length } : {}),
          ...(cfg.plates ? { readPlates: true } : {}),
          ...(cfg.people ? { knownPeople: true, ...(enabled && !this.paused ? { peopleState: this.peopleState(), ...(c.index === 1 ? { faceView: 'good' as const } : c.index === 2 ? { faceView: 'fair' as const } : {}) } : {}) } : {}),
        };
        if (!enabled) {
          channels.push({ deviceId: d.id, channel: c.index, enabled, running: false });
          continue;
        }
        if (this.paused) {
          channels.push({ deviceId: d.id, channel: c.index, enabled, running: false, ...has });
          continue;
        }
        if (!c.online) {
          channels.push({ deviceId: d.id, channel: c.index, enabled, running: false, error: 'No video from the camera', ...has });
          continue;
        }
        // Like the core: a camera nothing switched on needs is left alone.
        const needed = cfg.people && !this.off.has('people') || cfg.rules?.length && !this.off.has('rules') || cfg.plates && !(this.off.has('visits') && this.off.has('vehicle'))
          || !this.off.has('count') && cfg.zones.some((z) => z.type === 'line') || !this.off.has('person') || !this.off.has('vehicle');
        if (!needed) {
          idle++;
          channels.push({ deviceId: d.id, channel: c.index, enabled, running: false, ...has });
          continue;
        }
        const running = state === 'running';
        const wobble = Math.sin(t / 7 + c.index);
        const base = det.kind === 'http' ? 70 : det.kind === 'pack' ? 38 : 22;
        const last = this.deps.events().filter((e) => e.source === 'ai' && e.deviceId === d.id && e.channel === c.index).reduce((m, e) => (e.start > m ? e.start : m), '');
        channels.push({
          deviceId: d.id,
          channel: c.index,
          enabled,
          running,
          ...has,
          ...(running ? { fps: Math.round((4.8 + wobble * 0.3) * 10) / 10, detectMs: Math.round(base + wobble * 4 + c.index) } : {}),
          ...(running && this.config(d.id, c.index).plates ? { plates: 'on' as const, plateMs: 14 } : {}),
          ...(last ? { lastAt: last } : {}),
        });
      }
    }
    return {
      state,
      provider: ready ? provider : undefined,
      detector: structuredClone(det),
      ...(builtin && this.files.state !== 'done' && this.files.state !== 'idle' ? { download: { ...this.files } } : {}),
      channels,
      recommendedMax: det.kind === 'http' ? 16 : 4,
      paused: this.paused,
      ...(idle ? { idle } : {}),
      ...(this.background ? { background: true } : {}),
      ...(this.off.size ? { off: [...this.off] as AIStatus['off'] } : {}),
      features: this.features(channels),
      ...(this.failure
        ? { error: this.failure }
        : builtin && this.files.state === 'failed'
          ? { error: this.files.error ?? 'The AI files could not be downloaded' }
          : {}),
    };
  }

  private features(chans: AIChannelState[]): AIFeature[] {
    const f = (id: AIFeature['id'], pick: (c: AIChannelState) => boolean): AIFeature => {
      const cs = chans.filter((c) => c.enabled && pick(c));
      return { id, cameras: cs.length, running: cs.filter((c) => c.running).length, problems: cs.filter((c) => !c.running && !!c.error).length };
    };
    return [f('detect', () => true), f('count', (c) => !!c.lines), f('rules', (c) => !!c.rules), f('plates', (c) => !!c.readPlates), { id: 'gates', ...this.gateFeature() }, f('people', (c) => !!c.knownPeople)];
  }

  /** Turns AI and plate reading on for a channel (a gate's lanes). */
  turnOnPlates(deviceId: string, channel: number): void {
    const k = channelKey(deviceId, channel);
    this.on.add(k);
    this.configs.set(k, { ...this.config(deviceId, channel), plates: true });
    this.changed();
  }

  /** A channel's filter (the default when never set). */
  config(deviceId: string, channel: number): AIChannelConfig {
    return structuredClone(this.configs.get(channelKey(deviceId, channel)) ?? DEFAULT_CONFIG);
  }

  /**
   * What VNVR's AI makes of a detection of class cls whose box touches the
   * ground at `at`: dropped (null) when the class is not chosen or the point
   * is outside every zone, else the ids of the zones it is in.
   */
  filter(deviceId: string, channel: number, cls: string, at: ZonePoint): { zones: string[] } | { dropped: 'kind' | 'zone' } {
    const c = this.config(deviceId, channel);
    if (!allowsClass(c.kinds, cls)) return { dropped: 'kind' };
    const z = zonesAt(c.zones, at);
    return z.ok ? { zones: z.ids } : { dropped: 'zone' };
  }

  private settings(deviceId: string, channel: number): AISettings {
    const ready = this.files.state === 'done';
    return {
      enabled: this.on.has(channelKey(deviceId, channel)),
      available: true,
      running: ready && this.on.size > 0,
      ...(ready ? { provider: 'cpu' as const } : { download: { ...this.files } }),
      config: this.config(deviceId, channel),
      classes: [...this.detector(this.active).classes],
    };
  }

  private apply(items: AIChannelSwitch[]): void {
    const wasOn = this.on.size > 0;
    for (const i of items) {
      const k = channelKey(i.deviceId, i.channel);
      if (i.enabled) this.on.add(k);
      else this.on.delete(k);
    }
    if (items.some((i) => i.enabled)) this.startDownload();
    if (!wasOn && this.on.size) this.restart();
    else this.changed();
  }

  /** The detector process starts again: "starting", then "running". */
  private restart(): void {
    this.failure = '';
    this.starting = true;
    const my = ++this.restartSeq;
    this.changed();
    this.deps.later(RESTART_MS, () => {
      if (my !== this.restartSeq) return;
      this.starting = false;
      this.changed();
    });
  }

  /** Pretends to fetch ~58 MB in a few seconds. */
  private startDownload(): void {
    if (this.detector(this.active).kind !== 'builtin') return;
    if (this.files.state === 'downloading' || this.files.state === 'done') return;
    const total = BUILTIN.bytes!;
    this.files = { state: 'downloading', received: 0, total };
    this.emitDownload();
    const step = () => {
      const received = Math.min(total, this.files.received + total / 10);
      this.files = received >= total ? { state: 'done', received, total } : { state: 'downloading', received, total };
      this.emitDownload();
      if (this.files.state === 'downloading') setTimeout(step, 250);
      else if (this.on.size) this.restart();
    };
    setTimeout(step, 250);
  }

  private emitDownload(): void {
    this.deps.emit({ method: 'ai.download', params: { ...this.files } });
    this.changed();
  }

  private changed(): void {
    this.deps.emit({ method: 'ai.status', params: this.status() });
  }

  private detector(id: string): AIDetector {
    const d = this.detectors.find((x) => x.id === id);
    if (!d) throw new RpcError(ErrorCode.NotFound, 'Not found.');
    return d;
  }

  private channel(deviceId: string, index: number): void {
    const d = this.deps.devices().find((x) => x.id === deviceId);
    if (!d?.channels.some((c) => c.index === index)) throw new RpcError(ErrorCode.NotFound, 'Not found.');
  }
}

/**
 * AI detections over the two days before `now` on the demo's AI channels, the
 * same on every run: people, vehicles and the helmet pack's "no-helmet".
 */
export function seedAIEvents(now: number, firstId: number): DeviceEvent[] {
  let seed = 11;
  const rnd = () => ((seed = (seed * 48271) % 2147483647) / 2147483647);
  const chans = [1, 2, 8];
  const out: DeviceEvent[] = [];
  for (let at = now - 2 * 24 * 3600e3; at < now - 90e3; at += 20 * 60e3 + rnd() * 70 * 60e3) {
    const r = rnd();
    const [kind, raw]: [EventKind, string] = r < 0.55 ? ['person', 'person'] : r < 0.85 ? ['vehicle', r < 0.7 ? 'car' : 'motorcycle'] : ['other', 'no-helmet'];
    const sec = 4 + Math.floor(rnd() * 40);
    out.push({
      id: 0,
      deviceId: 'dwh01',
      channel: chans[Math.floor(rnd() * chans.length)],
      kind,
      raw,
      source: 'ai',
      snapshot: true,
      start: new Date(at).toISOString(),
      end: new Date(at + sec * 1000).toISOString(),
    });
  }
  return out.map((e, i) => ({ ...e, id: firstId + i }));
}
