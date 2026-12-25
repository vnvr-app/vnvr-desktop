import { describe, expect, it } from 'vitest';
import { insertInSlot, inOrder, moveInList,
  siblingKey,
  addRow,
  pageSize,
  removeRow,
  tileAt,
  fitCells,
  ALL_LAYOUTS,
  TEMPLATES,
  addAllToSlots,
  addToSlots,
  isBigTile,
  parseViews,
  tileCount,
  filledSlots,
  layoutFor,
  placeInSlot,
  reconcileSlots,
  removeFromSlots,
  slotPages,
  clampPage,
  keyOf,
  pageCount,
  pageSlots,
  parseKey,
  parseLayout,
  parseTourSeconds,
  streamFor,
  tileForDigit,
} from './wall.ts';
import { makeChannel } from '../core/mock/fixtures.ts';
import type { Device } from '../core/types.ts';

const keys = (n: number) => Array.from({ length: n }, (_, i) => `d:${i + 1}`);

function dev(id: string, channels: number): Device {
  return {
    id,
    name: id,
    host: '192.168.1.2',
    port: 80,
    info: { vendor: 'onvif', channelCount: channels },
    channels: Array.from({ length: channels }, (_, i) => makeChannel(i + 1, `C${i + 1}`)),
  };
}

describe('keys', () => {
  it('round-trips device ids that contain colons', () => {
    expect(parseKey(keyOf('a:b', 12))).toEqual({ deviceId: 'a:b', channel: 12 });
  });
});

describe('layout and paging', () => {
  it('parses stored layouts and falls back', () => {
    expect(parseLayout('9')).toBe('9');
    expect(parseLayout('c1+12')).toBe('c1+12');
    expect(parseLayout('5')).toBe('4');
    expect(parseLayout('toString')).toBe('4');
    expect(parseLayout(null, '16')).toBe('16');
  });

  it('counts pages, at least one', () => {
    expect(pageCount(0, 4)).toBe(1);
    expect(pageCount(16, 16)).toBe(1);
    expect(pageCount(17, 16)).toBe(2);
    expect(pageCount(25, 9)).toBe(3);
  });

  it('clamps and wraps pages', () => {
    expect(clampPage(5, 10, 4)).toBe(2);
    expect(clampPage(-1, 10, 4)).toBe(0);
  });

  it('fills the last page with empty slots', () => {
    expect(pageSlots(keys(10), 4, 2)).toEqual(['d:9', 'd:10', null, null]);
    expect(pageSlots(keys(10), 9, 0)).toHaveLength(9);
    expect(pageSlots([], 1, 0)).toEqual([null]);
  });

  it('uses the main stream only for a single camera', () => {
    expect(streamFor('1')).toBe('main');
    expect(streamFor('4')).toBe('sub');
    expect(streamFor('16')).toBe('sub');
  });

  it('maps number keys to tiles on the page', () => {
    expect(tileForDigit(1, 4)).toBe(0);
    expect(tileForDigit(4, 4)).toBe(3);
    expect(tileForDigit(5, 4)).toBeNull();
    expect(tileForDigit(9, 16)).toBe(8);
    expect(tileForDigit(0, 16)).toBeNull();
  });

  it('parses the tour interval', () => {
    expect(parseTourSeconds('20')).toBe(20);
    expect(parseTourSeconds('')).toBe(0);
    expect(parseTourSeconds('-3')).toBe(0);
    expect(parseTourSeconds('abc')).toBe(0);
  });
});

describe('play one recorder', () => {
  it('picks the smallest grid that holds every channel', () => {
    expect(layoutFor(1)).toBe('1');
    expect(layoutFor(3)).toBe('4');
    expect(layoutFor(8)).toBe('9');
    expect(layoutFor(16)).toBe('16');
    expect(layoutFor(32)).toBe('16');
  });
});

describe('the user\'s wall (slots)', () => {
  it('starts with one empty page', () => {
    expect(slotPages([], 4)).toBe(1);
    expect(filledSlots([])).toEqual([]);
  });

  it('adds to the first empty slot of the page, then anywhere, then at the end', () => {
    expect(addToSlots([], 'a:1', 4, 0)).toEqual({ slots: ['a:1'], index: 0 });
    expect(addToSlots(['a:1', null, 'a:3'], 'b:1', 4, 0)).toEqual({ slots: ['a:1', 'b:1', 'a:3'], index: 1 });
    expect(addToSlots(['a:1', null, 'a:3'], 'b:1', 4, 1)).toEqual({ slots: ['a:1', null, 'a:3', null, 'b:1'], index: 4 });
    expect(addToSlots(['a:1', 'a:2'], 'b:1', 1, 0)).toEqual({ slots: ['a:1', 'a:2', 'b:1'], index: 2 });
  });

  it('leaves a channel already on the wall where it is', () => {
    expect(addToSlots([null, 'a:1'], 'a:1', 4, 0)).toEqual({ slots: [null, 'a:1'], index: 1 });
  });

  it('a new page appears only when the last one is full', () => {
    expect(slotPages(['a', 'b', 'c'], 4)).toBe(1);
    expect(slotPages(['a', 'b', 'c', 'd'], 4)).toBe(2);
  });

  it('dropping swaps with the channel in the slot, or moves into an empty one', () => {
    expect(placeInSlot(['a', 'b', 'c'], 'c', 0)).toEqual(['c', 'b', 'a']);
    expect(placeInSlot(['a', null, 'c'], 'a', 1)).toEqual([null, 'a', 'c']);
    expect(placeInSlot(['a'], 'x', 3)).toEqual(['a', null, null, 'x']);
    expect(placeInSlot(['a', 'b'], 'x', 0)).toEqual(['x', 'b']);
  });

  it('removing empties the slot and trims the end', () => {
    expect(removeFromSlots(['a', 'b', 'c'], 'b')).toEqual(['a', null, 'c']);
    expect(removeFromSlots(['a', null, 'c'], 'c')).toEqual(['a']);
  });

  it('removed channels empty their slot; new channels are not added', () => {
    expect(reconcileSlots(['a:1', 'gone:1', 'a:2', 'a:1'], [dev('a', 3)])).toEqual(['a:1', null, 'a:2']);
  });
});

describe('templates', () => {
  it('every tile lies inside the grid and no two tiles overlap', () => {
    for (const id of ALL_LAYOUTS) {
      const t = TEMPLATES[id];
      const seen = new Set<string>();
      for (const tile of t.tiles) {
        expect(tile.x + tile.w).toBeLessThanOrEqual(t.cols);
        expect(tile.y + tile.h).toBeLessThanOrEqual(t.rows);
        for (let x = tile.x; x < tile.x + tile.w; x++)
          for (let y = tile.y; y < tile.y + tile.h; y++) {
            expect(seen.has(`${x},${y}`)).toBe(false);
            seen.add(`${x},${y}`);
          }
      }
      expect(seen.size).toBe(t.cols * t.rows);
    }
  });

  it('counts the cameras of each template; the big tile comes first', () => {
    expect(tileCount('1+5')).toBe(6);
    expect(tileCount('1+7')).toBe(8);
    expect(tileCount('c1+4')).toBe(5);
    expect(tileCount('c1+12')).toBe(13);
    expect(tileCount('2+8')).toBe(10);
    expect(isBigTile('c1+12', 0)).toBe(true);
    expect(isBigTile('c1+12', 1)).toBe(false);
    expect(isBigTile('9', 0)).toBe(false);
  });

  it('the centre template puts its big tile in the middle', () => {
    expect(TEMPLATES['c1+4'].tiles[0]).toEqual({ x: 1, y: 0, w: 2, h: 2 });
    expect(TEMPLATES['c1+4'].tiles.slice(1).map((t) => t.x)).toEqual([0, 3, 0, 3]);
  });
});

describe('a whole recorder onto the wall', () => {
  it('fills free tiles in turn and reports the first', () => {
    expect(addAllToSlots(['x', null], ['a', 'b', 'c'], 4, 0)).toEqual({ slots: ['x', 'a', 'b', 'c'], first: 1 });
    expect(addAllToSlots(['a'], ['a', 'b'], 4, 0)).toEqual({ slots: ['a', 'b'], first: 0 });
  });
});

describe('saved views', () => {
  it('reads views and drops malformed ones', () => {
    expect(parseViews([{ id: 'v1', name: 'Gate', layout: '1+5', slots: ['a', '', 3, null] }, { name: 'no id' }, null])).toEqual([
      { id: 'v1', name: 'Gate', layout: '1+5', slots: ['a'], extraRows: 0 },
    ]);
    expect(parseViews('x')).toEqual([]);
  });
});

describe('fitCells', () => {
  it('fills the width when the box is wide enough to be tall', () => {
    expect(fitCells(1608, 2000, 2, 2, 8)).toEqual({ cellW: 800, cellH: 450, width: 1608, height: 908 });
  });
  it('fills the height in a wide box and keeps 16:9', () => {
    const f = fitCells(3000, 908, 2, 2, 8);
    expect(f).toEqual({ cellW: 800, cellH: 450, width: 1608, height: 908 });
  });
  it('gives nothing for an empty box', () => {
    expect(fitCells(0, 500, 2, 2, 8).cellW).toBe(0);
  });
});

describe('rows added below a template', () => {
  it('a page holds the template plus each added row', () => {
    expect(pageSize('4', 0)).toBe(4);
    expect(pageSize('4', 2)).toBe(8);
    expect(pageSize('c1+4', 1)).toBe(9);
  });

  it('an added row sits under the template, one small tile per column', () => {
    expect(tileAt('c1+4', 1, 5)).toEqual({ x: 0, y: 2, w: 1, h: 1 });
    expect(tileAt('c1+4', 1, 8)).toEqual({ x: 3, y: 2, w: 1, h: 1 });
    expect(tileAt('c1+4', 1, 9)).toBeUndefined();
    expect(tileAt('4', 0, 0)).toEqual(TEMPLATES['4'].tiles[0]);
  });

  it('adding a row grows every page at its end, so no camera moves', () => {
    const slots = ['a:1', 'a:2', 'a:3', 'a:4', 'b:1'];
    expect(addRow(slots, 4, 2)).toEqual(['a:1', 'a:2', 'a:3', 'a:4', null, null, 'b:1']);
    expect(addRow(['a:1'], 4, 2)).toEqual(['a:1']);
  });

  it('only a row empty on every page can be dropped', () => {
    const slots = ['a:1', 'a:2', 'a:3', 'a:4', null, null, 'b:1'];
    expect(removeRow(slots, 6, 2, 4)).toEqual(['a:1', 'a:2', 'a:3', 'a:4', 'b:1']);
    expect(removeRow(['a:1', null, null, null, 'x:1'], 6, 2, 4)).toBeNull();
  });

  it('saved views read their added rows, clamped', () => {
    const [v, w] = parseViews([
      { id: 'a', name: 'A', layout: '4', slots: [], extraRows: 3 },
      { id: 'b', name: 'B', layout: '4', slots: [], extraRows: -2 },
    ]);
    expect(v.extraRows).toBe(3);
    expect(w.extraRows).toBe(0);
  });
});

describe('inserting on the wall', () => {
  it('pushes cameras along up to the first empty slot', () => {
    expect(insertInSlot(['a', 'b', null, 'c'], 'x', 0)).toEqual(['x', 'a', 'b', 'c']);
    expect(insertInSlot(['a', 'b'], 'x', 1)).toEqual(['a', 'x', 'b']);
    expect(insertInSlot(['a'], 'x', 3)).toEqual(['a', null, null, 'x']);
  });
  it('reorders a camera already on the wall', () => {
    expect(insertInSlot(['a', 'b', 'c', 'd'], 'd', 1)).toEqual(['a', 'd', 'b', 'c']);
    expect(insertInSlot(['a', 'b', 'c', 'd'], 'a', 3)).toEqual(['b', 'c', 'd', 'a']);
    expect(insertInSlot(['a', 'b', 'c'], 'a', 1)).toEqual(['b', 'a', 'c']);
    expect(insertInSlot(['a', 'b'], 'b', 1)).toEqual(['a', 'b']);
  });
});

describe('siblingKey', () => {
  const chs = [{ index: 1 }, { index: 2 }, { index: 5 }];
  it('steps through the recorder, wrapping around', () => {
    expect(siblingKey(chs, 'nvr:1', 1)).toBe('nvr:2');
    expect(siblingKey(chs, 'nvr:5', 1)).toBe('nvr:1');
    expect(siblingKey(chs, 'nvr:1', -1)).toBe('nvr:5');
    expect(siblingKey(chs, 'a:b:2', 1)).toBe('a:b:5');
  });
  it('has none for a single camera or an unknown channel', () => {
    expect(siblingKey([{ index: 1 }], 'cam:1', 1)).toBeNull();
    expect(siblingKey(chs, 'nvr:9', 1)).toBeNull();
  });
});

describe('one recorder arranged by hand', () => {
  it('keeps the saved order, new cameras last, gone ones dropped', () => {
    expect(inOrder(['a', 'b', 'c'], ['c', 'x', 'a'])).toEqual(['c', 'a', 'b']);
    expect(inOrder(['a', 'b'], undefined)).toEqual(['a', 'b']);
  });
  it('moves a camera and lets the others make room, or swaps', () => {
    expect(moveInList(['a', 'b', 'c', 'd'], 'd', 1, false)).toEqual(['a', 'd', 'b', 'c']);
    expect(moveInList(['a', 'b', 'c', 'd'], 'a', 2, false)).toEqual(['b', 'c', 'a', 'd']);
    expect(moveInList(['a', 'b', 'c'], 'c', 0, true)).toEqual(['c', 'b', 'a']);
    expect(moveInList(['a', 'b'], 'x', 0, false)).toEqual(['a', 'b']);
  });
});
