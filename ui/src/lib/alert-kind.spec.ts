import { describe, expect, it } from 'vitest';
import { alertsKind, withKind } from './alert-rules.ts';
import type { AlertPart } from '../core/types.ts';

const part: AlertPart = { enabled: true, kinds: ['person', 'vehicle'], zones: ['z1'], schedule: '', cooldownSec: 120 };

describe('withKind', () => {
  it('changes one kind and keeps the rest of the part', () => {
    expect(withKind(part, 'vehicle', false)).toMatchObject({ enabled: true, kinds: ['person'], zones: ['z1'], cooldownSec: 120 });
    expect(withKind(part, 'violation', true).kinds).toEqual(['person', 'vehicle', 'violation']);
  });
  it('turns the part off with its last kind, and does not revive old kinds', () => {
    const off = withKind({ ...part, kinds: ['person'] }, 'person', false);
    expect(off.enabled).toBe(false);
    expect(withKind({ ...part, enabled: false }, 'violation', true).kinds).toEqual(['violation']);
    expect(withKind(null, 'vehicle', true).kinds).toEqual(['vehicle']);
    expect(alertsKind(off, 'person')).toBe(false);
  });
});
