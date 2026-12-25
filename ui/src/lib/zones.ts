// Pure helpers for detection zones: the
// geometry the core uses, so the mock filters like it, and the editing steps
// of the zone editor. No DOM, no i18n.

import type { AIChannelConfig, Zone, ZonePoint } from '../core/types.ts';
import { t } from './i18n.svelte.ts';

export const MAX_ZONES = 4;
/** Counting lines per channel, besides the polygons. */
export const MAX_LINES = 4;
export const MAX_POINTS = 12;
export const MIN_POINTS = 3;
export const MAX_ZONE_NAME = 40;
export const MAX_AI_COOLDOWN = 3600;

/** The kinds offered for VNVR's AI, in order; "motorbike" is the detector's "motorcycle". */
export const AI_KINDS = ['person', 'car', 'motorbike', 'truck', 'bus', 'bicycle'] as const;

/** Inside the polygon (even-odd rule); a point on an edge or a corner counts as inside. */
export function contains(points: readonly ZonePoint[], p: ZonePoint): boolean {
  const n = points.length;
  if (n < MIN_POINTS) return false;
  let inside = false;
  for (let i = 0, j = n - 1; i < n; j = i++) {
    const a = points[i];
    const b = points[j];
    if (onSegment(a, b, p)) return true;
    if (a.y > p.y !== b.y > p.y) {
      const x = a.x + ((p.y - a.y) * (b.x - a.x)) / (b.y - a.y);
      if (p.x < x) inside = !inside;
    }
  }
  return inside;
}

function onSegment(a: ZonePoint, b: ZonePoint, p: ZonePoint): boolean {
  const eps = 1e-9;
  const cross = (b.x - a.x) * (p.y - a.y) - (b.y - a.y) * (p.x - a.x);
  if (Math.abs(cross) > eps) return false;
  return p.x >= Math.min(a.x, b.x) - eps && p.x <= Math.max(a.x, b.x) + eps && p.y >= Math.min(a.y, b.y) - eps && p.y <= Math.max(a.y, b.y) + eps;
}

/** A counting line (2 points), not a polygon. */
export function isLine(z: Zone): boolean {
  return z.type === 'line';
}

/** The polygons of a channel's zones (lines filter nothing). */
export function areasOf(zones: readonly Zone[]): Zone[] {
  return zones.filter((z) => !isLine(z));
}

/** The counting lines of a channel's zones. */
export function linesOf(zones: readonly Zone[]): Zone[] {
  return zones.filter(isLine);
}

/** Ids of the polygons containing p; with no polygons the whole picture counts (ok, no ids). Lines are skipped. */
export function zonesAt(zones: readonly Zone[], p: ZonePoint): { ok: boolean; ids: string[] } {
  const areas = areasOf(zones);
  if (!areas.length) return { ok: true, ids: [] };
  const ids = areas.filter((z) => contains(z.points, p)).map((z) => z.id);
  return { ok: ids.length > 0, ids };
}

/** How far on each side of a counting line an object is still followed to see it cross. */
const LINE_MARGIN = 0.03;

/**
 * Counting lines with a part outside every zone (or too close to its edge):
 * objects there are not followed, so their crossings are not counted.
 */
export function linesOutside(zones: readonly Zone[]): Zone[] {
  if (!areasOf(zones).length) return [];
  return linesOf(zones).filter((line) => {
    const [a, b] = line.points;
    if (!a || !b) return false;
    const len = Math.hypot(b.x - a.x, b.y - a.y) || 1;
    const nx = (-(b.y - a.y) / len) * LINE_MARGIN;
    const ny = ((b.x - a.x) / len) * LINE_MARGIN;
    const clamp = (v: number) => Math.min(1, Math.max(0, v));
    for (let i = 0; i <= 10; i++) {
      const x = a.x + ((b.x - a.x) * i) / 10;
      const y = a.y + ((b.y - a.y) * i) / 10;
      for (const side of [-1, 1]) if (!zonesAt(zones, { x: clamp(x + side * nx), y: clamp(y + side * ny) }).ok) return true;
    }
    return false;
  });
}

/** Where a box (normalised) touches the ground: what zones test. */
export function bottomCentre(box: { x1: number; x2: number; y2: number }): ZonePoint {
  return { x: (box.x1 + box.x2) / 2, y: box.y2 };
}

/** "motorcycle" and "motorbike" are one class. */
export function sameClass(a: string, b: string): boolean {
  const n = (s: string) => (s === 'motorcycle' ? 'motorbike' : s);
  return n(a) === n(b);
}

/** Whether the channel's kinds let a detected class through (empty: every class). */
export function allowsClass(kinds: readonly string[], cls: string): boolean {
  return !kinds.length || kinds.some((k) => sameClass(k, cls));
}

/** The choices for a channel: the standard kinds the detector has, then its custom classes. */
export function kindChoices(detectorClasses: readonly string[]): string[] {
  const std = AI_KINDS.filter((k) => detectorClasses.some((c) => sameClass(c, k)));
  const custom = detectorClasses.filter((c) => !['person', 'bicycle', 'car', 'motorcycle', 'motorbike', 'bus', 'truck'].includes(c));
  return [...std, ...custom];
}

const clamp01 = (v: number) => Math.min(1, Math.max(0, v));
const round4 = (v: number) => Math.round(v * 1e4) / 1e4;

/** A point clamped into the picture and rounded like the core stores it. */
export function clampPoint(p: ZonePoint): ZonePoint {
  return { x: round4(clamp01(p.x)), y: round4(clamp01(p.y)) };
}

/** A fresh zone id not used yet in the channel. */
export function newZoneId(zones: readonly Zone[]): string {
  for (let i = 1; ; i++) {
    const id = `z${i}`;
    if (!zones.some((z) => z.id === id)) return id;
  }
}

/** Whether another zone may be started. */
export function canAddZone(zones: readonly Zone[]): boolean {
  return areasOf(zones).length < MAX_ZONES;
}

/** Whether another counting line may be drawn. */
export function canAddLine(zones: readonly Zone[]): boolean {
  return linesOf(zones).length < MAX_LINES;
}

/** Shortest counting line the core accepts (normalised length). */
export const MIN_LINE = 0.02;

/** A counting line from a to b, or null when too short or no room is left. "In" is the right-hand side of a→b on screen. */
export function closeLine(zones: readonly Zone[], a: ZonePoint, b: ZonePoint, name = ''): Zone | null {
  if (!canAddLine(zones)) return null;
  const pa = clampPoint(a);
  const pb = clampPoint(b);
  if (Math.hypot(pb.x - pa.x, pb.y - pa.y) < MIN_LINE) return null;
  const z: Zone = { id: newZoneId(zones), type: 'line', points: [pa, pb] };
  const n = name.trim().slice(0, MAX_ZONE_NAME);
  if (n) z.name = n;
  return z;
}

/** The same line counting the other way ("in" and "out" swap). */
export function reverseLine(z: Zone): Zone {
  return isLine(z) ? { ...z, points: [z.points[1], z.points[0]] } : z;
}

/**
 * Where to draw a line's arrow towards "in": from its middle, len of the
 * picture's width, at a right angle as seen on a picture of the given aspect
 * (width / height). Normalised points.
 */
export function lineArrow(z: Zone, aspect = 16 / 9, len = 0.04): { from: ZonePoint; to: ZonePoint } {
  const [a, b] = z.points;
  const from = { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 };
  // In picture pixels (x scaled by aspect) the right-hand normal of (dx, dy) is (-dy, dx).
  const dx = (b.x - a.x) * aspect;
  const dy = b.y - a.y;
  const l = Math.hypot(dx, dy) || 1;
  const nx = -dy / l;
  const ny = dx / l;
  return { from, to: { x: from.x + (nx * len), y: from.y + (ny * len * aspect) } };
}

/** Adds a point to the zone being drawn; refused (same array) past MAX_POINTS. */
export function addPoint(points: readonly ZonePoint[], p: ZonePoint): ZonePoint[] {
  if (points.length >= MAX_POINTS) return [...points];
  return [...points, clampPoint(p)];
}

/** Moves one point of a zone (a drag). */
export function movePoint(zone: Zone, index: number, p: ZonePoint): Zone {
  if (index < 0 || index >= zone.points.length) return zone;
  const points = zone.points.slice();
  points[index] = clampPoint(p);
  return { ...zone, points };
}

/** Removes one point; a zone keeps at least MIN_POINTS (same zone otherwise). */
export function deletePoint(zone: Zone, index: number): Zone {
  if (zone.points.length <= MIN_POINTS || index < 0 || index >= zone.points.length) return zone;
  return { ...zone, points: zone.points.filter((_, i) => i !== index) };
}

/** Closes a drawing into a zone, or null when it has too few points or no room is left. */
export function closeZone(zones: readonly Zone[], points: readonly ZonePoint[], name = ''): Zone | null {
  if (points.length < MIN_POINTS || points.length > MAX_POINTS || !canAddZone(zones)) return null;
  const z: Zone = { id: newZoneId(zones), points: points.map(clampPoint) };
  const n = name.trim().slice(0, MAX_ZONE_NAME);
  if (n) z.name = n;
  return z;
}

/** Whether a click lands near the first point (to close the shape), within r (normalised). */
export function nearPoint(a: ZonePoint, b: ZonePoint, r: number): boolean {
  return Math.hypot(a.x - b.x, a.y - b.y) <= r;
}

/** The middle of a zone (mean of its points), for its label. */
export function centroid(points: readonly ZonePoint[]): ZonePoint {
  if (!points.length) return { x: 0.5, y: 0.5 };
  const s = points.reduce((a, p) => ({ x: a.x + p.x, y: a.y + p.y }), { x: 0, y: 0 });
  return { x: s.x / points.length, y: s.y / points.length };
}

/** Problems with a config the core would refuse, translated; [] when it is fine. */
export function configProblems(c: AIChannelConfig): string[] {
  const out: string[] = [];
  const areas = areasOf(c.zones);
  const lines = linesOf(c.zones);
  if (areas.length > MAX_ZONES) out.push(t('At most {count} zones.', { count: MAX_ZONES }));
  if (areas.some((z) => z.points.length < MIN_POINTS || z.points.length > MAX_POINTS)) out.push(t('A zone has {min} to {max} points.', { min: MIN_POINTS, max: MAX_POINTS }));
  if (lines.length > MAX_LINES) out.push(t('At most {count} counting lines.', { count: MAX_LINES }));
  if (lines.some((z) => z.points.length !== 2)) out.push(t('A counting line has 2 points.'));
  if (c.zones.some((z) => z.type !== undefined && z.type !== 'area' && z.type !== 'line')) out.push(t('Unknown zone type.'));
  if (!Number.isInteger(c.cooldownSec) || c.cooldownSec < 0 || c.cooldownSec > MAX_AI_COOLDOWN) out.push(t('Wait between detections is 0 to {max} seconds.', { max: MAX_AI_COOLDOWN }));
  return out;
}

/** The SVG points attribute of a zone in a viewBox of w×h. */
export function svgPoints(points: readonly ZonePoint[], w = 1000, h = 1000): string {
  return points.map((p) => `${round4(p.x * w)},${round4(p.y * h)}`).join(' ');
}
