// Pure helpers for per-camera alert rules.
// A rule has one part per scope: "camera" (the camera's or recorder's own
// events: tampering, video loss, motion…) and "ai" (VNVR's AI: people,
// vehicles, by zone). Each part is looked up on its own: the camera's part,
// else the recorder's. No DOM; translated words only in ruleProblems.

import { t } from './i18n.svelte.ts';
import type { AlertPart, AlertResult, AlertScope, DeviceEvent, EventKind, StoredAlertRule } from '../core/types.ts';

export const DEVICE_CHANNEL = 0;
export const DEFAULT_ALERT_COOLDOWN = 60;
export const MAX_ALERT_COOLDOWN = 86400;
export const WEEK_HOURS = 168;
export const ALERT_COOLDOWNS = [30, 60, 120, 300, 600, 1800] as const;
export const SCOPES: readonly AlertScope[] = ['camera', 'ai'];
/** Kinds offered for each scope, in the order the checkboxes show them. */
export const SCOPE_KINDS: Record<AlertScope, readonly EventKind[]> = {
  camera: ['videoloss', 'tamper', 'motion', 'line', 'intrusion', 'person', 'vehicle', 'other'],
  ai: ['person', 'vehicle', 'violation'],
};

/** A new part: on, the scope's usual kinds, always. */
export function defaultPart(scope: AlertScope): AlertPart {
  return { enabled: true, kinds: scope === 'ai' ? ['person'] : ['videoloss', 'tamper'], zones: [], schedule: '', cooldownSec: DEFAULT_ALERT_COOLDOWN };
}

/** The scope an event is checked in: VNVR AI events → ai, everything else → camera. */
export function eventScope(e: Pick<DeviceEvent, 'source'>): AlertScope {
  return e.source === 'ai' ? 'ai' : 'camera';
}

export type RuleOrigin = 'channel' | 'device' | 'none';

/** A stored part of one scope at exactly (device, channel), or undefined. */
export function ownPart(rules: readonly StoredAlertRule[], deviceId: string, channel: number, scope: AlertScope): AlertPart | undefined {
  return rules.find((r) => r.deviceId === deviceId && r.channel === channel)?.rule[scope];
}

/** The part in force for a channel and scope: its own, else the recorder default. */
export function partFor(rules: readonly StoredAlertRule[], deviceId: string, channel: number, scope: AlertScope): { part: AlertPart | null; from: RuleOrigin } {
  const own = ownPart(rules, deviceId, channel, scope);
  if (own) return { part: own, from: channel === DEVICE_CHANNEL ? 'device' : 'channel' };
  const dev = ownPart(rules, deviceId, DEVICE_CHANNEL, scope);
  return dev ? { part: dev, from: 'device' } : { part: null, from: 'none' };
}

/** Whether a channel alerts in a scope (some part in force and on). */
export function alerts(rules: readonly StoredAlertRule[], deviceId: string, channel: number, scope: AlertScope): boolean {
  return !!partFor(rules, deviceId, channel, scope).part?.enabled;
}

/** Whether a channel alerts in any scope. */
export function alertsAny(rules: readonly StoredAlertRule[], deviceId: string, channel: number): boolean {
  return SCOPES.some((s) => alerts(rules, deviceId, channel, s));
}

/** Monday 00:00 = 0, like the recording schedule, in the computer's local time. */
export function scheduleSlot(d: Date): number {
  return ((d.getDay() + 6) % 7) * 24 + d.getHours();
}

const STALE_MS = 5 * 60_000;

/** A part's own checks, in the core's order: '' when it passes. */
export function matchPart(r: AlertPart, e: Pick<DeviceEvent, 'kind' | 'source' | 'start'> & { zones?: string[] }, now: Date): Exclude<AlertResult, 'sent' | 'no-rule' | 'cooldown' | 'no-provider' | 'quiet'> | '' {
  if (!r.enabled) return 'rule-off';
  if (!r.kinds.includes(e.kind)) return 'kind';
  if (eventScope(e) === 'ai' && r.zones?.length && !(e.zones ?? []).some((z) => r.zones!.includes(z))) return 'zone';
  if (r.schedule && r.schedule[scheduleSlot(now)] !== 'a') return 'schedule';
  if (e.start && now.getTime() - new Date(e.start).getTime() > STALE_MS) return 'stale';
  return '';
}

/** A valid rule schedule ('' or 168 of 'a' / '-'). */
export function validSchedule(s: string | undefined): boolean {
  return !s || (s.length === WEEK_HOURS && /^[a-]+$/.test(s));
}

/** The rule schedule as recording-schedule cells, to reuse the week grid: 'a' → 'c'. */
export function scheduleToCells(s: string | undefined): string {
  return validSchedule(s) && s ? s.replace(/a/g, 'c') : 'c'.repeat(WEEK_HOURS);
}

/** Back from the grid; a full week is stored as '' (always). */
export function cellsToSchedule(cells: string): string {
  const s = cells.replace(/[ce]/g, 'a');
  return /^a+$/.test(s) ? '' : s;
}

/** Hours a week the rule may alert. */
export function scheduleHours(s: string | undefined): number {
  return s ? [...s].filter((c) => c === 'a').length : WEEK_HOURS;
}

/** Cleans a part before saving: kinds of the scope in order, zones only on an AI channel part, cooldown default. */
export function normalizePart(r: AlertPart, scope: AlertScope, channel: number): AlertPart {
  const out: AlertPart = {
    enabled: r.enabled,
    kinds: SCOPE_KINDS[scope].filter((k) => r.kinds.includes(k)),
    cooldownSec: r.cooldownSec > 0 ? Math.min(MAX_ALERT_COOLDOWN, Math.round(r.cooldownSec)) : DEFAULT_ALERT_COOLDOWN,
  };
  const zones = scope === 'ai' && channel !== DEVICE_CHANNEL ? [...new Set(r.zones ?? [])] : [];
  if (zones.length) out.zones = zones;
  if (r.schedule && validSchedule(r.schedule) && !/^a+$/.test(r.schedule)) out.schedule = r.schedule;
  return out;
}

/** Problems that stop saving, translated. */
export function partProblems(r: AlertPart): string[] {
  const out: string[] = [];
  if (r.enabled && !r.kinds.length) out.push(t('Choose at least one kind of event.'));
  if (r.enabled && r.schedule && scheduleHours(r.schedule) === 0) out.push(t('The schedule has no hour to alert in.'));
  return out;
}

/** Whether the AI alerts of a channel include one kind. */
export function alertsKind(part: AlertPart | null, kind: EventKind): boolean {
  return !!part?.enabled && part.kinds.includes(kind);
}

/**
 * The AI part with one kind switched on or off; the rest of it (zones,
 * schedule, cooldown) stays. A part that was off comes back with this kind only.
 */
export function withKind(part: AlertPart | null, kind: EventKind, on: boolean): AlertPart {
  const base = part ?? defaultPart('ai');
  const had = part?.enabled ? part.kinds : [];
  const kinds = on ? [...had.filter((k) => k !== kind), kind] : had.filter((k) => k !== kind);
  return { ...base, enabled: kinds.length > 0, kinds };
}
