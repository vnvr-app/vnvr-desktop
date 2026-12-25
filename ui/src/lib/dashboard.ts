// Pure helpers for the Monitoring overview: its sections, the passes of gates
// (one row per entry and per exit) and table sorting. No DOM.

import type { AIModule, Visit } from '../core/types.ts';

export type SectionId = 'vehicles' | 'counting' | 'people' | 'detections' | 'violations' | 'camera';
export const SECTIONS: readonly SectionId[] = ['vehicles', 'counting', 'people', 'detections', 'violations', 'camera'];

/** Whether a section's monitoring is switched off (camera events never are). */
export function switchedOff(s: SectionId, off: readonly AIModule[]): boolean {
  if (s === 'camera') return false;
  if (s === 'detections') return off.includes('person') && off.includes('vehicle');
  const module: AIModule = s === 'vehicles' ? 'visits' : s === 'counting' ? 'count' : s === 'violations' ? 'rules' : 'people';
  return off.includes(module);
}

/** The hidden sections as saved; anything unreadable hides nothing. */
export function parseHidden(saved: string | null): SectionId[] {
  try {
    const v: unknown = JSON.parse(saved ?? '[]');
    return Array.isArray(v) ? SECTIONS.filter((s) => v.includes(s)) : [];
  } catch {
    return [];
  }
}

export interface Pass {
  key: string;
  visit: Visit;
  gate: string;
  dir: 'in' | 'out';
  at: number;
  deviceId: string;
  channel: number;
}

/** Every entry and exit of the visits that happened in [from, to). */
export function passes(visits: readonly Visit[], gateName: (id: string) => string, from: number, to: number): Pass[] {
  const out: Pass[] = [];
  for (const v of visits) {
    for (const dir of ['in', 'out'] as const) {
      const iso = dir === 'in' ? v.inAt : v.outAt;
      if (!iso) continue;
      const at = Date.parse(iso);
      if (at < from || at >= to) continue;
      out.push({
        key: `${v.id}:${dir}`,
        visit: v,
        gate: gateName(v.gateId),
        dir,
        at,
        deviceId: (dir === 'in' ? v.inDevice : v.outDevice) ?? '',
        channel: (dir === 'in' ? v.inChannel : v.outChannel) ?? 0,
      });
    }
  }
  return out.sort((a, b) => b.at - a.at);
}

export type SortValue = string | number;

/** Rows ordered by a value; numbers as numbers, words by the language's order. */
export function sortRows<T>(rows: readonly T[], value: (row: T) => SortValue, desc: boolean, locale?: string): T[] {
  const words = new Intl.Collator(locale, { numeric: true, sensitivity: 'base' });
  const sign = desc ? -1 : 1;
  return [...rows].sort((a, b) => {
    const x = value(a);
    const y = value(b);
    return sign * (typeof x === 'number' && typeof y === 'number' ? x - y : words.compare(String(x), String(y)));
  });
}
