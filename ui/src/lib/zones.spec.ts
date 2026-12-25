import { describe, expect, it } from 'vitest';
import type { Zone } from '../core/types.ts';
import {
  addPoint, allowsClass, bottomCentre, canAddZone, centroid, clampPoint, closeZone, configProblems, contains, deletePoint,
  areasOf, canAddLine, closeLine, kindChoices, lineArrow, reverseLine, linesOf, MAX_LINES, MAX_POINTS, MAX_ZONES, movePoint, nearPoint, newZoneId, svgPoints, zonesAt, linesOutside } from './zones.ts';

const square = [{ x: 0.2, y: 0.2 }, { x: 0.8, y: 0.2 }, { x: 0.8, y: 0.8 }, { x: 0.2, y: 0.8 }];
// An L: the top-right quarter is cut out.
const ell = [{ x: 0, y: 0 }, { x: 0.5, y: 0 }, { x: 0.5, y: 0.5 }, { x: 1, y: 0.5 }, { x: 1, y: 1 }, { x: 0, y: 1 }];
const zone = (id: string, points = square): Zone => ({ id, points });

describe('zones', () => {
  it('tells inside from outside, edges and corners count as inside', () => {
    expect(contains(square, { x: 0.5, y: 0.5 })).toBe(true);
    expect(contains(square, { x: 0.1, y: 0.5 })).toBe(false);
    expect(contains(square, { x: 0.2, y: 0.5 })).toBe(true);
    expect(contains(square, { x: 0.8, y: 0.8 })).toBe(true);
    expect(contains(ell, { x: 0.25, y: 0.25 })).toBe(true);
    expect(contains(ell, { x: 0.75, y: 0.25 })).toBe(false);
    expect(contains(ell, { x: 0.75, y: 0.75 })).toBe(true);
    expect(contains([{ x: 0, y: 0 }, { x: 1, y: 1 }], { x: 0.5, y: 0.5 })).toBe(false);
  });

  it('tests where the box touches the ground, and no zone means the whole picture', () => {
    expect(bottomCentre({ x1: 0.4, x2: 0.6, y2: 0.9 })).toEqual({ x: 0.5, y: 0.9 });
    expect(zonesAt([], { x: 0.99, y: 0.01 })).toEqual({ ok: true, ids: [] });
    const zs = [zone('gate'), zone('yard', ell)];
    expect(zonesAt(zs, { x: 0.3, y: 0.3 })).toEqual({ ok: true, ids: ['gate', 'yard'] });
    expect(zonesAt(zs, { x: 0.9, y: 0.1 })).toEqual({ ok: false, ids: [] });
  });

  it('filters classes, with motorcycle and motorbike as one', () => {
    expect(allowsClass([], 'dog')).toBe(true);
    expect(allowsClass(['person'], 'car')).toBe(false);
    expect(allowsClass(['motorbike'], 'motorcycle')).toBe(true);
    expect(kindChoices(['person', 'car', 'motorcycle', 'helmet'])).toEqual(['person', 'car', 'motorbike', 'helmet']);
  });

  it('edits zones within the limits', () => {
    expect(clampPoint({ x: -1, y: 0.123456 })).toEqual({ x: 0, y: 0.1235 });
    let pts = square.slice(0, 2);
    expect(closeZone([], pts)).toBeNull();
    pts = addPoint(pts, { x: 0.5, y: 2 });
    expect(pts[2]).toEqual({ x: 0.5, y: 1 });
    const z = closeZone([zone('z1')], pts, '  Gate  ')!;
    expect(z).toMatchObject({ id: 'z2', name: 'Gate' });
    let many = square;
    for (let i = 0; i < 20; i++) many = addPoint(many, { x: 0.5, y: 0.5 });
    expect(many).toHaveLength(MAX_POINTS);
    expect(deletePoint(z, 0)).toBe(z);
    expect(deletePoint(zone('a'), 0).points).toHaveLength(3);
    expect(movePoint(z, 1, { x: 0.3, y: 0.3 }).points[1]).toEqual({ x: 0.3, y: 0.3 });
    expect(movePoint(z, 9, { x: 0.3, y: 0.3 })).toBe(z);
    const four = ['a', 'b', 'c', 'd'].map((id) => zone(id));
    expect(canAddZone(four)).toBe(false);
    expect(closeZone(four, square)).toBeNull();
    expect(newZoneId([zone('z1'), zone('z3')])).toBe('z2');
    expect(nearPoint({ x: 0, y: 0 }, { x: 0.01, y: 0.01 }, 0.02)).toBe(true);
    expect(centroid(square)).toEqual({ x: 0.5, y: 0.5 });
    expect(svgPoints([{ x: 0.5, y: 0.25 }])).toBe('500,250');
  });

  it('lists what the core would refuse', () => {
    const ok = { kinds: [], sensitivity: 'medium' as const, zones: [zone('a')], cooldownSec: 10 };
    expect(configProblems(ok)).toEqual([]);
    expect(configProblems({ ...ok, zones: ['a', 'b', 'c', 'd', 'e'].map((id) => zone(id)) })).toEqual(['At most 4 zones.']);
    expect(configProblems({ ...ok, zones: [zone('a', square.slice(0, 2))], cooldownSec: 4000 })).toHaveLength(2);
  });
});

describe('counting lines', () => {
  const line = { id: 'l1', type: 'line' as const, points: [{ x: 0.1, y: 0.5 }, { x: 0.9, y: 0.5 }] };
  const area = { id: 'a1', points: [{ x: 0, y: 0 }, { x: 0.2, y: 0 }, { x: 0.2, y: 0.2 }] };

  it('filter nothing: only polygons decide where a track counts', () => {
    expect(zonesAt([line], { x: 0.9, y: 0.9 })).toEqual({ ok: true, ids: [] });
    expect(zonesAt([area, line], { x: 0.1, y: 0.1 })).toEqual({ ok: true, ids: ['a1'] });
    expect(zonesAt([area, line], { x: 0.9, y: 0.9 }).ok).toBe(false);
  });

  it('have their own limit and exactly two points', () => {
    const base = { kinds: [], sensitivity: 'medium' as const, cooldownSec: 0 };
    const four = (z: typeof area, n: number, p: string) => Array.from({ length: n }, (_, i) => ({ ...z, id: `${p}${i}` }));
    expect(configProblems({ ...base, zones: [...four(area, MAX_ZONES, 'a'), ...four(line, MAX_LINES, 'l')] })).toEqual([]);
    expect(configProblems({ ...base, zones: four(line, MAX_LINES + 1, 'l') })).toHaveLength(1);
    expect(configProblems({ ...base, zones: [{ ...line, points: [...line.points, { x: 0, y: 0 }] }] })).toHaveLength(1);
    expect(areasOf([area, line]).map((z) => z.id)).toEqual(['a1']);
    expect(linesOf([area, line]).map((z) => z.id)).toEqual(['l1']);
  });

  it('are drawn from two points, not too short, at most MAX_LINES', () => {
    const z = closeLine([], { x: 0.1, y: 0.5 }, { x: 0.9, y: 0.5 }, ' Gate ');
    expect(z).toEqual({ id: 'z1', type: 'line', name: 'Gate', points: [{ x: 0.1, y: 0.5 }, { x: 0.9, y: 0.5 }] });
    expect(closeLine([], { x: 0.5, y: 0.5 }, { x: 0.505, y: 0.5 })).toBeNull();
    const full = Array.from({ length: MAX_LINES }, (_, i) => ({ ...line, id: `l${i}` }));
    expect(canAddLine(full)).toBe(false);
    expect(closeLine(full, { x: 0, y: 0 }, { x: 1, y: 1 })).toBeNull();
    // Lines do not use up the polygons' room.
    expect(canAddZone(full)).toBe(true);
  });

  it('point their arrow to the right-hand side and reverse', () => {
    const z: Zone = { id: 'l', type: 'line', points: [{ x: 0.1, y: 0.5 }, { x: 0.9, y: 0.5 }] };
    const a = lineArrow(z);
    expect(a.from).toEqual({ x: 0.5, y: 0.5 });
    expect(a.to.x).toBeCloseTo(0.5);
    expect(a.to.y).toBeGreaterThan(0.5); // down the screen: towards the camera
    const r = lineArrow(reverseLine(z));
    expect(r.to.y).toBeLessThan(0.5);
    expect(reverseLine(reverseLine(z))).toEqual(z);
    // A diagonal stays at a right angle on a 16:9 picture.
    const d = lineArrow({ ...z, points: [{ x: 0, y: 0 }, { x: 1, y: 1 }] }, 16 / 9);
    const dot = (1 * 16 / 9) * ((d.to.x - d.from.x) * 16 / 9) + 1 * (d.to.y - d.from.y);
    expect(Math.abs(dot)).toBeLessThan(1e-9);
  });
});

describe('linesOutside', () => {
  const area = { id: 'z1', points: [{ x: 0.1, y: 0.1 }, { x: 0.9, y: 0.1 }, { x: 0.9, y: 0.5 }, { x: 0.1, y: 0.5 }] };
  const line = (y1: number, y2: number) => ({ id: 'l', type: 'line' as const, points: [{ x: 0.5, y: y1 }, { x: 0.5, y: y2 }] });

  it('passes a line well inside a zone, and any line without zones', () => {
    expect(linesOutside([area, line(0.2, 0.4)])).toEqual([]);
    expect(linesOutside([line(0.2, 0.9)])).toEqual([]);
  });
  it('flags a line that leaves the zone', () => {
    expect(linesOutside([area, line(0.3, 0.9)])).toHaveLength(1);
  });
});
