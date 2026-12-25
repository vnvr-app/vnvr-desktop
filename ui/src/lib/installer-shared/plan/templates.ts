// Generated from vnvr-mobile by scripts/sync-mobile.mjs. Do not edit.
// Ready-made plans. `t` is passed in (the app's translator), so the names stored in a
// new plan are in the user's language and this file stays free of React Native.

import type { Floor, Label, Lens, Plan, PlanCamera, Road, Wall } from './types.ts';

type Translate = (key: string, vars?: Record<string, string | number>) => string;

export type TemplateId = 'tube' | 'single' | 'two' | 'shop' | 'street' | 'depot' | 'free';
export const TEMPLATE_IDS: TemplateId[] = ['tube', 'single', 'two', 'shop', 'street', 'depot', 'free'];

const cam = (x: number, y: number, dir: number, lens: Lens = '2.8', range = 5, note = ''): PlanCamera => ({ x, y, dir, lens, range, note });
const floor = (name: string, walls: Wall[] = [], labels: Label[] = [], cams: PlanCamera[] = [], roads: Road[] = []): Floor =>
  ({ name, walls, labels, cams, roads, notes: [] });
const box = (x1: number, y1: number, x2: number, y2: number): Wall[] =>
  [[x1, y1, x2, y1], [x2, y1, x2, y2], [x2, y2, x1, y2], [x1, y2, x1, y1]];

export function templateName(id: TemplateId, t: Translate): string {
  switch (id) {
    case 'tube': return t('Tube house');
    case 'single': return t('Single-storey house');
    case 'two': return t('Two-storey house');
    case 'shop': return t('Shop');
    case 'street': return t('Road in front');
    case 'depot': return t('Warehouse, workshop');
    case 'free': return t('Draw it yourself');
  }
}

export function emptyFloor(n: number, t: Translate): Floor {
  return floor(t('Floor {n}', { n }));
}

function floors(id: TemplateId, t: Translate): Floor[] {
  const whole = () => t('Layout');
  switch (id) {
    case 'tube':
      return [floor(t('Floor {n}', { n: 1 }),
        [...box(80, 20, 220, 340), [80, 140, 160, 140], [190, 140, 220, 140], [80, 250, 110, 250], [140, 250, 220, 250]],
        [[150, 80, t('Kitchen')], [150, 195, t('Living room')], [150, 300, t('Front yard')]],
        [cam(92, 328, -55), cam(92, 152, 45), cam(208, 32, 125)])];
    case 'single':
      return [floor(whole(),
        [...box(30, 60, 270, 250), [110, 60, 110, 130], [110, 160, 110, 250], [200, 60, 200, 130], [200, 160, 200, 250]],
        [[70, 110, t('Bedroom')], [155, 110, t('Living room')], [235, 110, t('Kitchen')], [150, 300, t('Yard')]],
        [cam(40, 260, 45, '2.8', 6), cam(260, 260, 135, '2.8', 6)])];
    case 'two':
      return [
        floor(t('Floor {n}', { n: 1 }), [...box(60, 40, 240, 320), [60, 180, 120, 180], [160, 180, 240, 180]],
          [[150, 110, t('Kitchen, stairs')], [150, 260, t('Living room')]], [cam(72, 308, -50)]),
        floor(t('Floor {n}', { n: 2 }), [...box(60, 40, 240, 320), [150, 40, 150, 150], [60, 180, 120, 180], [160, 180, 240, 180]],
          [[105, 110, t('Bedroom {n}', { n: 1 })], [195, 110, t('Bedroom {n}', { n: 2 })], [150, 260, t('Hallway, balcony')]], [cam(228, 192, 130)]),
      ];
    case 'shop':
      return [floor(whole(),
        [[40, 40, 260, 40], [260, 40, 260, 300], [40, 300, 40, 40], [260, 300, 200, 300], [100, 300, 40, 300], [190, 80, 190, 160]],
        [[225, 120, t('Till')], [110, 120, t('Shelves')], [150, 260, t('Entrance')]],
        [cam(248, 52, 135), cam(52, 52, 45), cam(150, 290, -90)])];
    case 'street':
      return [floor(t('Frontage'),
        [...box(60, 250, 240, 350), [130, 250, 170, 250]],
        [[150, 310, t('House, building')], [150, 40, t('Across the road')], [150, 150, t('Road')]],
        [cam(70, 240, -75, '6', 10, t('Looks across the road')), cam(230, 240, -165, '4', 7, t('Along the road, to the left'))],
        [[0, 100, 300, 110]])];
    case 'depot':
      return [floor(whole(), [...box(20, 40, 280, 320), [20, 180, 100, 180], [200, 180, 280, 180]],
        [[150, 110, t('Storage')], [150, 260, t('Workshop')]], [cam(32, 52, 45, '2.8', 7), cam(268, 308, -135, '2.8', 7)])];
    case 'free':
      return [emptyFloor(1, t)];
  }
}

export function makePlan(id: TemplateId, t: Translate, note = ''): Plan {
  return { floors: floors(id, t), note };
}
