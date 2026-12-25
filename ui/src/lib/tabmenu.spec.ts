import { describe, expect, it } from 'vitest';
import { subLeft } from './tabmenu.ts';

describe('sub-items of the two-level menu', () => {
  it('sit centred under the open tab', () => {
    expect(subLeft(400, 120, 300, 1000) + 150).toBe(460);
  });
  it('stay inside the band at both ends', () => {
    expect(subLeft(0, 100, 300, 1000)).toBe(8);
    expect(subLeft(900, 100, 300, 1000)).toBe(692);
  });
  it('are centred in the band when they fill it', () => {
    expect(subLeft(0, 80, 300, 310)).toBe(5);
    expect(subLeft(0, 80, 400, 310)).toBe(0);
  });
});
