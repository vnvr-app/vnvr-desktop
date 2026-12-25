// Mock of searching recordings with AI (ai.search, ai.scan.*): every
// camera records all the time except 03:00–04:00, a scan job analyses one
// 10-minute chunk per tick (SCAN_TICK_MS) and finds 0–2 people or vehicles
// in it, the same ones every time (seeded by camera and time).

import { RpcError } from '../client.ts';
import {
  ErrorCode,
  type AISearchParams,
  type AISearchResult,
  type Appearance,
  type AppearanceKind,
  type ChannelCoverage,
  type Notification,
  type ScanProgress,
  type TimeRange,
} from '../types.ts';

export const SCAN_TICK_MS = 400;
const CHUNK = 10 * 60e3;
const MAX_SPAN = 7 * 24 * 3600e3;
const KINDS: AppearanceKind[] = ['person', 'vehicle', 'other'];

type R = { s: number; e: number };

function merge(rs: R[]): R[] {
  const out: R[] = [];
  for (const r of [...rs].sort((a, b) => a.s - b.s)) {
    const last = out[out.length - 1];
    if (last && r.s <= last.e) last.e = Math.max(last.e, r.e);
    else out.push({ ...r });
  }
  return out;
}

function subtract(s: number, e: number, cover: R[]): R[] {
  const out: R[] = [];
  let cur = s;
  for (const c of merge(cover)) {
    if (c.e <= cur) continue;
    if (c.s >= e) break;
    if (c.s > cur) out.push({ s: cur, e: c.s });
    cur = c.e;
  }
  if (e > cur) out.push({ s: cur, e });
  return out;
}

function clip(rs: R[], s: number, e: number): R[] {
  return rs.map((r) => ({ s: Math.max(r.s, s), e: Math.min(r.e, e) })).filter((r) => r.e > r.s);
}

const iso = (ms: number) => new Date(ms).toISOString();
const toRanges = (rs: R[]): TimeRange[] => rs.map((r) => ({ start: iso(r.s), end: iso(r.e) }));

/** Recorded parts of [s, e): every day except 03:00–04:00 (local time). */
function recorded(s: number, e: number): R[] {
  const gaps: R[] = [];
  const d = new Date(s);
  d.setHours(3, 0, 0, 0);
  for (let t = d.getTime() - 86400e3; t < e; t += 86400e3) gaps.push({ s: t, e: t + 3600e3 });
  return subtract(s, e, gaps);
}

function hash(n: number): number {
  let x = n | 0;
  x = Math.imul(x ^ (x >>> 16), 0x45d9f3b);
  x = Math.imul(x ^ (x >>> 16), 0x45d9f3b);
  return ((x ^ (x >>> 16)) >>> 0) / 4294967296;
}

interface Chunk {
  key: string;
  deviceId: string;
  channel: number;
  s: number;
  e: number;
  done: boolean;
  found: number;
}

interface Job {
  progress: ScanProgress;
  chunks: Chunk[];
  kinds: AppearanceKind[];
}

export class MockScan {
  private cover = new Map<string, R[]>();
  private found: Appearance[] = [];
  private jobs = new Map<string, Job>();
  private seq = 0;
  private jobSeq = 0;
  private timer: ReturnType<typeof setInterval> | null = null;
  readonly handlers: Record<string, (p: any) => unknown>;
  /** The clock; tests may replace it. */
  now = () => Date.now();

  constructor(
    private o: {
      emit: (n: Notification) => void;
      channelOk: (deviceId: string, channel: number) => boolean;
    },
  ) {
    this.handlers = {
      'ai.search': (p: AISearchParams) => this.search(p),
      'ai.scan.status': (p: { jobId: string }) => structuredClone(this.job(p?.jobId).progress),
      'ai.scan.list': () => ({ jobs: [...this.jobs.values()].reverse().map((j) => structuredClone(j.progress)) }),
      // No Telegram in the mock: only whether the scan had already ended.
      'ai.scan.notify': (p: { jobId: string; notify: boolean }) => ({ sent: !!p?.notify && this.job(p?.jobId).progress.state !== 'running' && this.job(p?.jobId).progress.state !== 'cancelled' }),
      'ai.scan.cancel': (p: { jobId: string }) => {
        const j = this.job(p?.jobId);
        if (j.progress.state === 'running') {
          j.progress.state = 'cancelled';
          j.progress.etaSec = 0;
          this.o.emit({ method: 'ai.scan.progress', params: structuredClone(j.progress) });
        }
        return {};
      },
      'ai.appearance.picture': (p: { id: number }) => {
        const a = this.found.find((x) => x.id === p?.id);
        if (!a?.picture) throw new RpcError(ErrorCode.NotFound, 'No picture for this result');
        return { mime: 'image/svg+xml', data: btoa(pictureSvg(a)) };
      },
    };
  }

  dispose(): void {
    if (this.timer) clearInterval(this.timer);
    this.timer = null;
  }

  private job(id: string): Job {
    const j = this.jobs.get(id);
    if (!j) throw new RpcError(ErrorCode.NotFound, 'Not found');
    return j;
  }

  private search(p: AISearchParams): AISearchResult {
    const from = Date.parse(p?.from);
    let to = Date.parse(p?.to);
    const chans = p?.channels;
    if (!Array.isArray(chans) || !chans.length || chans.length > 16 || !(to > from) || to - from > MAX_SPAN) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
    const kinds = p.kinds ?? [];
    if (kinds.some((k) => !KINDS.includes(k))) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
    for (const c of chans) if (!this.o.channelOk(c?.deviceId, c?.channel)) throw new RpcError(ErrorCode.NotFound, 'Not found');
    to = Math.min(to, this.now());
    const results: Appearance[] = [];
    const coverage: ChannelCoverage[] = [];
    const chunks: Chunk[] = [];
    const seen = new Set<string>();
    for (const c of chans) {
      const key = `${c.deviceId}:${c.channel}`;
      if (seen.has(key)) continue;
      seen.add(key);
      const analysed = to > from ? clip(merge(this.cover.get(key) ?? []), from, to) : [];
      const missing: R[] = [];
      const unrecorded: R[] = [];
      for (const m of to > from ? subtract(from, to, analysed) : []) {
        const rec = recorded(m.s, m.e);
        missing.push(...rec);
        unrecorded.push(...subtract(m.s, m.e, rec));
        for (const r of rec) for (let s = r.s; s < r.e; s += CHUNK) chunks.push({ key, deviceId: c.deviceId, channel: c.channel, s, e: Math.min(s + CHUNK, r.e), done: false, found: 0 });
      }
      results.push(...this.found.filter((a) => `${a.deviceId}:${a.channel}` === key && Date.parse(a.start) < to && Date.parse(a.end) >= from && (!kinds.length || kinds.includes(a.kind))));
      coverage.push({ deviceId: c.deviceId, channel: c.channel, analyzed: toRanges(analysed), missing: toRanges(merge(missing)), unrecorded: toRanges(merge(unrecorded)) });
    }
    results.sort((a, b) => a.start.localeCompare(b.start));
    const out: AISearchResult = { results: structuredClone(results), coverage };
    if (!chunks.length) return out;
    const jobId = `job${++this.jobSeq}`;
    const progress: ScanProgress = {
      jobId, state: 'running', chunksDone: 0, chunksTotal: chunks.length, failed: 0, found: 0,
      etaSec: Math.ceil((chunks.length * SCAN_TICK_MS) / 1000), query: structuredClone(p), created: iso(this.now()),
    };
    this.jobs.set(jobId, { progress, chunks, kinds });
    this.o.emit({ method: 'ai.scan.progress', params: structuredClone(progress) });
    this.timer ??= setInterval(() => this.tick(), SCAN_TICK_MS);
    return { ...out, jobId };
  }

  /** Analyses one chunk of the oldest running job. */
  tick(): void {
    const j = [...this.jobs.values()].find((x) => x.progress.state === 'running');
    if (!j) {
      this.dispose();
      return;
    }
    const c = j.chunks.find((x) => !x.done)!;
    c.done = true;
    const already = clip(merge(this.cover.get(c.key) ?? []), c.s, c.e).reduce((n, r) => n + r.e - r.s, 0) >= c.e - c.s;
    if (!already) {
      const n = Math.floor(hash(c.s / CHUNK + c.channel * 7919) * 3);
      for (let i = 0; i < n; i++) {
        const h = hash(c.s / 1000 + i * 31 + c.channel);
        const start = c.s + Math.floor(h * (c.e - c.s - 60e3));
        const kind: AppearanceKind = h < 0.6 ? 'person' : 'vehicle';
        const a: Appearance = {
          id: ++this.seq, deviceId: c.deviceId, channel: c.channel, kind, class: kind === 'person' ? 'person' : h < 0.85 ? 'car' : 'motorcycle',
          start: iso(start), end: iso(start + 8e3 + Math.floor(h * 50e3)), maxCount: 1 + Math.floor(h * 2.5), score: 0.6 + h * 0.35, picture: true, source: 'scan',
        };
        this.found.push(a);
        c.found++;
        if (!j.kinds.length || j.kinds.includes(a.kind)) this.o.emit({ method: 'ai.result', params: { jobId: j.progress.jobId, appearance: structuredClone(a) } });
      }
      this.cover.set(c.key, merge([...(this.cover.get(c.key) ?? []), { s: c.s, e: c.e }]));
    }
    const p = j.progress;
    p.chunksDone++;
    p.found += c.found;
    p.etaSec = Math.ceil(((p.chunksTotal - p.chunksDone) * SCAN_TICK_MS) / 1000);
    if (p.chunksDone === p.chunksTotal) p.state = 'done';
    this.o.emit({ method: 'ai.scan.progress', params: structuredClone(p) });
  }
}

function pictureSvg(a: Appearance): string {
  const hue = (a.channel * 47 + a.id * 13) % 360;
  const x = 20 + ((a.id * 37) % 90);
  const body =
    a.kind === 'person'
      ? `<circle cx="${x + 6}" cy="38" r="5"/><rect x="${x}" y="44" width="12" height="22" rx="4"/>`
      : `<rect x="${x - 10}" y="50" width="40" height="14" rx="4"/><circle cx="${x - 2}" cy="66" r="4"/><circle cx="${x + 22}" cy="66" r="4"/>`;
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 160 90"><rect width="160" height="90" fill="hsl(${hue} 18% 18%)"/><rect x="0" y="62" width="160" height="28" fill="rgb(0 0 0 / .25)"/><g fill="rgb(255 255 255 / .75)">${body}</g><text x="6" y="12" font-family="monospace" font-size="8" fill="rgb(255 255 255 / .8)">CH${a.channel} ${a.class ?? a.kind}</text></svg>`;
}
