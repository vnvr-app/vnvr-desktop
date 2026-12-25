import { describe, expect, it } from 'vitest';
import { dropZone } from './drag.ts';

describe('drop zones', () => {
  it('pushes cameras along, replaces with Alt, and just fills an empty tile', () => {
    expect(dropZone(false, true)).toBe('push');
    expect(dropZone(true, true)).toBe('replace');
    expect(dropZone(false, false)).toBe('replace');
  });
});
