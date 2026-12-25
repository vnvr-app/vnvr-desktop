// What the AI sees arrives before the picture shows it: the player holds the
// video back a little. So boxes wait that long, and move smoothly between the
// analysed frames around the moment on screen.
import type { AITrackBox } from '../core/index.ts';

export interface Sample {
  /** When it arrived, ms (performance.now). */
  at: number;
  boxes: AITrackBox[];
}

/** Older samples than this are never shown. */
const KEEP_MS = 8000;
/** A sample this old says nothing about now: the camera stopped being analysed. */
const STALE_MS = 1500;

export function push(samples: Sample[], s: Sample): void {
  samples.push(s);
  while (samples.length && s.at - samples[0]!.at > KEEP_MS) samples.shift();
}

/** The boxes as they were at `time`; none before the first sample. */
export function boxesAt(samples: Sample[], time: number): AITrackBox[] {
  let i = samples.length - 1;
  while (i >= 0 && samples[i]!.at > time) i--;
  const before = samples[i];
  if (!before || time - before.at > STALE_MS) return [];
  const after = samples[i + 1];
  if (!after || after.at - before.at > STALE_MS || after.at <= before.at) return before.boxes;
  const f = (time - before.at) / (after.at - before.at);
  return before.boxes.map((b) => {
    const to = after.boxes.find((x) => x.id === b.id);
    if (!to) return b;
    return { ...b, box: b.box.map((v, k) => v + (to.box[k]! - v) * f) as AITrackBox['box'] };
  });
}
