import { describe, expect, it } from 'vitest';
import { displayPlate, explainMatch, matchHit, normalizePlate, plateDistance } from './plates.ts';

describe('plates', () => {
  it('normalises and displays', () => {
    expect(normalizePlate('27h-2222')).toBe('27H2222');
    expect(normalizePlate('đ 51')).toBe('D51');
    expect(displayPlate('30E23510')).toBe('30E-235.10');
    expect(displayPlate('59X123456', true)).toBe('59X1-234.56');
    expect(displayPlate('29B12345', true)).toBe('29B1-2345');
    expect(displayPlate('NG123')).toBe('NG123');
  });

  it('matches the Go distance', () => {
    expect(plateDistance('27H2222', '27H2Z22')).toEqual({ distance: 0.3, edits: [{ pos: 4, want: '2', got: 'Z', kind: 'confusable' }] });
    expect(plateDistance('51F12341', '51F12343').distance).toBe(1);
    expect(plateDistance('51F1234', '51F12345').edits).toEqual([{ pos: 7, got: '5', kind: 'insert' }]);
  });

  it('puts matches into words', () => {
    expect(explainMatch({ mode: 'fuzzy', distance: 1, edits: [{ pos: 7, want: '1', got: '3', kind: 'other' }] })).toBe('Off by 1 character (1≠3)');
    expect(explainMatch({ mode: 'fuzzy', distance: 0.3, edits: [{ pos: 7, want: '1', got: '7', kind: 'confusable' }] })).toBe('Look-alike 1↔7');
    expect(explainMatch({ mode: 'exact', distance: 0 })).toBe('Exact match');
    expect(explainMatch({ mode: 'fuzzy', distance: 0, edits: [], alt: '51F12341' })).toBe('Exact match of another read: 51F-123.41');
    expect(explainMatch({ mode: 'prefix', distance: 0 })).toBe('Starts with what you typed');
  });

  it('uses the other reads', () => {
    const m = matchHit({ plate: '27H8888', alts: [{ text: '27H2222', score: 0.3 }] }, '27H2222', 'fuzzy');
    expect(m).toEqual({ mode: 'exact', distance: 0, alt: '27H2222' });
  });
});
