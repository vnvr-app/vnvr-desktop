import { describe, expect, it } from 'vitest';
import { colorLabel, outfitLabel, SWATCHES } from './colors.ts';
import { COLOR_NAMES } from '../core/types.ts';

describe('colour words', () => {
  it('names every colour and gives each a swatch', () => {
    const names = COLOR_NAMES.map(colorLabel);
    expect(new Set(names).size).toBe(COLOR_NAMES.length);
    for (const c of COLOR_NAMES) expect(SWATCHES[c]).toMatch(/^#[0-9a-f]{6}$/);
    expect(colorLabel('grey')).toBe('Grey / silver');
    expect(colorLabel('unknown')).toBe('Colour unknown');
  });

  it('describes outfits and vehicles', () => {
    expect(outfitLabel('vehicle', 'red')).toBe('Red');
    expect(outfitLabel('person', 'white', 'black')).toBe('Top: White, bottom: Black');
    expect(outfitLabel('person', 'unknown', 'unknown')).toBe('Colour unknown');
  });
});
