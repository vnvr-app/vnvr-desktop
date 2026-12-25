import { describe, expect, it } from 'vitest';
import { loadPercent } from './load-percent.ts';

describe('loadPercent', () => {
  it('starts at 1, only rises and stops short of 100', () => {
    expect(loadPercent(0)).toBe(1);
    let last = 0;
    for (let ms = 0; ms < 60_000; ms += 100) {
      const p = loadPercent(ms);
      expect(p).toBeGreaterThanOrEqual(last);
      last = p;
    }
    expect(last).toBe(99);
  });
  it('is past half after a second and a half', () => expect(loadPercent(1500)).toBeGreaterThan(50));
});
