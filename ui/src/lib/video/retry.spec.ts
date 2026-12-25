import { describe, expect, it } from 'vitest';
import { quickReopen, retryDelay, STEADY_MS } from './retry.ts';

describe('retryDelay', () => {
  it('gives up on a recording after a few tries', () => {
    expect([0, 1, 2, 3].map((n) => retryDelay(true, 'reconnecting', n))).toEqual([2000, 5000, 10_000, null]);
    expect(retryDelay(true, 'login', 0)).toBeNull();
    expect(retryDelay(true, 'locked', 0)).toBeNull();
  });
  it('keeps a live view trying, ever more slowly', () => {
    expect(retryDelay(false, 'reconnecting', 99)).toBe(60_000);
    expect(retryDelay(false, 'offline', 0)).toBe(15_000);
    expect(retryDelay(false, 'offline', 99)).toBe(60_000);
  });
  it('barely retries a refused login', () => {
    expect(retryDelay(false, 'login', 0)).toBe(300_000);
    expect(retryDelay(false, 'locked', 7)).toBe(300_000);
  });
});

describe('quickReopen', () => {
  it('opens a live view that played well again at once', () => {
    expect(quickReopen(false, 'reconnecting', STEADY_MS)).toBe(true);
  });
  it('waits for one that keeps breaking, is offline or is a recording', () => {
    expect(quickReopen(false, 'reconnecting', STEADY_MS - 1)).toBe(false);
    expect(quickReopen(false, 'offline', STEADY_MS)).toBe(false);
    expect(quickReopen(false, 'login', STEADY_MS)).toBe(false);
    expect(quickReopen(true, 'reconnecting', STEADY_MS)).toBe(false);
  });
});
