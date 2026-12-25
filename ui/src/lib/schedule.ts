// Pure helpers for the weekly recording schedule (recording.settings.*):
// 168 cells, Monday 00:00 first, one per hour of the computer's local time.

import type { LocalRecordingSettings } from '../core/types.ts';

/** '-' off, 'c' continuous, 'e' events only. */
export type Cell = '-' | 'c' | 'e';

export const DAYS = 7;
export const HOURS = 24;
export const WEEK = DAYS * HOURS;

export const MAX_PRE_SECONDS = 30;
export const MAX_POST_SECONDS = 120;

/** A whole week of one cell. */
export function fill(cell: Cell): string {
  return cell.repeat(WEEK);
}

/** A valid schedule, or a continuous week for anything else. */
export function normalize(s: string | undefined): string {
  return s && s.length === WEEK && /^[-ce]+$/.test(s) ? s : fill('c');
}

export function cellAt(s: string, day: number, hour: number): Cell {
  return s[day * HOURS + hour] as Cell;
}

/** Paints the rectangle between two cells (any corner order). */
export function paint(s: string, a: { day: number; hour: number }, b: { day: number; hour: number }, cell: Cell): string {
  const out = normalize(s).split('');
  const [d0, d1] = [Math.min(a.day, b.day), Math.max(a.day, b.day)];
  const [h0, h1] = [Math.min(a.hour, b.hour), Math.max(a.hour, b.hour)];
  for (let d = d0; d <= d1; d++) for (let h = h0; h <= h1; h++) out[d * HOURS + h] = cell;
  return out.join('');
}

/** Builds a week from a function of (day 0 = Monday, hour). */
export function build(f: (day: number, hour: number) => Cell): string {
  let s = '';
  for (let d = 0; d < DAYS; d++) for (let h = 0; h < HOURS; h++) s += f(d, h);
  return s;
}

const working = (d: number, h: number) => d < 5 && h >= 8 && h < 18;

export type Preset = 'always' | 'working' | 'offHours';

export const PRESETS: Record<Preset, string> = {
  always: fill('c'),
  /** Monday to Friday 08:00–18:00. */
  working: build((d, h) => (working(d, h) ? 'c' : '-')),
  /** Nights and weekends: outside Monday to Friday 08:00–18:00. */
  offHours: build((d, h) => (working(d, h) ? '-' : 'c')),
};

/** Hours a week of each kind. */
export function counts(s: string): Record<Cell, number> {
  const out: Record<Cell, number> = { '-': 0, c: 0, e: 0 };
  for (const ch of normalize(s)) out[ch as Cell]++;
  return out;
}

/** Whether event settings matter for these settings. */
export function usesEvents(r: Pick<LocalRecordingSettings, 'mode' | 'schedule'>): boolean {
  return r.mode === 'events' || (r.mode === 'schedule' && normalize(r.schedule).includes('e'));
}

/** Whole seconds clamped to [0, max], or null for text that is not a number. */
export function seconds(v: string | number, max: number): number | null {
  const n = typeof v === 'number' ? v : Number(String(v).trim());
  if (String(v).trim() === '' || !Number.isFinite(n)) return null;
  return Math.min(max, Math.max(0, Math.round(n)));
}

/** Short weekday names, Monday first, in the user's language. */
export function dayNames(locale?: string): string[] {
  const f = new Intl.DateTimeFormat(locale, { weekday: 'short' });
  // 2026-12-14 is a Monday.
  return Array.from({ length: DAYS }, (_, i) => f.format(new Date(2026, 11, 14 + i)));
}
