// Keyboard alternatives to the mouse on the floor plan, built on the shared geometry
// so they clamp and snap exactly as dragging does.

import { SNAP, moveGesture, type Selection } from '../../../lib/installer-shared/plan/geometry.ts';
import type { Floor } from '../../../lib/installer-shared/plan/types.ts';

/** How far one arrow press goes. Walls and roads only move in whole snaps. */
export function arrowStep(kind: Selection['t'], big: boolean): number {
  if (kind === 'wall' || kind === 'road') return big ? SNAP * 2 : SNAP;
  return big ? 10 : 1;
}

export function arrow(key: string): [number, number] | null {
  if (key === 'ArrowLeft') return [-1, 0];
  if (key === 'ArrowRight') return [1, 0];
  if (key === 'ArrowUp') return [0, -1];
  if (key === 'ArrowDown') return [0, 1];
  return null;
}

export function nudge(floor: Floor, sel: Selection, dx: number, dy: number): Floor {
  return moveGesture(floor, { t: 'move', sel, from: floor, x: 0, y: 0 }, dx, dy);
}

/** Every thing on a floor, in the order `,` and `.` walk through them. */
export function items(floor: Floor): Selection[] {
  const of = (t: Selection['t'], list: unknown[]) => list.map((_, i) => ({ t, i }));
  return [...of('cam', floor.cams), ...of('note', floor.notes), ...of('label', floor.labels), ...of('wall', floor.walls), ...of('road', floor.roads)];
}

export function cycle(floor: Floor, sel: Selection | null, by: 1 | -1): Selection | null {
  const all = items(floor);
  if (!all.length) return null;
  const at = sel ? all.findIndex((x) => x.t === sel.t && x.i === sel.i) : -1;
  if (at < 0) return all[by > 0 ? 0 : all.length - 1];
  return all[(at + by + all.length) % all.length];
}
