import { describe, expect, it } from 'vitest';
import { fmtMbps, gaugeFraction, remoteGrade, streamsFor } from './speed.ts';

describe('speed', () => {
  it('scales the gauge in steps', () => {
    expect(gaugeFraction(0)).toBe(0);
    expect(gaugeFraction(5)).toBeCloseTo(1 / 8);
    expect(gaugeFraction(100)).toBeCloseTo(4 / 8);
    expect(gaugeFraction(5000)).toBe(1);
  });
  it('estimates streams and grades the line', () => {
    expect(streamsFor(10, 2)).toBe(4);
    expect(remoteGrade(10, 30)).toBe('good');
    expect(remoteGrade(10, 200)).toBe('fair');
    expect(remoteGrade(1, 30)).toBe('fair');
    expect(remoteGrade(0.4, 30)).toBe('weak');
  });
  it('formats Mbps', () => {
    expect(fmtMbps(0.853)).toBe('0.85');
    expect(fmtMbps(9.44)).toBe('9.4');
    expect(fmtMbps(94.4)).toBe('94');
    expect(fmtMbps(undefined)).toBe('—');
  });
});
