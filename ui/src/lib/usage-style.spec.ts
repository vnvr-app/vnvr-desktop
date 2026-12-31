import { describe, expect, it } from 'vitest';
import { asUsageStyle, setUsageStyle, usageLook, usagePlace } from './usage-style.svelte.ts';

describe('usage look', () => {
  it('starts as text and bars, also after something unknown was kept', () => {
    expect(usageLook.style).toBe('tracks');
    expect(asUsageStyle('rings')).toBe('tracks');
    expect(asUsageStyle(null)).toBe('tracks');
    expect(asUsageStyle('off')).toBe('off');
  });
  it('moves from a narrow top bar to the rail', () => {
    expect(usagePlace('top', 1400)).toEqual({ top: true });
    expect(usagePlace('top', 900)).toEqual({ rail: 'lines' });
    expect(usagePlace('mini', 900)).toEqual({ rail: 'mini' });
    expect(usagePlace('off', 1400)).toEqual({});
  });
  it('changes at once', () => {
    setUsageStyle('top');
    expect(usageLook.style).toBe('top');
    setUsageStyle('tracks');
  });
});
