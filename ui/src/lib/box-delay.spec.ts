import { describe, expect, it } from 'vitest';
import { boxesAt, push, type Sample } from './box-delay.ts';

const box = (x: number) => [{ id: 1, class: 'car', box: [x, 0, x + 0.1, 0.1] as [number, number, number, number] }];

describe('boxesAt', () => {
  const samples: Sample[] = [];
  push(samples, { at: 1000, boxes: box(0.1) });
  push(samples, { at: 1200, boxes: box(0.3) });

  it('shows nothing before the picture reaches the first frame', () => {
    expect(boxesAt(samples, 900)).toEqual([]);
  });
  it('moves between the frames around the moment', () => {
    expect(boxesAt(samples, 1100)[0]!.box[0]).toBeCloseTo(0.2);
  });
  it('holds the last frame shortly, then drops it', () => {
    expect(boxesAt(samples, 1500)[0]!.box[0]).toBeCloseTo(0.3);
    expect(boxesAt(samples, 3000)).toEqual([]);
  });
});
