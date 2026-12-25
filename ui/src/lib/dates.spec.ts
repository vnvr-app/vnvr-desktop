import { describe, expect, it } from 'vitest';
import { clockLabel, dayLabel } from './dates.ts';

const at = new Date(2026, 11, 22, 15, 4, 5);

describe('dates in the language of the app', () => {
  it('writes the day first in Vietnamese and the month first in English', () => {
    expect(dayLabel(at, 'vi')).toBe('22/12/2026');
    expect(dayLabel(at, 'en')).toBe('12/22/2026');
    expect(dayLabel(new Date(2026, 0, 5), 'vi')).toBe('05/01/2026');
  });
  it('writes the clock the same way', () => {
    expect(clockLabel(at, 'vi')).toBe('15:04');
    expect(clockLabel(at, 'vi', true)).toBe('15:04:05');
    expect(clockLabel(at, 'en')).toMatch(/^03:04\sPM$/);
  });
  it('writes nothing for what is no date', () => {
    expect(dayLabel('', 'vi')).toBe('');
    expect(clockLabel('soon', 'vi')).toBe('');
  });
});
