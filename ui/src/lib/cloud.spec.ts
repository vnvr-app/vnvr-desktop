import { describe, expect, it } from 'vitest';
import { bytesText, planLabel, quotaReached, usedShare } from './cloud.ts';
import type { CloudUsage, HubCloud } from '../core/types.ts';

const usage = (used: number, cap: number, metered = true): CloudUsage => ({
  metered, turnBytesUsed: used, turnBytesCap: cap, turnSessions: 0, turnSessionsCap: 2,
  periodStart: '2026-12-01T00:00:00Z', resetAt: '2027-01-01T00:00:00Z',
});
const cloud = (p: Partial<HubCloud>): HubCloud => ({ relayMode: 'cloud', relayState: 'online', plan: 'free', upgradeUrl: '', ...p });

describe('cloud', () => {
  it('formats bytes in decimal units, never rounding up to the cap', () => {
    expect(bytesText(4.99e9)).toBe('4.9 GB');
    expect(bytesText(5e9)).toBe('5.0 GB');
    expect(bytesText(120e9)).toBe('120 GB');
    expect(bytesText(850e6)).toBe('850 MB');
    expect(bytesText(0)).toBe('0 kB');
  });
  it('computes the used share only with a metered cap', () => {
    expect(usedShare(usage(1e9, 4e9))).toBe(0.25);
    expect(usedShare(usage(9e9, 4e9))).toBe(1);
    expect(usedShare(usage(1e9, 0))).toBeNull();
    expect(usedShare(usage(1e9, 4e9, false))).toBeNull();
    expect(quotaReached(cloud({ usage: usage(5e9, 5e9) }))).toBe(true);
    expect(quotaReached(cloud({ usage: usage(4e9, 5e9) }))).toBe(false);
  });
  it('names the plan from the relay mode first', () => {
    expect(planLabel(cloud({ relayMode: 'self', plan: 'unlimited' }))).toBe('Self-hosted relay: unlimited');
    expect(planLabel(cloud({ plan: 'cloud' }))).toBe('VNVR Cloud');
    expect(planLabel(cloud({ plan: 'free' }))).toBe('Starter');
    expect(planLabel(cloud({ plan: '' }))).toBe('');
  });
});
