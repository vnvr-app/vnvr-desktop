// Pure helpers for the Events page: filtering, live merging and labels.

import type { DeviceEvent, EventKind } from '../core/types.ts';
import { dayStart, DAY_MS } from './timeline.ts';

/** What the Events page shows. Empty fields do not filter. */
export interface EventFilter {
  deviceId: string;
  /** 0: every channel. */
  channel: number;
  kind: EventKind | '';
  /** Local day, YYYY-MM-DD. */
  date: string;
}

/** Events of one local day are those that started in [from, to). */
export function dayRange(date: string): { from: number; to: number } {
  const from = dayStart(date);
  // Through the next local midnight: a DST day is 23 or 25 hours long.
  const next = new Date(from + DAY_MS + 3 * 3600e3);
  next.setHours(0, 0, 0, 0);
  return { from, to: next.getTime() };
}

export function matches(e: DeviceEvent, f: EventFilter): boolean {
  if (f.deviceId && e.deviceId !== f.deviceId) return false;
  if (f.deviceId && f.channel && e.channel !== f.channel) return false;
  if (f.kind && e.kind !== f.kind) return false;
  const { from, to } = dayRange(f.date);
  const at = Date.parse(e.start);
  return at >= from && at < to;
}

const newestFirst = (a: DeviceEvent, b: DeviceEvent) => Date.parse(b.start) - Date.parse(a.start) || b.id - a.id;

/**
 * Adds an event that arrived live, or replaces the stored one with the same id
 * (the core sends an event again when it ends). Keeps newest first and at most
 * `limit` events. Returns a new array.
 */
export function mergeEvent(list: readonly DeviceEvent[], e: DeviceEvent, limit = Infinity): DeviceEvent[] {
  const i = list.findIndex((x) => x.id === e.id);
  const out = i >= 0 ? list.map((x, j) => (j === i ? e : x)) : [...list, e];
  out.sort(newestFirst);
  return out.length > limit ? out.slice(0, limit) : out;
}

/** Length of an ended event in whole seconds; null while it goes on. */
export function durationSec(e: DeviceEvent): number | null {
  if (!e.end) return null;
  return Math.max(0, Math.round((Date.parse(e.end) - Date.parse(e.start)) / 1000));
}

/** "45 s", "2 min 5 s", "1 h 3 min": short and language-neutral units. */
export function formatDuration(sec: number): string {
  if (sec < 60) return `${sec} s`;
  const m = Math.floor(sec / 60);
  if (m < 60) return sec % 60 ? `${m} min ${sec % 60} s` : `${m} min`;
  const h = Math.floor(m / 60);
  return m % 60 ? `${h} h ${m % 60} min` : `${h} h`;
}

/** Badge style per kind; the word always goes with the colour. */
export const KIND_TONE: Record<EventKind, '' | 'brand' | 'warn' | 'danger'> = {
  motion: 'brand',
  line: 'warn',
  intrusion: 'danger',
  videoloss: 'danger',
  tamper: 'warn',
  person: 'danger',
  vehicle: 'brand',
  other: '',
  violation: 'danger',
};

/** What an event is about, for telling rows apart at a glance. */
export type EventGroup = 'known' | 'person' | 'vehicle' | 'violation' | 'security' | 'camera' | 'other';
export const EVENT_GROUPS: readonly EventGroup[] = ['known', 'person', 'vehicle', 'violation', 'security', 'camera', 'other'];

export function eventGroup(e: DeviceEvent): EventGroup {
  if (e.people?.length) return 'known';
  switch (e.kind) {
    case 'person':
    case 'vehicle':
    case 'violation':
      return e.kind;
    case 'line':
    case 'intrusion':
      return 'security';
    case 'videoloss':
    case 'tamper':
      return 'camera';
    default:
      return 'other';
  }
}
