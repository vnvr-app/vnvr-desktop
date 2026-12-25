import { describe, expect, it } from 'vitest';
import { arrowStep, cycle, nudge } from './keys.ts';
import { PlanSession } from './session.svelte.ts';
import type { Floor, Plan } from '../../../lib/installer-shared/plan/types.ts';

const floor: Floor = { name: 'F', walls: [[0, 0, 20, 0]], roads: [], labels: [], cams: [{ x: 5, y: 5, dir: 0, lens: '2.8', range: 5, note: '' }], notes: [] };

describe('plan keyboard', () => {
  it('nudges inside the drawing and keeps wall length', () => {
    expect(nudge(floor, { t: 'cam', i: 0 }, -10, 1).cams[0]).toMatchObject({ x: 0, y: 6 });
    expect(nudge(floor, { t: 'wall', i: 0 }, -arrowStep('wall', false), 10).walls[0]).toEqual([0, 10, 20, 10]);
  });
  it('cycles through every item', () => {
    expect(cycle(floor, null, 1)).toEqual({ t: 'cam', i: 0 });
    expect(cycle(floor, { t: 'cam', i: 0 }, 1)).toEqual({ t: 'wall', i: 0 });
    expect(cycle(floor, { t: 'cam', i: 0 }, -1)).toEqual({ t: 'wall', i: 0 });
  });
});

describe('plan session', () => {
  const make = () => {
    const sent: Plan[] = [];
    const s = new PlanSession({ floors: [{ ...floor, walls: [], cams: [] }], note: '' }, (p) => sent.push(p));
    return { s, sent };
  };
  it('draws a wall, saves it once and undoes it', () => {
    const { s, sent } = make();
    s.setMode('wall');
    s.begin(20, 20, 'Area');
    s.update(101, 22);
    expect(sent).toHaveLength(0);
    s.finish();
    expect(sent).toHaveLength(1);
    expect(sent[0].floors[0].walls).toEqual([[20, 20, 100, 20]]);
    s.undo();
    expect(sent[1].floors[0].walls).toEqual([]);
  });
  it('places a camera and turns it by its handle', () => {
    const { s } = make();
    s.setMode('cam');
    s.begin(100, 200, 'Area');
    s.finish();
    expect(s.mode).toBe('pick');
    expect(s.floor!.cams[0].dir).toBe(-90);
    // The handle sits in front of the selected camera, 46 units up.
    expect(s.begin(100, 154, 'Area')).toBe(true);
    s.update(150, 200);
    s.finish();
    expect(s.floor!.cams[0].dir).toBe(0);
    expect(s.history).toHaveLength(2);
  });
  it('drops an unfinished wall', () => {
    const { s, sent } = make();
    s.setMode('wall');
    s.begin(20, 20, 'Area');
    s.flush();
    expect(s.floor!.walls).toEqual([]);
    expect(sent).toHaveLength(0);
  });
});
