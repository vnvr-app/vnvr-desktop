// Pure helpers for AI rules and violations: smart
// defaults for a new rule, checks the core makes, schedule presets, and the
// words the editor and the review list show. The form is built from the
// table of types (ai.rules.types), so a new type needs only its strings here.

import type { AIRule, AIRuleParam, AIRuleType, AIViolation, Zone } from '../core/types.ts';
import { displayPlate } from './plates.ts';
import { t } from './i18n.svelte.ts';
import { areasOf, linesOf } from './zones.ts';
import { classLabel, ruleTypeLabel } from './event-labels.ts';

export { ruleTypeLabel };

/** Rules per channel (the core refuses more). */
export const MAX_RULES = 16;
export const MAX_RULE_NAME = 40;
const WEEK = 168;

/** Zones a type can point at. */
export function zonesFor(type: Pick<AIRuleType, 'zone'>, zones: readonly Zone[]): Zone[] {
  return type.zone === 'line' ? linesOf(zones) : areasOf(zones);
}

/** r1, r2…: the first id not taken. */
export function newRuleId(rules: readonly AIRule[]): string {
  for (let i = 1; ; i++) {
    const id = `r${i}`;
    if (!rules.some((r) => r.id === id)) return id;
  }
}

/** The type's default parameters. */
export function defaultParams(type: AIRuleType): Record<string, number | string> {
  const out: Record<string, number | string> = {};
  for (const p of type.params) out[p.name] = p.kind === 'enum' ? (p.defaultStr ?? p.options?.[0] ?? '') : (p.default ?? p.min ?? 0);
  return out;
}

/**
 * A new rule of type with its defaults: the first zone of the right kind not
 * yet used by a rule of the same type (else the first one), the type's
 * classes and parameters, always on.
 */
export function newRule(type: AIRuleType, zones: readonly Zone[], rules: readonly AIRule[]): AIRule {
  const fit = zonesFor(type, zones);
  const unused = fit.find((z) => !rules.some((r) => r.type === type.type && r.zones[0] === z.id));
  const zone = unused ?? fit[0];
  return {
    id: newRuleId(rules),
    type: type.type,
    zones: zone ? [zone.id] : [],
    classes: [...type.classes],
    params: defaultParams(type),
    schedule: '',
    enabled: true,
  };
}

/** Moves a rule to another type: the zone stays if it fits, parameters and classes take the new defaults. */
export function changeType(rule: AIRule, type: AIRuleType, zones: readonly Zone[], rules: readonly AIRule[]): AIRule {
  const fresh = newRule(type, zones, rules.filter((r) => r.id !== rule.id));
  const keep = zonesFor(type, zones).some((z) => z.id === rule.zones[0]);
  return { ...fresh, id: rule.id, name: rule.name, schedule: rule.schedule, enabled: rule.enabled, zones: keep ? rule.zones : fresh.zones };
}

/** A number parameter is inside its bounds (whole when step is 1). */
export function paramOk(p: AIRuleParam, v: unknown): boolean {
  if (p.kind === 'enum') return typeof v === 'string' && (p.options ?? []).includes(v);
  if (typeof v !== 'number' || !Number.isFinite(v)) return false;
  if (p.min !== undefined && v < p.min) return false;
  if (p.max !== undefined && v > p.max) return false;
  return p.step !== 1 || Number.isInteger(v);
}

export type RuleProblem = 'type' | 'zone' | 'classes' | 'name' | `param:${string}`;

/** What the core would refuse in a rule (empty when it is fine). */
export function ruleProblems(rule: AIRule, types: readonly AIRuleType[], zones: readonly Zone[]): RuleProblem[] {
  const type = types.find((x) => x.type === rule.type);
  if (!type || !type.ready) return ['type'];
  const out: RuleProblem[] = [];
  if (rule.zones.length !== 1 || !zonesFor(type, zones).some((z) => z.id === rule.zones[0])) out.push('zone');
  const classes = rule.classes ?? [];
  if (type.choices && classes.some((c) => !type.choices!.includes(c))) out.push('classes');
  if ((rule.name?.length ?? 0) > MAX_RULE_NAME) out.push('name');
  for (const p of type.params) {
    const v = rule.params?.[p.name];
    if (v !== undefined && !paramOk(p, v)) out.push(`param:${p.name}`);
  }
  return out;
}

/** Rules whose zone is gone after the zones changed are dropped (the core does it too). */
export function pruneRules(rules: readonly AIRule[], zones: readonly Zone[]): AIRule[] {
  return rules.filter((r) => zones.some((z) => z.id === r.zones[0]));
}

// ---- schedule presets (168 cells of 'a' on, '-' off; Monday 00:00 first) ----

export type SchedulePreset = 'always' | 'night' | 'working' | 'offHours' | 'custom';

function build(f: (day: number, hour: number) => boolean): string {
  let s = '';
  for (let d = 0; d < 7; d++) for (let h = 0; h < 24; h++) s += f(d, h) ? 'a' : '-';
  return s;
}
const working = (d: number, h: number) => d < 5 && h >= 8 && h < 18;

export const SCHEDULES: Record<Exclude<SchedulePreset, 'custom'>, string> = {
  always: '',
  /** Every day 18:00–06:00. */
  night: build((_, h) => h >= 18 || h < 6),
  /** Monday to Friday 08:00–18:00. */
  working: build(working),
  /** Outside Monday to Friday 08:00–18:00. */
  offHours: build((d, h) => !working(d, h)),
};

export function schedulePreset(s: string | undefined): SchedulePreset {
  if (!s || s === 'a'.repeat(WEEK)) return 'always';
  for (const [k, v] of Object.entries(SCHEDULES)) if (v === s) return k as SchedulePreset;
  return 'custom';
}

export function scheduleLabel(p: SchedulePreset): string {
  switch (p) {
    case 'always':
      return t('Always');
    case 'night':
      return t('Every night, 18:00–06:00');
    case 'working':
      return t('Working hours (Mon–Fri 08:00–18:00)');
    case 'offHours':
      return t('Outside working hours');
    default:
      return t('Custom hours');
  }
}

// ---- words ----

/** One line under the type: what makes a violation. */
export function ruleTypeHint(type: string): string {
  switch (type) {
    case 'line_cross':
      return t('Someone or something crosses the line in the chosen direction.');
    case 'loiter':
      return t('Someone stays in the zone longer than the time you set.');
    case 'parked':
      return t('A vehicle stands still in the zone longer than the time you set.');
    case 'crowd':
      return t('At least the number of people you set are in the zone together, for the time you set.');
    default:
      return t('Coming later: traffic rules need cameras set up for traffic.');
  }
}

export function paramLabel(name: string): string {
  switch (name) {
    case 'dir':
      return t('Direction');
    case 'seconds':
      return t('For at least (seconds)');
    case 'minutes':
      return t('For at least (minutes)');
    case 'count':
      return t('At least (people)');
    default:
      return name;
  }
}

export function dirLabel(d: string): string {
  switch (d) {
    case 'in':
      return t('In');
    case 'out':
      return t('Out');
    default:
      return t('Either way');
  }
}

/** "Loitering · Gate · 60 s" in one line. */
export function ruleSummary(rule: AIRule, zoneName: (id: string) => string): string {
  const parts = [rule.name || ruleTypeLabel(rule.type)];
  if (rule.zones[0]) parts.push(zoneName(rule.zones[0]));
  const p = rule.params ?? {};
  if (typeof p.dir === 'string') parts.push(dirLabel(p.dir));
  if (typeof p.count === 'number') parts.push(t('{count} people', { count: p.count }));
  if (typeof p.seconds === 'number') parts.push(t('{seconds} s', { seconds: p.seconds }));
  if (typeof p.minutes === 'number') parts.push(t('{minutes} min', { minutes: p.minutes }));
  if (schedulePreset(rule.schedule) !== 'always') parts.push(scheduleLabel(schedulePreset(rule.schedule)));
  return parts.join(' · ');
}

/** What the rule measured, for the review list: "Stayed 75 s", "6 people"… */
export function violationDetail(v: AIViolation): string {
  const d = v.detail ?? {};
  if (v.ruleType === 'unknown_vehicle' && typeof d.plate === 'string' && d.plate) {
    return t('Plate {plate}', { plate: displayPlate(d.plate) });
  }
  const out: string[] = [];
  if (v.class && v.ruleType !== 'crowd') out.push(classLabel(v.class));
  if (typeof d.dir === 'string') out.push(dirLabel(d.dir));
  if (typeof d.count === 'number') out.push(t('{count} people', { count: d.count }));
  if (typeof d.minutes === 'number') out.push(t('Still for {minutes} min', { minutes: d.minutes }));
  else if (typeof d.seconds === 'number') out.push(t('For {seconds} s', { seconds: d.seconds }));
  return out.join(' · ');
}

export function violationStatusLabel(s: AIViolation['status']): string {
  switch (s) {
    case 'confirmed':
      return t('Confirmed');
    case 'dismissed':
      return t('Dismissed');
    default:
      return t('To review');
  }
}

/** The outline of the object on the picture, as percentages (absent for a crowd). */
export function boxStyle(v: AIViolation): string | null {
  const b = v.detail?.box;
  if (!Array.isArray(b) || b.length !== 4 || b.some((x) => typeof x !== 'number')) return null;
  const [x1, y1, x2, y2] = b.map((x) => Math.min(1, Math.max(0, x)) * 100);
  if (x2 <= x1 || y2 <= y1) return null;
  return `left:${x1}%;top:${y1}%;width:${x2 - x1}%;height:${y2 - y1}%`;
}
