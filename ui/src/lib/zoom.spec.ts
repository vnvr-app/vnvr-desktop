import { describe, expect, it } from 'vitest';
import { MAX_ZOOM, panBy, zoomAt } from './zoom.svelte.ts';

const whole = { s: 1, x: 0, y: 0 };

describe('picture zoom', () => {
  it('keeps the point under the pointer in place', () => {
    const v = zoomAt(zoomAt(whole, 2, 0.5, 0.5), 4, 0.25, 0.75);
    const before = zoomAt(whole, 2, 0.5, 0.5);
    expect(v.x + 0.25 / v.s).toBeCloseTo(before.x + 0.25 / before.s);
    expect(v.y + 0.75 / v.s).toBeCloseTo(before.y + 0.75 / before.s);
  });
  it('never shows anything outside the picture', () => {
    const v = panBy(zoomAt(whole, 2, 0.5, 0.5), 5, -5);
    expect(v).toEqual({ s: 2, x: 0, y: 0.5 });
    expect(panBy(whole, 1, 1)).toEqual(whole);
  });
  it('stops at both ends', () => {
    expect(zoomAt(whole, 99, 0, 0).s).toBe(MAX_ZOOM);
    expect(zoomAt(zoomAt(whole, 3, 1, 1), 0.2, 0, 0)).toEqual(whole);
  });
});
