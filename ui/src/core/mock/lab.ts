// Mock of the AI video lab (ai.lab.*): opening takes a moment, then the
// analysis plays a few made-up objects across the test-pattern video, with
// crossings worked out from the counting lines the user drew. In the dev
// server a real run can stand in (`sample`: a folder holding result.json,
// frames.json, pics/ and video.mp4 from the core's end-to-end test), so the
// page can be checked on real detections without a core.

import { RpcError } from '../client.ts';
import {
  ErrorCode,
  type AILabCount,
  type AILabFrame,
  type AILabObject,
  type AILabOpenParams,
  type AILabResult,
  type AILabSettings,
  type AILabStatus,
  type Notification,
  type Snapshot,
  type Zone,
} from '../types.ts';

export const LAB_TICK_MS = 150;
const DURATION = 8; // the test-pattern video
const EXT = /\.(mp4|m4v|mov|mkv|ts|mts|m2ts|3gp|h264|264|h265|265|hevc)$/i;

interface Sample {
  result: AILabResult;
  frames: AILabFrame[];
  base: string;
}

interface Job {
  status: AILabStatus;
  timer?: ReturnType<typeof setInterval>;
  settings?: AILabSettings;
  result?: AILabResult;
  frames?: AILabFrame[];
  sample?: Sample;
}

/** A made-up track: class, start and end (seconds), box at start and end. */
interface Path {
  id: number;
  cls: string;
  t0: number;
  t1: number;
  a: [number, number, number, number];
  b: [number, number, number, number];
}

const PATHS: Path[] = [
  { id: 1, cls: 'car', t0: 0.2, t1: 6.5, a: [0.05, 0.5, 0.25, 0.7], b: [0.7, 0.52, 0.9, 0.72] },
  { id: 2, cls: 'motorcycle', t0: 0.8, t1: 5.5, a: [0.45, 0.12, 0.52, 0.3], b: [0.5, 0.7, 0.6, 0.98] },
  { id: 3, cls: 'person', t0: 1.5, t1: 7.5, a: [0.7, 0.62, 0.75, 0.95], b: [0.66, 0.08, 0.7, 0.38] },
  { id: 4, cls: 'motorcycle', t0: 3, t1: 7.8, a: [0.2, 0.15, 0.27, 0.32], b: [0.12, 0.62, 0.22, 0.92] },
  { id: 5, cls: 'bus', t0: 4, t1: 7.9, a: [0.95, 0.3, 1, 0.5], b: [0.55, 0.28, 0.8, 0.5] },
];

const lerp = (a: number, b: number, f: number) => a + (b - a) * f;
const round = (v: number, d = 4) => Math.round(v * 10 ** d) / 10 ** d;

function boxAt(p: Path, t: number): [number, number, number, number] {
  const f = (t - p.t0) / (p.t1 - p.t0);
  return [0, 1, 2, 3].map((i) => round(lerp(p.a[i], p.b[i], f))) as [number, number, number, number];
}

const foot = (b: number[]) => ({ x: (b[0] + b[2]) / 2, y: b[3] });

/** Which side of line A→B a point is on, in the "in" direction of zones.ts lineArrow (16:9 picture). */
function side(z: Zone, p: { x: number; y: number }): number {
  const [a, b] = z.points;
  const aspect = 16 / 9;
  const nx = -(b.y - a.y);
  const ny = (b.x - a.x) * aspect;
  return ((p.x - a.x) * aspect * nx + (p.y - a.y) * ny) || 0;
}

function within(z: Zone, p: { x: number; y: number }): boolean {
  const [a, b] = z.points;
  const dx = b.x - a.x;
  const dy = b.y - a.y;
  const l2 = dx * dx + dy * dy || 1;
  const u = ((p.x - a.x) * dx + (p.y - a.y) * dy) / l2;
  return u >= -0.1 && u <= 1.1;
}

function allows(kinds: string[], cls: string): boolean {
  if (!kinds.length) return true;
  const n = (c: string) => (c === 'motorcycle' ? 'motorbike' : c);
  return kinds.some((k) => n(k) === n(cls));
}

const COLORS: Record<string, string> = { person: '#f87171', car: '#60a5fa', motorcycle: '#f5b335', bus: '#4ade80', truck: '#4ade80', bicycle: '#e0a526' };

/** A crop stand-in: an SVG card with the class name. */
function crop(cls: string, n: number): Snapshot {
  const c = COLORS[cls] ?? '#b4b8c0';
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="120" height="120"><rect width="120" height="120" fill="#1b1c20"/><rect x="20" y="${18 + n * 6}" width="80" height="80" rx="8" fill="none" stroke="${c}" stroke-width="4"/><text x="60" y="66" font-family="sans-serif" font-size="14" fill="${c}" text-anchor="middle">${cls}</text></svg>`;
  return { mime: 'image/svg+xml', data: btoa(svg) };
}

/** First frame stand-in: the test pattern's colours. */
function firstFrame(): Snapshot {
  const bars = ['#c0c0c0', '#c0c000', '#00c0c0', '#00c000', '#c000c0', '#c00000', '#0000c0'];
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="640" height="360">${bars.map((c, i) => `<rect x="${(i * 640) / 7}" width="${640 / 7 + 1}" height="360" fill="${c}"/>`).join('')}</svg>`;
  return { mime: 'image/svg+xml', data: btoa(svg) };
}

export class MockLab {
  private jobs = new Map<string, Job>();
  private seq = 0;
  /** Which job's phase runs: one at a time, as the core does. */
  private busy = '';

  constructor(private o: { emit: (n: Notification) => void; videoUrl: string; sample?: string; tickMs?: number }) {}

  readonly handlers: Record<string, (p: any) => unknown> = {
    'ai.lab.open': (p: AILabOpenParams) => this.open(p),
    'ai.lab.preview': (p: { id: string }) => this.preview(p.id),
    'ai.lab.start': (p: { id: string } & AILabSettings) => this.start(p),
    'ai.lab.stop': (p: { id: string }) => this.stop(p.id),
    'ai.lab.status': (p: { id: string }) => structuredClone(this.job(p.id).status),
    'ai.lab.list': () => ({ jobs: [...this.jobs.values()].map((j) => structuredClone(j.status)) }),
    'ai.lab.cancel': (p: { id: string }) => this.cancel(p.id),
    'ai.lab.close': (p: { id: string }) => {
      this.cancel(p.id);
      this.jobs.delete(p.id);
      return {};
    },
    'ai.lab.result': (p: { id: string }) => structuredClone(this.done(p.id).result!),
    'ai.lab.frames': (p: { id: string; from?: number; to?: number }) => {
      const f = this.done(p.id).frames!;
      return { frames: f.filter((x) => x.t >= (p.from ?? 0) && (!p.to || x.t <= p.to)) };
    },
    'ai.lab.picture': (p: { id: string; object: number; n: number }) => this.picture(p),
    'ai.lab.save': (p: { name: string; text?: string; data?: string; folder?: string }) => {
      const ok = /\.xlsx$/i.test(p?.name ?? '') ? !!p.data && !p.text : (p?.folder === 'devices' ? /\.(xml|csv)$/i : /\.(csv|json)$/i).test(p?.name ?? '') && !!p.text && !p.data;
      if (!ok || (p.folder && p.folder !== 'gates' && p.folder !== 'scenarios' && p.folder !== 'devices')) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
      return { path: `/Users/demo/Movies/VNVR/${p.folder === 'gates' ? 'Vehicle log' : p.folder === 'devices' ? 'Device lists' : p.folder ? 'Scenarios' : 'AI lab'}/${p.name.replace(/[^\p{L}\p{N}._-]+/gu, '-')}` };
    },
  };

  dispose(): void {
    for (const j of this.jobs.values()) if (j.timer) clearInterval(j.timer);
  }

  private job(id: string): Job {
    const j = this.jobs.get(id);
    if (!j) throw new RpcError(ErrorCode.NotFound, 'Not found');
    return j;
  }

  private done(id: string): Job {
    const j = this.job(id);
    if (!j.result) throw new RpcError(ErrorCode.NotFound, 'Not ready yet');
    return j;
  }

  private notify(j: Job): void {
    this.o.emit({ method: 'ai.lab.progress', params: structuredClone(j.status) });
  }

  private async loadSample(): Promise<Sample | undefined> {
    if (!this.o.sample || typeof fetch === 'undefined') return undefined;
    try {
      const [r, f] = await Promise.all([fetch(`${this.o.sample}/result.json`), fetch(`${this.o.sample}/frames.json`)]);
      if (!r.ok || !f.ok) return undefined;
      const result = (await r.json()) as AILabResult;
      result.videoUrl = `${this.o.sample}/video.mp4`;
      return { result, frames: (await f.json()) as AILabFrame[], base: this.o.sample };
    } catch {
      return undefined;
    }
  }

  private async open(p: AILabOpenParams): Promise<AILabStatus> {
    let source = '';
    let isUrl = false;
    if (p?.path && p?.url) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters: give a file or a URL, not both');
    if (p?.path) {
      if (!/^(\/|[A-Za-z]:\\)/.test(p.path)) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters: the path must be absolute');
      if (!EXT.test(p.path)) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters: not a video file');
      source = p.path.split(/[\\/]/).pop()!;
    } else if (p?.url) {
      let u: URL;
      try {
        u = new URL(p.url);
      } catch {
        throw new RpcError(ErrorCode.Invalid, 'Invalid parameters: not a URL');
      }
      if (!['rtsp:', 'rtsps:', 'http:', 'https:'].includes(u.protocol) || !u.hostname) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters: only rtsp, rtsps, http and https URLs');
      if ((p.seconds ?? 60) < 5) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters: record at least 5 seconds');
      u.username = u.password = u.search = '';
      source = u.toString();
      isUrl = true;
    } else throw new RpcError(ErrorCode.Invalid, 'Invalid parameters: no video');
    if ((p.seconds ?? 0) > 600 || (p.startSec ?? 0) < 0) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters: length 0 to 600 seconds');
    if (this.busy) throw new RpcError(ErrorCode.Invalid, 'Another video is being analysed');
    const id = `lab${++this.seq}`;
    const j: Job = {
      status: { id, state: isUrl ? 'capturing' : 'preparing', progress: 0, source, isUrl, ready: false, runs: 0, frames: 0, objects: 0, created: new Date().toISOString() },
    };
    this.jobs.set(id, j);
    this.busy = id;
    j.sample = isUrl ? undefined : await this.loadSample();
    if (j.sample) j.status.source = source;
    const steps = isUrl ? 14 : 6;
    let n = 0;
    j.timer = setInterval(() => {
      n++;
      j.status.progress = Math.min(n / steps, 1);
      if (n >= steps) {
        clearInterval(j.timer);
        j.timer = undefined;
        this.busy = '';
        const info = j.sample?.result.info ?? { duration: DURATION, codec: 'h264', width: 640, height: 360 };
        Object.assign(j.status, { state: 'ready', progress: 1, ready: true, info });
      }
      this.notify(j);
    }, this.o.tickMs ?? LAB_TICK_MS);
    return structuredClone(j.status);
  }

  private async preview(id: string): Promise<{ mime: string; data: string; videoUrl: string }> {
    const j = this.job(id);
    if (!j.status.ready) throw new RpcError(ErrorCode.NotFound, 'Not ready yet');
    if (j.sample) {
      const pic = await this.fetchPicture(`${j.sample.base}/first.jpg`);
      if (pic) return { ...pic, videoUrl: j.sample.result.videoUrl };
    }
    return { ...firstFrame(), videoUrl: this.o.videoUrl };
  }

  private start(p: { id: string } & AILabSettings): AILabStatus {
    const j = this.job(p?.id);
    if (!j.status.ready) throw new RpcError(ErrorCode.NotFound, 'Not ready yet');
    if (this.busy) throw new RpcError(ErrorCode.Invalid, 'Another video is being analysed');
    const fps = p.fps || (p.zones?.some((z) => z.type === 'line') ? 10 : 5);
    if (fps < 1 || fps > 15 || (p.zones?.length ?? 0) > 8) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters: fps 1 to 15');
    const settings: AILabSettings = { kinds: p.kinds ?? [], sensitivity: p.sensitivity || 'medium', zones: p.zones ?? [], fps };
    j.settings = settings;
    j.result = undefined;
    j.frames = undefined;
    Object.assign(j.status, { state: 'analysing', progress: 0, frames: 0, objects: 0, detectMs: undefined, error: undefined, runs: j.status.runs + 1 });
    this.busy = j.status.id;
    const built = j.sample ? this.fromSample(j.sample, settings) : this.build(j.status, settings);
    const steps = 12;
    let n = 0;
    j.timer = setInterval(() => {
      n++;
      const f = Math.min(n / steps, 1);
      j.status.progress = f;
      j.status.frames = Math.round(built.frames.length * f);
      j.status.objects = built.result.objects.filter((o) => o.end <= f * built.result.info.duration).length;
      j.status.detectMs = built.result.timing.detectMs;
      if (n >= steps) {
        clearInterval(j.timer);
        j.timer = undefined;
        this.busy = '';
        j.result = built.result;
        j.frames = built.frames;
        Object.assign(j.status, { state: 'done', progress: 1, objects: built.result.objects.length });
      }
      this.notify(j);
    }, this.o.tickMs ?? LAB_TICK_MS);
    return structuredClone(j.status);
  }

  private stop(id: string): Record<string, never> {
    const j = this.job(id);
    if (j.timer && j.status.state === 'analysing') {
      clearInterval(j.timer);
      j.timer = undefined;
      this.busy = '';
      Object.assign(j.status, { state: 'ready', progress: 0 });
      this.notify(j);
    }
    return {};
  }

  private cancel(id: string): Record<string, never> {
    const j = this.job(id);
    if (j.timer) clearInterval(j.timer);
    j.timer = undefined;
    if (this.busy === id) this.busy = '';
    j.result = j.frames = undefined;
    Object.assign(j.status, { state: 'cancelled', ready: false, info: undefined });
    this.notify(j);
    return {};
  }

  private async picture(p: { id: string; object: number; n: number }): Promise<Snapshot> {
    const j = this.done(p?.id);
    const o = j.result!.objects.find((x) => x.id === p.object);
    if (!o || p.n < 0 || p.n >= o.pictures) throw new RpcError(ErrorCode.NotFound, 'Not found');
    if (j.sample) {
      const pic = await this.fetchPicture(`${j.sample.base}/pics/${o.id}-${p.n}.jpg`);
      if (pic) return pic;
    }
    return crop(o.class, p.n);
  }

  private async fetchPicture(url: string): Promise<Snapshot | null> {
    try {
      const r = await fetch(url);
      if (!r.ok) return null;
      const b = new Uint8Array(await r.arrayBuffer());
      let s = '';
      for (let i = 0; i < b.length; i += 0x8000) s += String.fromCharCode(...b.subarray(i, i + 0x8000));
      return { mime: 'image/jpeg', data: btoa(s) };
    } catch {
      return null;
    }
  }

  /** A real run's result, with the totals of the lines drawn now kept as they were run. */
  private fromSample(s: Sample, settings: AILabSettings): { result: AILabResult; frames: AILabFrame[] } {
    return { result: { ...structuredClone(s.result), id: '', settings: { ...settings, zones: s.result.settings.zones } }, frames: s.frames };
  }

  private build(st: AILabStatus, settings: AILabSettings): { result: AILabResult; frames: AILabFrame[] } {
    const lines = settings.zones.filter((z) => z.type === 'line');
    const paths = PATHS.filter((p) => allows(settings.kinds, p.cls));
    const frames: AILabFrame[] = [];
    for (let i = 0; i * (1 / settings.fps) < DURATION; i++) {
      const t = round(i / settings.fps, 3);
      frames.push({ t, k: paths.filter((p) => t >= p.t0 && t <= p.t1).map((p) => ({ i: p.id, c: p.cls, s: 0.82, b: boxAt(p, t) })) });
    }
    const objects: AILabObject[] = paths.map((p) => {
      const crossings: AILabObject['crossings'] = [];
      for (const z of lines) {
        let prev: number | null = null;
        for (const f of frames) {
          const tr = f.k.find((k) => k.i === p.id);
          if (!tr) continue;
          const pt = foot(tr.b);
          const sd = side(z, pt);
          if (prev !== null && Math.sign(sd) !== Math.sign(prev) && sd !== 0 && within(z, pt)) {
            crossings.push({ line: z.id, dir: sd > 0 ? 'in' : 'out', at: f.t });
          }
          prev = sd;
        }
      }
      const last = crossings[crossings.length - 1];
      return {
        id: p.id, kind: p.cls === 'person' ? 'person' : 'vehicle', class: p.cls, start: p.t0, end: p.t1, score: 0.82,
        dir: last ? last.dir : 'pass', crossings, pictures: 3,
      };
    });
    const totals: Record<string, AILabCount> = {};
    for (const o of objects) {
      const c = (totals[o.class] ??= { in: 0, out: 0, pass: 0 });
      c[o.dir]++;
    }
    const lineTotals = lines.map((z) => {
      const t: Record<string, AILabCount> = {};
      for (const o of objects) for (const x of o.crossings) if (x.line === z.id) (t[o.class] ??= { in: 0, out: 0, pass: 0 })[x.dir]++;
      return { id: z.id, name: z.name, totals: t };
    });
    return {
      frames,
      result: {
        id: st.id, source: st.source, isUrl: st.isUrl, info: st.info ?? { duration: DURATION, codec: 'h264', width: 640, height: 360 }, startSec: 0,
        settings, totals, lines: lineTotals, objects, created: st.created, videoUrl: this.o.videoUrl,
        timing: { frames: frames.length, detectMs: 9.4, perFrameMs: 12.1, wallMs: Math.round(frames.length * 12.1), startMs: 900, prepareMs: 300, provider: 'coreml', model: 'yolox_tiny' },
      },
    };
  }
}
