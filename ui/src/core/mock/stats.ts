// Mock of the overview counts (ai.stats): every camera sees traffic with a
// morning and an afternoon rush, the same numbers every time (seeded by
// camera and hour), nothing in the future.

import { RpcError } from '../client.ts';
import { MockObjects } from './objects.ts';
import { ErrorCode, type AICounts, type AICountsAdjustParams, type AIStatsParams, type CountGroup, type AIStatsPoint, type AIStatsResult } from '../types.ts';

const HOUR = 3600e3;
const MAX_RANGE = 400 * 24 * HOUR;

/** Base objects per hour of each class on one camera. */
const BASE: Record<string, number> = { motorbike: 120, car: 30, person: 40, truck: 4, bus: 1, bicycle: 6 };

function hash(s: string): number {
  let h = 2166136261;
  for (let i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 16777619);
  return (h >>> 0) / 4294967296;
}

/** 0.05 at night, peaks around 07:30 and 17:00 local time. */
function rush(localHour: number): number {
  const peak = (c: number, w: number) => Math.exp(-((localHour - c) ** 2) / (2 * w * w));
  return 0.05 + 0.9 * peak(7.5, 1.2) + 1.1 * peak(17, 1.5) + 0.35 * peak(12, 2.5);
}

export class MockStats {
  /** The clock; tests may replace it. */
  now = () => Date.now();

  /** People and vehicles with colours (ai.objects.list), on the same clock. */
  readonly objects: MockObjects;

  constructor(private o: { channelOk: (deviceId: string, channel: number) => boolean }) {
    this.objects = new MockObjects(o);
    this.objects.now = () => this.now();
  }

  readonly handlers: Record<string, (p: any) => unknown> = {
    'ai.stats': (p: AIStatsParams) => this.stats(p),
    'ai.counts.adjust': (p: AICountsAdjustParams) => this.adjust(p),
    'ai.objects.list': (p) => this.objects.list(p),
  };

  private adjustments(p: AIStatsParams, from: number, to: number): AIStatsResult['adjust'] {
    const keys = new Set(p.channels.map((c) => `${c.deviceId}:${c.channel}`));
    let out: AIStatsResult['adjust'];
    for (const a of this.adjusted) {
      if (!keys.has(a.key) || a.at < from || a.at > to) continue;
      out ??= {};
      const g = (out[a.group] ??= { in: 0, out: 0, pass: 0 });
      g.in += a.in;
      g.out += a.out;
    }
    return out;
  }

  /** Corrections by hand, per camera. */
  private adjusted: { key: string; at: number; group: CountGroup; in: number; out: number }[] = [];

  adjust(p: AICountsAdjustParams): Record<string, never> {
    if (!this.o.channelOk(p.deviceId, p.channel)) throw new RpcError(ErrorCode.NotFound, 'Camera not found');
    const key = `${p.deviceId}:${p.channel}`;
    const from = Date.parse(p.from);
    if (p.clear) {
      this.adjusted = this.adjusted.filter((a) => a.key !== key || a.at < from);
      return {};
    }
    const now = this.now();
    const s = this.stats({ channels: [{ deviceId: p.deviceId, channel: p.channel }], from: p.from, to: new Date(now + 1000).toISOString(), utcOffsetMin: -new Date().getTimezoneOffset() });
    for (const group of ['vehicle', 'person'] as const) {
      const want = p[group];
      if (!want) continue;
      if (want.in < 0 || want.out < 0) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
      let haveIn = s.adjust?.[group]?.in ?? 0;
      let haveOut = s.adjust?.[group]?.out ?? 0;
      for (const [cls, c] of Object.entries(s.totals)) {
        if ((cls === 'person') !== (group === 'person')) continue;
        haveIn += c.in;
        haveOut += c.out;
      }
      this.adjusted.push({ key, at: now, group, in: want.in - haveIn, out: want.out - haveOut });
    }
    return {};
  }

  stats(p: AIStatsParams): AIStatsResult {
    const from = Date.parse(p?.from);
    const to = Math.min(Date.parse(p?.to), this.now());
    const bucket = p?.bucket ?? 'hour';
    const off = p?.utcOffsetMin ?? 0;
    if (!p?.channels?.length || p.channels.length > 64 || !(Date.parse(p.to) > from) || Date.parse(p.to) - from > MAX_RANGE || (bucket !== 'hour' && bucket !== 'day') || Math.abs(off) > 840) {
      throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
    }
    for (const c of p.channels) {
      if (!this.o.channelOk(c.deviceId, c.channel)) throw new RpcError(ErrorCode.NotFound, 'Camera not found');
    }
    const want = p.classes?.map((c) => (c === 'motorcycle' ? 'motorbike' : c));
    const classes = Object.keys(BASE).filter((c) => !want?.length || want.includes(c));
    const buckets = new Map<string, AIStatsPoint>();
    const totals: Record<string, AICounts> = {};
    for (let h = Math.floor(from / HOUR) * HOUR; h < to; h += HOUR) {
      const localHour = new Date(h + off * 60e3).getUTCHours();
      const t = bucket === 'day' ? Math.floor((h + off * 60e3) / (24 * HOUR)) * 24 * HOUR - off * 60e3 : h;
      for (const c of p.channels) {
        for (const cls of classes) {
          const r = hash(`${c.deviceId}:${c.channel}:${cls}:${h}`);
          const n = Math.round(BASE[cls] * rush(localHour) * (0.7 + 0.6 * r));
          if (n === 0) continue;
          // Mornings bring more in, afternoons more out.
          const inShare = localHour < 12 ? 0.55 : 0.3;
          const add: AICounts = { in: Math.round(n * inShare), out: Math.round(n * (0.85 - inShare)), pass: 0 };
          add.pass = n - add.in - add.out;
          const key = `${t}|${cls}`;
          const pt = buckets.get(key) ?? { t: new Date(t).toISOString(), class: cls, in: 0, out: 0, pass: 0 };
          const tot = totals[cls] ?? { in: 0, out: 0, pass: 0 };
          for (const k of ['in', 'out', 'pass'] as const) {
            pt[k] += add[k];
            tot[k] += add[k];
          }
          buckets.set(key, pt);
          totals[cls] = tot;
        }
      }
    }
    const series = [...buckets.values()].sort((a, b) => a.t.localeCompare(b.t) || a.class.localeCompare(b.class));
    return { series, totals, adjust: this.adjustments(p, from, to) };
  }
}
