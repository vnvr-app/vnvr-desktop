import { describe, expect, it } from 'vitest';
import { channelIndex, classMap, deviceSwitches, enabledCount, filterKind, formatBytes, humanizeClass, isLanHost, isLanUrl, matchesDetection, overRecommended, validClassName } from './ai.ts';
import type { AIStatus, Device, DeviceEvent } from '../core/types.ts';
import { makeChannel } from '../core/mock/fixtures.ts';

const status = (enabled: Array<[string, number]>, max = 4): AIStatus => ({
  state: 'running',
  detector: { id: 'builtin', kind: 'builtin', name: 'YOLOX-Nano', classes: [] },
  channels: enabled.map(([deviceId, channel]) => ({ deviceId, channel, enabled: true, running: true })),
  recommendedMax: max,
});

describe('AI helpers', () => {
  it('allows plugins only on this computer or the LAN', () => {
    for (const h of ['localhost', '127.0.0.1', '10.1.2.3', '172.16.0.1', '172.31.255.255', '192.168.1.50', 'nas.local', '::1', '[::1]', 'fd12:3456::1'])
      expect(isLanHost(h), h).toBe(true);
    for (const h of ['8.8.8.8', '172.32.0.1', '192.169.1.1', 'example.com', '1.1.1.1', '2001:db8::1', '999.1.1.1', ''])
      expect(isLanHost(h), h).toBe(false);
    expect(isLanUrl('http://192.168.1.50:32168/v1/vision/detection')).toBe(true);
    expect(isLanUrl('https://[::1]:8443/x')).toBe(true);
    expect(isLanUrl('http://8.8.8.8/v1/vision/detection')).toBe(false);
    expect(isLanUrl('ftp://192.168.1.50/')).toBe(false);
    expect(isLanUrl('not a url')).toBe(false);
  });

  it('builds the label map and points at the bad row', () => {
    expect(classMap([{ label: '', cls: '' }])).toEqual({ map: {} });
    expect(classMap([{ label: 'Person ', cls: 'person' }, { label: 'hardhat', cls: 'Helmet' }])).toEqual({ map: { Person: 'person', hardhat: 'helmet' } });
    expect(classMap([{ label: 'a', cls: 'car' }, { label: 'a', cls: 'bus' }])).toEqual({ bad: { row: 1, field: 'label' } });
    expect(classMap([{ label: '', cls: 'car' }])).toEqual({ bad: { row: 0, field: 'label' } });
    expect(classMap([{ label: 'x', cls: 'no helmet' }])).toEqual({ bad: { row: 0, field: 'class' } });
    expect(validClassName('no-helmet')).toBe(true);
    expect(validClassName('a'.repeat(33))).toBe(false);
    expect(humanizeClass('no-helmet')).toBe('No helmet');
    expect(humanizeClass('fire_smoke')).toBe('Fire smoke');
  });

  it('counts channels and warns over the recommended number', () => {
    const s = status([['d', 1], ['d', 2]], 1);
    expect(enabledCount(s)).toBe(2);
    expect(overRecommended(s)).toBe(true);
    expect(overRecommended(status([['d', 1]], 1))).toBe(false);
    expect(overRecommended(null)).toBe(false);
    expect(channelIndex(s).get('d:2')?.enabled).toBe(true);
  });

  it('switches a whole device: online channels on, enabled channels off', () => {
    const d: Device = { id: 'd', name: 'NVR', host: '192.168.1.2', port: 80, info: { vendor: 'onvif', channelCount: 3 }, channels: [makeChannel(1, 'a'), makeChannel(2, 'b', { online: false }), makeChannel(3, 'c')] };
    const s = status([['d', 1]]);
    expect(deviceSwitches(d, true, s)).toEqual([{ deviceId: 'd', channel: 3, enabled: true }]);
    expect(deviceSwitches(d, false, s)).toEqual([{ deviceId: 'd', channel: 1, enabled: false }]);
  });

  it('filters detections', () => {
    const e = (kind: DeviceEvent['kind'], source?: 'ai'): DeviceEvent => ({ id: 1, deviceId: 'd', channel: 1, kind, start: '', source });
    expect(filterKind('all')).toBeUndefined();
    expect(filterKind('other')).toBe('other');
    expect(matchesDetection(e('person', 'ai'), 'all')).toBe(true);
    expect(matchesDetection(e('person'), 'all')).toBe(false);
    expect(matchesDetection(e('vehicle', 'ai'), 'person')).toBe(false);
    expect(formatBytes(58_000_000)).toBe('58 MB');
    expect(formatBytes(1_200_000_000)).toBe('1.2 GB');
  });
});
