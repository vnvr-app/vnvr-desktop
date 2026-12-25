// Pure helpers for the AI page and the mock core (no i18n, no DOM).
// Rules come from docs/reference/ai-detectors.md.

import type { AIChannelState, AIChannelSwitch, AIStatus, Device, DeviceEvent, EventKind } from '../core/types.ts';

/** The classes VNVR knows; any other valid name is a custom class (kind "other"). */
export const STANDARD_CLASSES = ['person', 'bicycle', 'car', 'motorcycle', 'bus', 'truck'] as const;

/** A custom class name: lower case, [a-z0-9_-], at most 32 characters. */
export function validClassName(s: string): boolean {
  return /^[a-z0-9_-]{1,32}$/.test(s);
}

/** "no-helmet" -> "No helmet". */
export function humanizeClass(raw: string): string {
  const s = raw.replace(/[-_]+/g, ' ').trim();
  return s ? s[0].toUpperCase() + s.slice(1) : raw;
}

/** Loopback or a private LAN address: the only hosts a plugin may use. */
export function isLanHost(host: string): boolean {
  const h = host.toLowerCase().replace(/^\[|\]$/g, '');
  if (!h) return false;
  if (h === 'localhost' || h.endsWith('.local') || h === '::1') return true;
  const v4 = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(h);
  if (v4) {
    const [a, b] = [Number(v4[1]), Number(v4[2])];
    if ([1, 2, 3, 4].some((i) => Number(v4[i]) > 255)) return false;
    return a === 127 || a === 10 || (a === 172 && b >= 16 && b <= 31) || (a === 192 && b === 168);
  }
  // fc00::/7 unique local addresses.
  if (h.includes(':')) return /^f[cd][0-9a-f]{0,2}:/.test(h);
  return false;
}

/** An http(s) URL whose host is on this computer or the local network. */
export function isLanUrl(url: string): boolean {
  try {
    const u = new URL(url.trim());
    return (u.protocol === 'http:' || u.protocol === 'https:') && isLanHost(u.hostname);
  } catch {
    return false;
  }
}

export interface ClassRow {
  label: string;
  cls: string;
}
export type ClassMapResult = { map: Record<string, string>; bad?: undefined } | { map?: undefined; bad: { row: number; field: 'label' | 'class' } };

/**
 * The plugin's label -> VNVR class map from the dialog rows. Empty rows are
 * skipped; a row with only one side, a bad class name or a repeated label is
 * reported with its index.
 */
export function classMap(rows: readonly ClassRow[]): ClassMapResult {
  const map: Record<string, string> = {};
  for (const [row, r] of rows.entries()) {
    const label = r.label.trim();
    const cls = r.cls.trim().toLowerCase();
    if (!label && !cls) continue;
    if (!label || label in map) return { bad: { row, field: 'label' } };
    if (!validClassName(cls)) return { bad: { row, field: 'class' } };
    map[label] = cls;
  }
  return { map };
}

export const channelKey = (deviceId: string, channel: number) => `${deviceId}:${channel}`;

/** The status entries by channel key. */
export function channelIndex(s: AIStatus | null): Map<string, AIChannelState> {
  return new Map((s?.channels ?? []).map((c) => [channelKey(c.deviceId, c.channel), c]));
}

export function enabledCount(s: AIStatus | null): number {
  return (s?.channels ?? []).filter((c) => c.enabled).length;
}

/** More channels are on than this computer is expected to handle (warn, never block). */
export function overRecommended(s: AIStatus | null): boolean {
  return !!s && s.recommendedMax > 0 && enabledCount(s) > s.recommendedMax;
}

/**
 * The switches that turn a whole device on (its online channels that are off)
 * or off (its channels that are on).
 */
export function deviceSwitches(d: Device, on: boolean, s: AIStatus | null): AIChannelSwitch[] {
  const idx = channelIndex(s);
  return d.channels
    .filter((c) => {
      const enabled = !!idx.get(channelKey(d.id, c.index))?.enabled;
      return on ? c.online && !enabled : enabled;
    })
    .map((c) => ({ deviceId: d.id, channel: c.index, enabled: on }));
}

/** Recent detections filter of the AI page. */
export type DetectionFilter = 'all' | 'person' | 'vehicle' | 'other';
export function filterKind(f: DetectionFilter): EventKind | undefined {
  return f === 'all' ? undefined : f;
}
export function matchesDetection(e: DeviceEvent, f: DetectionFilter): boolean {
  return e.source === 'ai' && (f === 'all' || e.kind === f);
}

/** "1.2 GB", "58 MB", "640 KB". */
export function formatBytes(n: number): string {
  if (n >= 1e9) return `${(n / 1e9).toFixed(1)} GB`;
  if (n >= 1e6) return `${Math.round(n / 1e6)} MB`;
  return `${Math.max(1, Math.round(n / 1e3))} KB`;
}
