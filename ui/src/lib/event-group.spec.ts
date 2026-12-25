import { describe, expect, it } from 'vitest';
import { eventGroup } from './events.ts';
import type { DeviceEvent } from '../core/types.ts';

const ev = (p: Partial<DeviceEvent>) => ({ id: 1, deviceId: 'd', channel: 1, kind: 'motion', start: '', ...p }) as DeviceEvent;

describe('eventGroup', () => {
  it('puts a recognised person apart from other people', () => {
    expect(eventGroup(ev({ kind: 'person' }))).toBe('person');
    expect(eventGroup(ev({ kind: 'person', people: [{ id: 'a', name: 'An' }] }))).toBe('known');
  });
  it('groups alarms and camera faults', () => {
    expect(eventGroup(ev({ kind: 'intrusion' }))).toBe('security');
    expect(eventGroup(ev({ kind: 'tamper' }))).toBe('camera');
    expect(eventGroup(ev({ kind: 'motion' }))).toBe('other');
  });
});
