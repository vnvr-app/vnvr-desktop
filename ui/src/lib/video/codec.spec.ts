import { describe, expect, it } from 'vitest';
import { plan } from './codec.ts';
import type { StreamKind } from '../../core/types.ts';

const h265 = (...which: StreamKind[]) => (s: StreamKind) => which.includes(s);

describe('what to open', () => {
  it('opens what was asked for where it plays', () => {
    expect(plan('main', h265('main'), true, () => false)).toEqual({ stream: 'main', transcode: false });
    expect(plan('main', h265(), false, () => false)).toEqual({ stream: 'main', transcode: false });
  });

  it('converts H.265 that cannot play, and takes SD when that fails', () => {
    expect(plan('main', h265('main'), false, () => false)).toEqual({ stream: 'main', transcode: true });
    expect(plan('main', h265('main'), false, (s) => s === 'main')).toEqual({ stream: 'sub', transcode: false });
    expect(plan('sub', h265('main', 'sub'), false, () => false)).toEqual({ stream: 'sub', transcode: true });
  });

  it('gives up when neither can be shown', () => {
    expect(plan('main', h265('main', 'sub'), false, () => true)).toBeNull();
    expect(plan('sub', h265('sub'), false, () => true)).toBeNull();
  });
});
