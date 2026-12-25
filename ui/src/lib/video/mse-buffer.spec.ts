import { describe, expect, it, vi } from 'vitest';
import { MsePlayer } from './mse.ts';

/** A buffer whose remove() frees nothing, as WebKit's does within one group of pictures. */
function stuck(append: () => void = () => undefined) {
  const onfail = vi.fn();
  const video = { currentTime: 40, playbackRate: 1 };
  const player = new MsePlayer('ws://x', 't', video as unknown as HTMLVideoElement, onfail);
  const sb = {
    updating: false,
    buffered: { length: 1, start: () => 0, end: () => 40.5 },
    remove: vi.fn(),
    appendBuffer: vi.fn(append),
  };
  const inside = player as unknown as { sb: unknown; ms: unknown; joined: boolean; queue: ArrayBuffer[]; keys: unknown; pump(): void };
  inside.sb = sb;
  inside.ms = { readyState: 'open' };
  inside.joined = true;
  inside.keys = { before: () => 25 };
  return { sb, inside, onfail };
}

describe('MsePlayer buffer', () => {
  it('keeps adding video when removing old video frees nothing', () => {
    const { sb, inside } = stuck();
    inside.queue = [new ArrayBuffer(1), new ArrayBuffer(1)];
    for (let i = 0; i < 5; i++) inside.pump();
    expect(sb.remove).toHaveBeenCalledTimes(1);
    expect(sb.appendBuffer).toHaveBeenCalledTimes(2);
  });
  it('gives up when the buffer stays full', () => {
    const { sb, inside, onfail } = stuck(() => {
      throw new DOMException('full', 'QuotaExceededError');
    });
    inside.queue = [new ArrayBuffer(1)];
    for (let i = 0; i < 10; i++) inside.pump();
    expect(onfail).toHaveBeenCalledTimes(1);
    expect(sb.remove.mock.calls.length).toBeLessThan(6);
  });
});
