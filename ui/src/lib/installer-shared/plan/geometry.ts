// Generated from vnvr-mobile by scripts/sync-mobile.mjs. Do not edit.
// Pure geometry and editing of a floor plan: no React, so it runs under `node --test`.
// Nothing here mutates its input; every edit returns a new floor.

import type { Floor, Lens, Plan, PlanCamera } from './types.ts';

export const WIDTH = 300;
export const HEIGHT = 360;
export const UNITS_PER_METRE = 20;
/** Walls and roads snap to half a metre. */
export const SNAP = UNITS_PER_METRE / 2;
/** Free space drawn around the canvas so a handle at the edge stays reachable. */
export const MARGIN = 24;
export const MAX_RANGE = 30;
export const ROTATE_STEP = 15;

/** Typical horizontal angle of view of a fixed lens on a 1/2.8" sensor, in degrees. */
export const LENS_ANGLE: Record<Lens, number> = { '2.8': 100, '4': 80, '6': 52, '12': 26 };
export const LENSES = Object.keys(LENS_ANGLE).sort((a, b) => Number(a) - Number(b)) as Lens[];

const HANDLE_MAX = 46;
const HANDLE_MIN = 24;
const HIT = { handle: 18, camera: 18, note: 15, wall: 10 };

const rad = (deg: number) => (deg * Math.PI) / 180;
const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v));
export const clampX = (x: number) => clamp(x, 0, WIDTH);
export const clampY = (y: number) => clamp(y, 0, HEIGHT);
export const snap = (v: number) => Math.round(v / SNAP) * SNAP;

/** Any angle as (-180, 180]. */
export function normalizeDir(deg: number): number {
  const d = ((deg % 360) + 360) % 360;
  return d > 180 ? d - 360 : d;
}

export function pointAt(x: number, y: number, deg: number, r: number): [number, number] {
  return [x + r * Math.cos(rad(deg)), y + r * Math.sin(rad(deg))];
}

/** SVG path of the field of view: an estimate that ignores walls. */
export function conePath(c: Pick<PlanCamera, 'x' | 'y' | 'dir' | 'lens' | 'range'>): string {
  const r = c.range * UNITS_PER_METRE;
  const half = LENS_ANGLE[c.lens] / 2;
  const at = (deg: number) => pointAt(c.x, c.y, deg, r).map((v) => v.toFixed(1)).join(' ');
  return `M${c.x} ${c.y}L${at(c.dir - half)}A${r} ${r} 0 0 1 ${at(c.dir + half)}Z`;
}

/** The rotate handle: in front of the camera, pulled in when that would leave the drawing. */
export function handleAt(c: Pick<PlanCamera, 'x' | 'y' | 'dir'>): [number, number] {
  const dx = Math.cos(rad(c.dir));
  const dy = Math.sin(rad(c.dir));
  const reach = (p: number, d: number, size: number) =>
    d > 1e-9 ? (size + MARGIN - 10 - p) / d : d < -1e-9 ? (p + MARGIN - 10) / -d : Infinity;
  const r = clamp(Math.min(reach(c.x, dx, WIDTH), reach(c.y, dy, HEIGHT)), HANDLE_MIN, HANDLE_MAX);
  return pointAt(c.x, c.y, c.dir, r);
}

/** Direction from the camera to a point, in whole degrees. */
export function dirTo(c: { x: number; y: number }, x: number, y: number): number {
  return normalizeDir(Math.round((Math.atan2(y - c.y, x - c.x) * 180) / Math.PI));
}

export function segmentDistance(x: number, y: number, x1: number, y1: number, x2: number, y2: number): number {
  const dx = x2 - x1;
  const dy = y2 - y1;
  const len = dx * dx + dy * dy;
  const k = len ? clamp(((x - x1) * dx + (y - y1) * dy) / len, 0, 1) : 0;
  return Math.hypot(x - (x1 + k * dx), y - (y1 + k * dy));
}

export type ItemKind = 'cam' | 'note' | 'label' | 'wall' | 'road';
export type Selection = { t: ItemKind; i: number };
export type Hit = Selection | { t: 'turn'; i: number };
export type Mode = 'pick' | 'cam' | 'wall' | 'road' | 'label' | 'note';

/** What is under the finger, topmost first. `sel` shows the rotate handle of a camera. */
export function hitTest(floor: Floor, sel: Selection | null, x: number, y: number): Hit | null {
  if (sel?.t === 'cam' && floor.cams[sel.i]) {
    const [hx, hy] = handleAt(floor.cams[sel.i]);
    if (Math.hypot(x - hx, y - hy) <= HIT.handle) return { t: 'turn', i: sel.i };
  }
  const last = <T,>(list: T[], test: (item: T) => boolean) => {
    for (let i = list.length - 1; i >= 0; i--) if (test(list[i])) return i;
    return -1;
  };
  let i = last(floor.cams, (c) => Math.hypot(x - c.x, y - c.y) <= HIT.camera);
  if (i >= 0) return { t: 'cam', i };
  i = last(floor.notes, (n) => Math.hypot(x - n.x, y - n.y) <= HIT.note);
  if (i >= 0) return { t: 'note', i };
  // A label is centred on x with its baseline at y.
  i = last(floor.labels, ([lx, ly, text]) => Math.abs(x - lx) <= Math.max(18, text.length * 3.2) && y >= ly - 16 && y <= ly + 8);
  if (i >= 0) return { t: 'label', i };
  i = last(floor.walls, (w) => segmentDistance(x, y, ...w) <= HIT.wall);
  if (i >= 0) return { t: 'wall', i };
  i = last(floor.roads, ([rx, ry, w, h]) => x >= rx && x <= rx + w && y >= ry && y <= ry + h);
  if (i >= 0) return { t: 'road', i };
  return null;
}

export const newCamera = (x: number, y: number): PlanCamera => ({ x, y, dir: -90, lens: '2.8', range: 5, note: '' });

export type Drag =
  | { t: 'turn'; i: number }
  | { t: 'draw'; i: number }
  | { t: 'area'; i: number; x: number; y: number }
  | { t: 'move'; sel: Selection; from: Floor; x: number; y: number };

export type Start = { floor: Floor; sel: Selection | null; mode: Mode; drag: Drag | null };

const replaced = <T,>(list: T[], i: number, item: T): T[] => list.map((v, k) => (k === i ? item : v));

/** Finger down at (x, y). Placing a thing selects it and goes back to picking. */
export function startGesture(floor: Floor, mode: Mode, sel: Selection | null, x: number, y: number, areaName: string): Start {
  const px = Math.round(clampX(x));
  const py = Math.round(clampY(y));
  const sx = snap(clampX(x));
  const sy = snap(clampY(y));
  switch (mode) {
    case 'wall':
      return { floor: { ...floor, walls: [...floor.walls, [sx, sy, sx, sy]] }, sel: null, mode, drag: { t: 'draw', i: floor.walls.length } };
    case 'road':
      return { floor: { ...floor, roads: [...floor.roads, [sx, sy, 0, 0]] }, sel: null, mode, drag: { t: 'area', i: floor.roads.length, x: sx, y: sy } };
    case 'cam':
      return { floor: { ...floor, cams: [...floor.cams, newCamera(px, py)] }, sel: { t: 'cam', i: floor.cams.length }, mode: 'pick', drag: null };
    case 'note':
      return { floor: { ...floor, notes: [...floor.notes, { x: px, y: py, text: '' }] }, sel: { t: 'note', i: floor.notes.length }, mode: 'pick', drag: null };
    case 'label':
      return { floor: { ...floor, labels: [...floor.labels, [px, py, areaName]] }, sel: { t: 'label', i: floor.labels.length }, mode: 'pick', drag: null };
    default: {
      const hit = hitTest(floor, sel, x, y);
      if (!hit) return { floor, sel: null, mode, drag: null };
      if (hit.t === 'turn') return { floor, sel, mode, drag: { t: 'turn', i: hit.i } };
      return { floor, sel: hit, mode, drag: { t: 'move', sel: hit, from: floor, x, y } };
    }
  }
}

/** Finger moved to (x, y). */
export function moveGesture(floor: Floor, drag: Drag, x: number, y: number): Floor {
  if (drag.t === 'turn') {
    const c = floor.cams[drag.i];
    return { ...floor, cams: replaced(floor.cams, drag.i, { ...c, dir: dirTo(c, x, y) }) };
  }
  if (drag.t === 'draw') {
    const [x1, y1] = floor.walls[drag.i];
    return { ...floor, walls: replaced(floor.walls, drag.i, [x1, y1, snap(clampX(x)), snap(clampY(y))]) };
  }
  if (drag.t === 'area') {
    const ex = snap(clampX(x));
    const ey = snap(clampY(y));
    return { ...floor, roads: replaced(floor.roads, drag.i, [Math.min(drag.x, ex), Math.min(drag.y, ey), Math.abs(ex - drag.x), Math.abs(ey - drag.y)]) };
  }
  const { sel, from } = drag;
  const dx = x - drag.x;
  const dy = y - drag.y;
  switch (sel.t) {
    case 'cam':
    case 'note': {
      const key = sel.t === 'cam' ? 'cams' : 'notes';
      const item = from[key][sel.i];
      return { ...floor, [key]: replaced<object>(floor[key], sel.i, { ...floor[key][sel.i], x: Math.round(clampX(item.x + dx)), y: Math.round(clampY(item.y + dy)) }) };
    }
    case 'label': {
      const [lx, ly, text] = from.labels[sel.i];
      return { ...floor, labels: replaced(floor.labels, sel.i, [Math.round(clampX(lx + dx)), Math.round(clampY(ly + dy)), text]) };
    }
    case 'wall': {
      // Move as a whole: the shift is snapped and limited, so the length never changes.
      const [x1, y1, x2, y2] = from.walls[sel.i];
      const sx = clamp(snap(dx), -Math.min(x1, x2), WIDTH - Math.max(x1, x2));
      const sy = clamp(snap(dy), -Math.min(y1, y2), HEIGHT - Math.max(y1, y2));
      return { ...floor, walls: replaced(floor.walls, sel.i, [x1 + sx, y1 + sy, x2 + sx, y2 + sy]) };
    }
    case 'road': {
      const [rx, ry, w, h] = from.roads[sel.i];
      return { ...floor, roads: replaced(floor.roads, sel.i, [clamp(rx + snap(dx), 0, WIDTH - w), clamp(ry + snap(dy), 0, HEIGHT - h), w, h]) };
    }
  }
}

/** Finger up: a wall or road with no size is dropped. */
export function endGesture(floor: Floor, drag: Drag | null): Floor {
  if (drag?.t === 'draw') {
    const [x1, y1, x2, y2] = floor.walls[drag.i];
    if (x1 === x2 && y1 === y2) return { ...floor, walls: floor.walls.filter((_, k) => k !== drag.i) };
  }
  if (drag?.t === 'area') {
    const [, , w, h] = floor.roads[drag.i];
    if (!w || !h) return { ...floor, roads: floor.roads.filter((_, k) => k !== drag.i) };
  }
  return floor;
}

const LIST = { cam: 'cams', note: 'notes', label: 'labels', wall: 'walls', road: 'roads' } as const;

export function removeItem(floor: Floor, sel: Selection): Floor {
  const key = LIST[sel.t];
  return { ...floor, [key]: (floor[key] as unknown[]).filter((_, k) => k !== sel.i) };
}

export function updateCamera(floor: Floor, i: number, patch: Partial<PlanCamera>): Floor {
  const c = { ...floor.cams[i], ...patch };
  c.dir = normalizeDir(c.dir);
  c.range = clamp(c.range, 1, MAX_RANGE);
  return { ...floor, cams: replaced(floor.cams, i, c) };
}

export const noteLetter = (i: number) => (i < 26 ? String.fromCharCode(65 + i) : String(i + 1));

/** Has anything been drawn or written? Decides whether replacing the plan needs a warning. */
export function planSize(floors: Floor[]) {
  const sum = (f: (floor: Floor) => number) => floors.reduce((n, floor) => n + f(floor), 0);
  return {
    floors: floors.length,
    cams: sum((f) => f.cams.length),
    walls: sum((f) => f.walls.length + f.roads.length),
    notes: sum((f) => f.notes.length),
  };
}

export const HISTORY_LIMIT = 50;
/** Undo stack: the newest state is last. */
export const pushHistory = <T,>(history: T[], state: T): T[] => [...history.slice(-(HISTORY_LIMIT - 1)), state];

/** A stored plan with any missing list filled in (an empty list may come back as null). */
export function normalizePlan(plan: Plan | null | undefined): Plan | undefined {
  if (!plan?.floors?.length) return undefined;
  return {
    note: plan.note ?? '',
    floors: plan.floors.map((f) => ({ ...f, walls: f.walls ?? [], roads: f.roads ?? [], labels: f.labels ?? [], cams: f.cams ?? [], notes: f.notes ?? [] })),
  };
}
