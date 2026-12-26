import { describe, expect, it } from 'vitest';
import { playableStream } from './codec.ts';

const cam = (main: 'h264' | 'h265', sub: 'h264' | 'h265') => ({ main: { codec: main }, sub: { codec: sub } });

describe('playable stream', () => {
  it('keeps what was asked for where it plays', () => {
    expect(playableStream(cam('h265', 'h265'), 'main', true)).toBe('main');
    expect(playableStream(cam('h264', 'h264'), 'main', false)).toBe('main');
    expect(playableStream(undefined, 'main', false)).toBe('main');
  });

  it('takes SD instead of H.265 that cannot play, and nothing when SD cannot either', () => {
    expect(playableStream(cam('h265', 'h264'), 'main', false)).toBe('sub');
    expect(playableStream(cam('h265', 'h265'), 'main', false)).toBeNull();
    expect(playableStream(cam('h264', 'h265'), 'sub', false)).toBeNull();
  });
});
