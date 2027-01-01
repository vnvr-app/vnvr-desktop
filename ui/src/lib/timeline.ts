// Pure helpers for the 24-hour playback timeline.

import type { Recording } from '../core/types.ts';

export const DAY_MS = 24 * 3600e3;

/** Local midnight of a YYYY-MM-DD date, in ms. */
export function dayStart(date: string): number {
  const [y, m, d] = date.split('-').map(Number);
  return new Date(y, m - 1, d).getTime();
}

/** YYYY-MM-DD of a local time. */
export function dateOf(ms: number): string {
  const d = new Date(ms);
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

export function addDays(date: string, n: number): string {
  const d = new Date(dayStart(date));
  d.setDate(d.getDate() + n);
  return dateOf(d.getTime());
}

export interface Span {
  /** Fraction of the day, 0..1. */
  left: number;
  width: number;
  event: boolean;
}

/** Recordings as fractions of the window [start, start + len). */
export function spans(recs: readonly Recording[], start: number, len = DAY_MS): Span[] {
  const out: Span[] = [];
  for (const r of recs) {
    const s = Math.max(Date.parse(r.start), start);
    const e = Math.min(Date.parse(r.end), start + len);
    if (e <= s) continue;
    out.push({ left: (s - start) / len, width: (e - s) / len, event: r.event });
  }
  return out;
}

/** Shortest window the timeline zooms to: 5 minutes. */
export const MIN_VIEW_MS = 5 * 60e3;

export interface View {
  start: number;
  len: number;
}

/** Keeps a window inside the day [day, day + DAY_MS) and within zoom limits. */
export function clampView(v: View, day: number): View {
  const len = Math.min(DAY_MS, Math.max(MIN_VIEW_MS, v.len));
  const start = Math.min(day + DAY_MS - len, Math.max(day, v.start));
  return { start, len };
}

/** Zooms by `factor` (<1 zooms in) keeping the instant at fraction `at` in place. */
export function zoomView(v: View, factor: number, at: number, day: number): View {
  const len = Math.min(DAY_MS, Math.max(MIN_VIEW_MS, v.len * factor));
  const pivot = v.start + at * v.len;
  return clampView({ start: pivot - at * len, len }, day);
}

const STEPS = [60e3, 2 * 60e3, 5 * 60e3, 10 * 60e3, 15 * 60e3, 30 * 60e3, 3600e3, 2 * 3600e3, 3 * 3600e3];

/** Tick times (local, aligned) for a window, about `count` of them. */
export function ticks(v: View, count = 12): number[] {
  const step = STEPS.find((s) => v.len / s <= count) ?? STEPS[STEPS.length - 1];
  const tz = new Date(v.start).getTimezoneOffset() * 60e3;
  const first = Math.ceil((v.start - tz) / step) * step + tz;
  const out: number[] = [];
  for (let t = first; t <= v.start + v.len; t += step) out.push(t);
  return out;
}

/**
 * Where to start playing when the user picks `at`: inside a recording, that
 * instant; in a gap, the start of the next recording; after the last one, null.
 */
export function seekTarget(recs: readonly Recording[], at: number): number | null {
  for (const r of recs) {
    const s = Date.parse(r.start);
    const e = Date.parse(r.end);
    if (at < s) return s;
    if (at < e) return at;
  }
  return null;
}

/** A shorter gap than this between recordings plays through. */
const JOIN_MS = 2500;

/**
 * Where to go on when a replay that began at `from` stopped at about `at`:
 * the start of the next recording, `at` itself when it broke off before the
 * recording's end, or null at the end of the last one. recs in time order.
 */
export function afterStop(recs: readonly Recording[], from: number, at: number): number | null {
  let end = from;
  for (const r of recs) {
    const s = Date.parse(r.start);
    if (s <= end + JOIN_MS) end = Math.max(end, Date.parse(r.end));
    else return at < end - 10_000 ? at : s;
  }
  return at < end - 10_000 ? at : null;
}

/** HH:MM of a local time. */
export function hhmm(ms: number): string {
  const d = new Date(ms);
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
}

/** HH:MM:SS of a local time. */
export function clock(ms: number): string {
  const d = new Date(ms);
  const p = (n: number) => String(n).padStart(2, '0');
  return `${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
}
