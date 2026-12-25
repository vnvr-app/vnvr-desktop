// Pure helpers for the AI page's Counting overview:
// the time ranges, the class groups the tiles show, filling empty buckets of
// ai.stats and the change against the period before. No DOM.

import type { AICounts, AIStatsResult } from '../core/types.ts';

export type RangeId = 'today' | 'yesterday' | '7d' | '30d';
export const RANGES: RangeId[] = ['today', 'yesterday', '7d', '30d'];

export interface Range {
  from: Date;
  to: Date;
  bucket: 'hour' | 'day';
  /** The same length just before, for the change. */
  prevFrom: Date;
  prevTo: Date;
}

const DAY = 24 * 3600e3;

function midnight(d: Date): Date {
  const m = new Date(d);
  m.setHours(0, 0, 0, 0);
  return m;
}

function addDays(d: Date, n: number): Date {
  const x = new Date(d);
  x.setDate(x.getDate() + n);
  return x;
}

/** The range of a choice in the viewer's time zone. Today ends at now, and is compared with yesterday up to the same time. */
export function rangeOf(id: RangeId, now: Date): Range {
  const today = midnight(now);
  switch (id) {
    case 'today':
      return { from: today, to: now, bucket: 'hour', prevFrom: addDays(today, -1), prevTo: new Date(now.getTime() - DAY) };
    case 'yesterday': {
      const y = addDays(today, -1);
      return { from: y, to: today, bucket: 'hour', prevFrom: addDays(y, -1), prevTo: y };
    }
    case '7d':
    case '30d': {
      const n = id === '7d' ? 7 : 30;
      const from = addDays(today, -(n - 1));
      return { from, to: now, bucket: 'day', prevFrom: addDays(from, -n), prevTo: from };
    }
  }
}

/** What the tiles show; "motorcycle" is stored as "motorbike". */
export interface Group {
  id: string;
  classes: string[];
}
export const GROUPS: Group[] = [
  { id: 'motorbike', classes: ['motorbike'] },
  { id: 'car', classes: ['car'] },
  { id: 'person', classes: ['person'] },
  { id: 'heavy', classes: ['truck', 'bus'] },
  { id: 'bicycle', classes: ['bicycle'] },
];
/** Every vehicle, for the chart's default. */
export const VEHICLES: Group = { id: 'vehicles', classes: ['motorbike', 'car', 'truck', 'bus', 'bicycle'] };

const zero = (): AICounts => ({ in: 0, out: 0, pass: 0 });

/** The counts of some classes added up. */
export function sumClasses(totals: Record<string, AICounts> | undefined, classes: readonly string[]): AICounts {
  const s = zero();
  for (const c of classes) {
    const v = totals?.[c];
    if (!v) continue;
    s.in += v.in;
    s.out += v.out;
    s.pass += v.pass;
  }
  return s;
}

/** People or vehicles that crossed a line (in + out). Pass is shown apart: it crossed no line. */
export const crossed = (c: AICounts) => c.in + c.out;

/** Change in percent from prev to cur, or null when there is nothing to compare with. */
export function change(cur: number, prev: number): number | null {
  if (prev <= 0) return null;
  return Math.round(((cur - prev) / prev) * 100);
}

export interface Bar {
  t: Date;
  in: number;
  out: number;
}

/** One bar per bucket from from to to, empty buckets included, for the given classes. */
export function bars(res: AIStatsResult | null, classes: readonly string[], r: Pick<Range, 'from' | 'to' | 'bucket'>): Bar[] {
  const out: Bar[] = [];
  const at = new Map<number, Bar>();
  let t = new Date(r.from);
  while (t < r.to) {
    const b = { t, in: 0, out: 0 };
    out.push(b);
    at.set(t.getTime(), b);
    t = r.bucket === 'day' ? addDays(t, 1) : new Date(t.getTime() + 3600e3);
  }
  for (const p of res?.series ?? []) {
    if (!classes.includes(p.class)) continue;
    const b = at.get(Date.parse(p.t));
    if (!b) continue;
    b.in += p.in;
    b.out += p.out;
  }
  return out;
}

/** A round top for the y axis and 4 ticks under it. */
export function axis(max: number): { top: number; ticks: number[] } {
  if (max <= 0) return { top: 4, ticks: [1, 2, 3, 4] };
  const raw = max / 4;
  const p = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 2.5, 5, 10].map((m) => m * p).find((s) => s >= raw) ?? 10 * p;
  return { top: step * 4, ticks: [1, 2, 3, 4].map((i) => step * i) };
}

/** -new Date().getTimezoneOffset(): day buckets on the viewer's midnight. */
export const utcOffsetMin = (d = new Date()) => -d.getTimezoneOffset();

/** counts with a correction made by hand (never below zero). */
export function adjusted(c: AICounts, a: AICounts | undefined): AICounts {
  return a ? { in: Math.max(0, c.in + a.in), out: Math.max(0, c.out + a.out), pass: c.pass } : c;
}
