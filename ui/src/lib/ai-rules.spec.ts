import { describe, expect, it } from 'vitest';
import type { AIRule, AIViolation, Zone } from '../core/types.ts';
import { MockRules, normalizeRules, RULE_TYPES } from '../core/mock/rules.ts';
import {
  boxStyle, changeType, newRule, newRuleId, paramOk, pruneRules, ruleProblems, SCHEDULES, schedulePreset, violationDetail,
} from './ai-rules.ts';

const area = (id: string): Zone => ({ id, points: [{ x: 0, y: 0 }, { x: 1, y: 0 }, { x: 1, y: 1 }] });
const line = (id: string): Zone => ({ id, type: 'line', points: [{ x: 0, y: 0.5 }, { x: 1, y: 0.5 }] });
const type = (name: string) => RULE_TYPES.find((x) => x.type === name)!;
const zones = [area('z1'), area('z2'), line('l1')];

describe('AI rules helpers', () => {
  it('builds a new rule with the type defaults and an unused zone of the right kind', () => {
    const first = newRule(type('loiter'), zones, []);
    expect(first).toMatchObject({ id: 'r1', type: 'loiter', zones: ['z1'], classes: ['person'], params: { seconds: 60 }, schedule: '', enabled: true });
    const second = newRule(type('loiter'), zones, [first]);
    expect(second).toMatchObject({ id: 'r2', zones: ['z2'] });
    expect(newRule(type('line_cross'), zones, [])).toMatchObject({ zones: ['l1'], params: { dir: 'in' } });
    expect(newRule(type('line_cross'), [area('z1')], []).zones).toEqual([]);
    expect(newRuleId([{ id: 'r2' } as AIRule])).toBe('r1');
  });

  it('keeps the zone on a type change only when it fits', () => {
    const r = { ...newRule(type('loiter'), zones, []), name: 'Gate', schedule: SCHEDULES.night };
    const parked = changeType(r, type('parked'), zones, [r]);
    expect(parked).toMatchObject({ id: 'r1', type: 'parked', name: 'Gate', zones: ['z1'], params: { minutes: 5 }, schedule: SCHEDULES.night });
    expect(changeType(r, type('line_cross'), zones, [r]).zones).toEqual(['l1']);
  });

  it('finds what the core would refuse', () => {
    const r = newRule(type('crowd'), zones, []);
    expect(ruleProblems(r, RULE_TYPES, zones)).toEqual([]);
    expect(ruleProblems({ ...r, zones: ['l1'] }, RULE_TYPES, zones)).toEqual(['zone']);
    expect(ruleProblems({ ...r, params: { count: 1 } }, RULE_TYPES, zones)).toEqual(['param:count']);
    expect(ruleProblems({ ...r, type: 'red_light' }, RULE_TYPES, zones)).toEqual(['type']);
    expect(ruleProblems({ ...r, name: 'x'.repeat(41) }, RULE_TYPES, zones)).toEqual(['name']);
    const p = newRule(type('parked'), zones, []);
    expect(ruleProblems({ ...p, classes: ['person'] }, RULE_TYPES, zones)).toEqual(['classes']);
    expect(paramOk({ name: 'seconds', kind: 'number', min: 5, max: 3600, step: 1 }, 7.5)).toBe(false);
    expect(paramOk({ name: 'minutes', kind: 'number', min: 0.5, max: 1440 }, 0.5)).toBe(true);
  });

  it('drops rules whose zone is gone', () => {
    const rules = [newRule(type('loiter'), zones, []), { ...newRule(type('line_cross'), zones, []), id: 'r2' }];
    expect(pruneRules(rules, [area('z1')]).map((r) => r.id)).toEqual(['r1']);
  });

  it('names schedule presets', () => {
    expect(schedulePreset('')).toBe('always');
    expect(schedulePreset('a'.repeat(168))).toBe('always');
    expect(schedulePreset(SCHEDULES.working)).toBe('working');
    expect(schedulePreset(SCHEDULES.offHours)).toBe('offHours');
    expect(SCHEDULES.night.slice(0, 24)).toBe('a'.repeat(6) + '-'.repeat(12) + 'a'.repeat(6));
    expect(schedulePreset('-' + 'a'.repeat(167))).toBe('custom');
  });

  it('describes a violation and its box', () => {
    const v = { ruleType: 'loiter', class: 'person', detail: { seconds: 75, box: [0.1, 0.2, 0.3, 0.6] } } as unknown as AIViolation;
    expect(violationDetail(v)).toContain('75');
    expect(boxStyle(v)).toBe('left:10%;top:20%;width:20%;height:40%');
    expect(boxStyle({ ...v, detail: {} })).toBeNull();
    expect(boxStyle({ ...v, detail: { box: [0.5, 0.5, 0.4, 0.6] } })).toBeNull();
  });
});

describe('mock rules', () => {
  it('normalises rules like the core', () => {
    const [r] = normalizeRules([{ id: 'r1', type: 'loiter', zones: ['z1'], enabled: true, schedule: 'a'.repeat(168) }], zones);
    expect(r).toMatchObject({ classes: ['person'], params: { seconds: 60 }, schedule: '' });
    expect(() => normalizeRules([{ id: 'r1', type: 'loiter', zones: ['l1'], enabled: true }], zones)).toThrow();
    expect(() => normalizeRules([{ id: 'r1', type: 'loiter', zones: ['z1'], params: { speed: 3 }, enabled: true }], zones)).toThrow();
    expect(() => normalizeRules([{ id: 'r1', type: 'no_helmet', zones: ['z1'], enabled: true }], zones)).toThrow();
  });

  it('lists, reviews and forgets violations', () => {
    const rules = normalizeRules([{ id: 'r1', type: 'loiter', zones: ['z1'], enabled: true }], zones);
    const m = new MockRules({ channels: () => [{ deviceId: 'd1', channel: 1, rules, zones }], channelOk: () => true });
    const all = m.list({});
    expect(all.violations).toHaveLength(3);
    expect(all.unreviewed).toBe(2);
    const id = m.list({ status: 'new' }).violations[0].id;
    expect(m.review({ id, status: 'confirmed' })).toMatchObject({ status: 'confirmed', reviewedBy: 'local' });
    expect(m.list({}).unreviewed).toBe(1);
    expect(m.review({ id, status: 'new' }).reviewedBy).toBeUndefined();
    expect(m.picture(id).mime).toBe('image/svg+xml');
    expect(() => m.review({ id: 999, status: 'dismissed' })).toThrow();
    m.forgetDevice('d1');
    expect(m.list({}).violations).toHaveLength(0);
  });
});
