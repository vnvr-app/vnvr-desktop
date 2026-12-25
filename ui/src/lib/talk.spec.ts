import { describe, expect, it } from 'vitest';
import { downsampler, encodePcm } from './talk.ts';

describe('talk audio', () => {
  it('resamples 48 kHz to 8 kHz across chunk edges', () => {
    const f = downsampler(48000, 8000);
    const a = f(new Float32Array(1000).fill(0.5));
    const b = f(new Float32Array(1400).fill(0.5));
    expect(a.length + b.length).toBe(400);
    expect(b[0]).toBe(16384);
  });

  it('keeps the rate right for 44.1 kHz and clips', () => {
    const out = downsampler(44100, 8000)(new Float32Array(44100).fill(2));
    expect(Math.abs(out.length - 8000)).toBeLessThanOrEqual(1);
    expect(out[0]).toBe(32767);
  });

  it('encodes little-endian', () => {
    expect(atob(encodePcm(Int16Array.from([1, -2]))).split('').map((c) => c.charCodeAt(0))).toEqual([1, 0, 254, 255]);
  });
});
