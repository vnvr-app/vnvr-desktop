// Mock of AI rules and violations: the table of
// rule types as the core has it, a few violations to review on every camera
// that has rules (and some demo ones), review, and pictures.

import { RpcError } from '../client.ts';
import { ErrorCode, type AIRule, type AIRuleType, type AIViolation, type AIViolationsListParams, type AIViolationsListResult, type AIViolationStatus, type Snapshot, type Zone } from '../types.ts';
import { MAX_RULES, ruleProblems } from '../../lib/ai-rules.ts';

const vehicles = ['car', 'truck', 'bus', 'motorbike'];

/** The table of rule types (core/internal/ai/rules), ready ones first. */
export const RULE_TYPES: AIRuleType[] = [
  { type: 'line_cross', group: 'behaviour', zone: 'line', classes: ['person'], params: [{ name: 'dir', kind: 'enum', options: ['in', 'out', 'any'], defaultStr: 'in' }], ready: true },
  { type: 'loiter', group: 'behaviour', zone: 'area', classes: ['person'], params: [{ name: 'seconds', kind: 'number', unit: 's', min: 5, max: 3600, step: 1, default: 60 }], ready: true },
  {
    type: 'parked', group: 'behaviour', zone: 'area', classes: ['car', 'truck', 'bus'], choices: ['car', 'truck', 'bus', 'motorbike', 'bicycle'],
    params: [{ name: 'minutes', kind: 'number', unit: 'min', min: 0.5, max: 1440, default: 5 }], ready: true,
  },
  {
    type: 'crowd', group: 'behaviour', zone: 'area', classes: ['person'],
    params: [{ name: 'count', kind: 'number', min: 2, max: 100, step: 1, default: 5 }, { name: 'seconds', kind: 'number', unit: 's', min: 0, max: 3600, step: 1, default: 10 }], ready: true,
  },
  { type: 'no_helmet', group: 'traffic', zone: 'area', classes: ['motorbike'], params: [], ready: false },
  { type: 'no_parking', group: 'traffic', zone: 'area', classes: vehicles, params: [{ name: 'minutes', kind: 'number', unit: 'min', min: 1, max: 1440, default: 5 }], ready: false },
  { type: 'no_stopping', group: 'traffic', zone: 'area', classes: vehicles, params: [{ name: 'seconds', kind: 'number', unit: 's', min: 5, max: 3600, step: 1, default: 30 }], ready: false },
  {
    type: 'red_light', group: 'traffic', zone: 'line', classes: vehicles,
    params: [{ name: 'dir', kind: 'enum', options: ['in', 'out'], defaultStr: 'in' }, { name: 'graceMs', kind: 'number', unit: 'ms', min: 0, max: 5000, step: 1, default: 500 }], ready: false,
  },
  { type: 'solid_line', group: 'traffic', zone: 'line', classes: vehicles, params: [], ready: false },
  {
    type: 'speeding', group: 'traffic', zone: 'line', classes: vehicles,
    params: [{ name: 'meters', kind: 'number', unit: 'm', min: 5, max: 500, default: 20 }, { name: 'kmh', kind: 'number', unit: 'km/h', min: 5, max: 200, step: 1, default: 50 }], ready: false,
  },
  { type: 'wrong_way', group: 'traffic', zone: 'line', classes: vehicles, params: [{ name: 'dir', kind: 'enum', options: ['in', 'out'], defaultStr: 'in' }], ready: false },
];

const bad = (m = 'Invalid parameters') => new RpcError(ErrorCode.Invalid, m);

/** Checks and fills a channel's rules like rules.Normalize in the core. */
export function normalizeRules(rules: AIRule[], zones: Zone[]): AIRule[] {
  if (!Array.isArray(rules) || rules.length > MAX_RULES) throw bad('Invalid AI settings');
  const ids = new Set<string>();
  return rules.map((r) => {
    if (!/^[a-z0-9]{1,16}$/.test(r?.id ?? '') || ids.has(r.id)) throw bad('Invalid AI settings');
    ids.add(r.id);
    const type = RULE_TYPES.find((x) => x.type === r.type);
    if (!type || ruleProblems(r, RULE_TYPES, zones).length) throw bad('Invalid AI settings');
    const params: Record<string, number | string> = {};
    for (const p of type.params) params[p.name] = r.params?.[p.name] ?? (p.kind === 'enum' ? p.defaultStr! : p.default!);
    for (const k of Object.keys(r.params ?? {})) if (!type.params.some((p) => p.name === k)) throw bad('Invalid AI settings');
    const classes = r.classes?.length ? [...new Set(r.classes.map((c) => (c === 'motorcycle' ? 'motorbike' : c)))] : [...type.classes];
    const schedule = r.schedule && /-/.test(r.schedule) ? r.schedule : '';
    if (schedule && !/^[a-]{168}$/.test(schedule)) throw bad('Invalid AI settings');
    return { id: r.id, type: r.type, ...(r.name ? { name: r.name } : {}), zones: [...r.zones], classes, params, schedule, enabled: !!r.enabled };
  });
}

/** A camera scene drawn as SVG, with the object somewhere: the "frame" of a violation. */
function scene(v: AIViolation): string {
  const box = v.detail.box;
  const night = new Date(v.at).getHours() < 6 || new Date(v.at).getHours() >= 18;
  const sky = night ? '#1b2333' : '#9db8cf';
  const ground = night ? '#2a2f36' : '#7d8a77';
  const people = v.ruleType === 'crowd' ? Number(v.detail.count ?? 5) : 0;
  let figs = '';
  for (let i = 0; i < people; i++) figs += `<rect x="${360 + i * 38}" y="${200 + (i % 2) * 14}" width="18" height="52" rx="8" fill="#c0563b"/>`;
  const obj = box
    ? `<rect x="${box[0] * 640}" y="${box[1] * 360}" width="${(box[2] - box[0]) * 640}" height="${(box[3] - box[1]) * 360}" rx="6" fill="${v.class === 'person' ? '#c0563b' : '#3d6fb6'}"/>`
    : '';
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="640" height="360" viewBox="0 0 640 360"><rect width="640" height="160" fill="${sky}"/><rect y="160" width="640" height="200" fill="${ground}"/><path d="M0 300 L640 240" stroke="#d9d4c3" stroke-width="6" stroke-dasharray="30 20"/><rect x="40" y="70" width="140" height="100" fill="#b9a789"/><rect x="460" y="60" width="150" height="110" fill="#a8977a"/>${figs}${obj}<text x="12" y="350" font-family="monospace" font-size="14" fill="#fff">${new Date(v.at).toLocaleString('vi-VN')}</text></svg>`;
  return btoa(unescape(encodeURIComponent(svg)));
}

export interface MockRulesDeps {
  /** A channel's rules and zones (the AI settings). */
  channels: () => { deviceId: string; channel: number; rules: AIRule[]; zones: Zone[] }[];
  channelOk: (deviceId: string, channel: number) => boolean;
}

export class MockRules {
  readonly violations: AIViolation[] = [];
  private seq = 0;
  private seeded = new Set<string>();
  now = () => Date.now();

  constructor(private readonly deps: MockRulesDeps) {}

  readonly handlers: Record<string, (p: any) => unknown> = {
    'ai.rules.types': () => ({ types: structuredClone(RULE_TYPES) }),
    'ai.violations.list': (p: AIViolationsListParams) => this.list(p ?? {}),
    'ai.violations.review': (p: { id: number; status: AIViolationStatus; note?: string }) => this.review(p),
    'ai.violations.picture': (p: { id: number }) => this.picture(p?.id),
  };

  /** Adds a violation (tests, the demo). */
  add(v: Omit<AIViolation, 'id' | 'status' | 'pictures'> & Partial<Pick<AIViolation, 'status'>>): AIViolation {
    const out: AIViolation = { pictures: 1, status: 'new', ...structuredClone(v), id: ++this.seq };
    this.violations.push(out);
    return out;
  }

  /** Each camera with rules gets a few violations of its rules over the last day, once. */
  private seed(): void {
    const now = this.now();
    for (const c of this.deps.channels()) {
      for (const [ri, r] of c.rules.entries()) {
        const key = `${c.deviceId}:${c.channel}:${r.id}`;
        if (this.seeded.has(key) || !r.enabled) continue;
        this.seeded.add(key);
        for (let i = 0; i < 3; i++) {
          const at = new Date(now - (i * 5 + 1) * 3600e3 - (c.channel * 7 + i * 13 + ri * 47) * 60e3);
          const p = r.params ?? {};
          const detail: AIViolation['detail'] = {};
          let cls = r.classes?.[0] ?? 'person';
          let start = at;
          if (r.type === 'loiter') {
            detail.seconds = Number(p.seconds ?? 60) + 15 * i;
            start = new Date(at.getTime() - Number(detail.seconds) * 1000);
          } else if (r.type === 'parked') {
            detail.minutes = Number(p.minutes ?? 5) + i;
            start = new Date(at.getTime() - Number(detail.minutes) * 60e3);
          } else if (r.type === 'crowd') {
            detail.count = Number(p.count ?? 5) + i;
            detail.seconds = Number(p.seconds ?? 10);
            cls = 'person';
          } else if (r.type === 'line_cross') {
            detail.dir = p.dir === 'any' ? (i % 2 ? 'out' : 'in') : String(p.dir ?? 'in');
          }
          if (r.type !== 'crowd') detail.box = cls === 'person' ? [0.42 + 0.1 * i, 0.4, 0.48 + 0.1 * i, 0.72] : [0.3 + 0.12 * i, 0.5, 0.48 + 0.12 * i, 0.74];
          this.add({ deviceId: c.deviceId, channel: c.channel, ruleId: r.id, ruleType: r.type, ...(r.name ? { ruleName: r.name } : {}),
            class: cls, start: start.toISOString(), at: at.toISOString(), zone: r.zones[0], detail, status: i === 2 ? 'confirmed' : 'new' });
        }
      }
    }
  }

  list(p: AIViolationsListParams): AIViolationsListResult {
    this.seed();
    if ((p.status && !['new', 'confirmed', 'dismissed'].includes(p.status)) || (p.channels?.length ?? 0) > 64 || (p.limit ?? 0) < 0) throw bad();
    for (const c of p.channels ?? []) if (!this.deps.channelOk(c.deviceId, c.channel)) throw bad();
    const from = p.from ? Date.parse(p.from) : -Infinity;
    const to = p.to ? Date.parse(p.to) : Infinity;
    const match = this.violations.filter(
      (v) =>
        (!p.channels?.length || p.channels.some((c) => c.deviceId === v.deviceId && c.channel === v.channel)) &&
        Date.parse(v.at) >= from && Date.parse(v.at) < to && (!p.types?.length || p.types.includes(v.ruleType)),
    );
    const unreviewed = match.filter((v) => v.status === 'new').length;
    const rows = match
      .filter((v) => (!p.status || v.status === p.status) && (!p.before || v.id < p.before))
      .sort((a, b) => b.at.localeCompare(a.at) || b.id - a.id)
      .slice(0, Math.min(p.limit || 200, 200));
    return { violations: structuredClone(rows), unreviewed };
  }

  review(p: { id: number; status: AIViolationStatus; note?: string }): AIViolation {
    if (!['new', 'confirmed', 'dismissed'].includes(p?.status) || (p.note?.length ?? 0) > 500) throw bad();
    const v = this.violations.find((x) => x.id === p.id);
    if (!v) throw new RpcError(ErrorCode.NotFound, 'Violation not found');
    v.status = p.status;
    v.note = p.note?.trim() || undefined;
    if (p.status === 'new') {
      delete v.reviewedBy;
      delete v.reviewedAt;
    } else {
      v.reviewedBy = 'local';
      v.reviewedAt = new Date(this.now()).toISOString();
    }
    return structuredClone(v);
  }

  picture(id: number): Snapshot {
    const v = this.violations.find((x) => x.id === id);
    if (!v || !(v.pictures & 1)) throw new RpcError(ErrorCode.NotFound, 'No picture for this violation');
    return { mime: 'image/svg+xml', data: scene(v) };
  }

  forgetDevice(deviceId: string): void {
    for (let i = this.violations.length - 1; i >= 0; i--) if (this.violations[i].deviceId === deviceId) this.violations.splice(i, 1);
  }
}
