import { beforeEach, describe, expect, it } from 'vitest';
import { LAYOUTS, tileCount } from './wall.ts';
import { LATER_PAGES, LayoutKey, PAGES, parseFlag } from './layout.ts';
import { app } from './app.svelte.ts';

describe('layout settings', () => {
  it('parses stored flags with a fallback', () => {
    expect(parseFlag('true', false)).toBe(true);
    expect(parseFlag('false', true)).toBe(false);
    expect(parseFlag(null, true)).toBe(true);
    expect(parseFlag('maybe', false)).toBe(false);
  });

  it('uses the agreed settings keys', () => {
    expect(LayoutKey).toEqual({ devicesCollapsed: 'ui.layout.devicesCollapsed', inspectorOpen: 'ui.layout.inspectorOpen', tileInfo: 'ui.layout.tileInfo' });
  });

  it('has every rail destination, later ones marked', () => {
    expect(PAGES).toEqual(['home', 'live', 'playback', 'events', 'ai', 'hub', 'tools', 'site', 'settings', 'account']);
    expect(LATER_PAGES).not.toContain('live');
    expect(LATER_PAGES).not.toContain('settings');
    expect(LATER_PAGES).not.toContain('events');
  });
});

describe('wall state', () => {
  beforeEach(() => {
    app.setWallSlots(Array.from({ length: 20 }, (_, i) => `d:${i + 1}`));
    app.wallDevice = null;
    app.wallCols = 0;
    app.layout = '4';
    app.wallPage = 0;
    app.selected = null;
    app.maximized = null;
    app.streamOverride = {};
  });

  it('selecting a channel brings its page into view', () => {
    app.pick('d:10');
    expect(app.selected).toBe('d:10');
    expect(app.wallPage).toBe(2);
  });

  it('the device list puts a camera on the wall, in the first empty tile of the page', () => {
    app.removeFromWall('d:2');
    app.pick('d:30', true);
    expect(app.wallSlots[1]).toBe('d:30');
    expect(app.selected).toBe('d:30');
    expect(app.maximized).toBeNull();
    // Already on the wall: it stays where it is.
    app.pick('d:30', true);
    expect(app.wallSlots.filter((k) => k === 'd:30')).toHaveLength(1);
  });

  it('a full page sends the new camera to the next free tile and shows that page', () => {
    app.pick('d:31', true);
    expect(app.wallSlots[20]).toBe('d:31');
    expect(app.wallPage).toBe(5);
  });

  it('while a camera is maximized, the picked one takes its place without reloading the stream', () => {
    app.toggleMaximize('d:6');
    app.pick('d:7', true);
    expect(app.maximized).toBe('d:7');
    expect(app.streamOf('d:7')).toBe('sub');
  });

  it('opening a camera that is not on the wall shows it alone and leaves the wall as it is', () => {
    const before = [...app.wallSlots];
    app.pick('d:40');
    expect(app.maximized).toBe('d:40');
    expect(app.wallSlots).toEqual(before);
  });

  it('taking a camera off the wall leaves its tile empty', () => {
    app.removeFromWall('d:3');
    expect(app.wallSlots[2]).toBeNull();
    expect(app.wallSlots[3]).toBe('d:4');
  });

  it('one recorder on its own, then back to the user\'s wall and grid', () => {
    app.devices = [{ id: 'nvr', name: 'NVR', channels: Array.from({ length: 6 }, (_, i) => ({ index: i + 1, name: `C${i + 1}`, online: true })) } as never];
    app.playDevice('nvr');
    expect(app.deviceKeys).toHaveLength(6);
    expect(app.layout).toBe('9');
    app.showAllDevices();
    expect(app.wallDevice).toBeNull();
    expect(app.layout).toBe('4');
    app.devices = [];
  });

  it('maximize grows the tile in place: same page, same stream', () => {
    app.pick('d:6');
    const page = app.wallPage;
    app.toggleMaximize();
    expect(app.maximized).toBe('d:6');
    expect(app.wallLayout).toBe('1');
    expect(app.streamOf('d:6')).toBe('sub');
    expect(app.wallPage).toBe(page);
    app.toggleMaximize();
    expect(app.maximized).toBeNull();
    expect(app.wallPage).toBe(page);
    expect(app.streamOf('d:6')).toBe('sub');
  });

  it('columns mode and pins', () => {
    app.setWallCols(3);
    expect(app.streamOf('d:2')).toBe('sub');
    app.togglePin('d:5');
    expect(app.pinned).toContain('d:5');
    app.togglePin('d:5');
    expect(app.pinned).not.toContain('d:5');
    app.setWallCols(0);
  });

  it('a stream picked by hand wins over the layout default', () => {
    app.setStream('d:1', 'main');
    expect(app.streamOf('d:1')).toBe('main');
    expect(app.streamOf('d:2')).toBe('sub');
  });

  it('changing the layout keeps the selected camera on screen', () => {
    app.pick('d:18');
    for (const l of LAYOUTS) {
      app.changeLayout(l);
      expect(app.wallPage).toBe(Math.floor(17 / tileCount(l)));
    }
  });

  it('remembers the panel toggles in memory', () => {
    app.setDevicesCollapsed(true);
    app.setInspectorOpen(false);
    expect(app.devicesCollapsed).toBe(true);
    expect(app.inspectorOpen).toBe(false);
  });

  it('marks PTZ unavailable per channel', () => {
    app.markPtzUnavailable('d:3');
    expect(app.ptzUnavailable['d:3']).toBe(true);
    expect(app.ptzUnavailable['d:4']).toBeUndefined();
  });

  it('a replaced tile cannot clear the status its successor reported', () => {
    const oldTile = {};
    const newTile = {};
    app.setLiveStatus('d:7', 'connecting', oldTile);
    app.setLiveStatus('d:7', 'playing', newTile);
    app.setLiveStatus('d:7', null, oldTile); // old tile unmounts late
    expect(app.liveStatus['d:7']).toBe('playing');
    app.setLiveStatus('d:7', null, newTile);
    expect(app.liveStatus['d:7']).toBeUndefined();
  });
});

describe('templates and saved views', () => {
  beforeEach(() => {
    localStorage.clear();
    app.wallDevice = null;
    app.wallCols = 0;
    app.streamOverride = {};
    app.openViews('4');
  });

  it('the first run gets one empty view on the grid from settings', () => {
    expect(app.views).toHaveLength(1);
    expect(app.wallSlots).toEqual([]);
    expect(app.layout).toBe('4');
  });

  it('only a square grid is saved to the core setting, a template stays in the view', async () => {
    const sent: [string, string][] = [];
    const before = app.core;
    app.core = { setSetting: async (k: string, v: string) => void sent.push([k, v]) } as never;
    try {
      await app.setLayout('c1+4');
      await app.setLayout('9');
    } finally {
      app.core = before;
    }
    expect(sent).toEqual([['ui.wall.layout', '9']]);
    expect(app.coreError).toBeNull();
  });

  it('an added row holds more cameras on the page and only an empty one can go', () => {
    app.setWallSlots(['d:1', 'd:2', 'd:3', 'd:4']);
    app.addWallRow();
    expect(app.extraRows).toBe(1);
    expect(app.perPage).toBe(6);
    app.addToWall('d:5');
    expect(app.wallSlots[4]).toBe('d:5');
    expect(app.wallPage).toBe(0);
    expect(app.removeWallRow(0)).toBe(false);
    app.removeFromWall('d:5');
    expect(app.removeWallRow(0)).toBe(true);
    expect(app.extraRows).toBe(0);
    expect(app.currentView?.extraRows).toBe(0);
  });

  it('a big tile of a template plays the main stream, small ones the sub stream', () => {
    app.setLayout('c1+12');
    app.setWallSlots(['d:1', 'd:2']);
    expect(app.streamOf('d:1')).toBe('main');
    expect(app.streamOf('d:2')).toBe('sub');
  });

  it('each view keeps its own template and cameras, and survives a restart', () => {
    const first = app.viewId;
    app.setLayout('1+5');
    app.setWallSlots(['d:1']);
    app.createView();
    expect(app.viewId).not.toBe(first);
    expect(app.wallSlots).toEqual([]);
    app.setWallSlots(['d:9']);
    app.switchView(first);
    expect(app.layout).toBe('1+5');
    expect(app.wallSlots).toEqual(['d:1']);
    app.openViews('4'); // as after a restart
    expect(app.views).toHaveLength(2);
    expect(app.viewId).toBe(first);
    expect(app.wallSlots).toEqual(['d:1']);
  });

  it('renames, and deletes all but the last view', () => {
    app.renameView(app.viewId, '  Gate  ');
    expect(app.currentView?.name).toBe('Gate');
    app.deleteView(app.viewId);
    expect(app.views).toHaveLength(1);
    app.createView();
    const second = app.viewId;
    app.deleteView(second);
    expect(app.views).toHaveLength(1);
    expect(app.currentView?.name).toBe('Gate');
  });

  it('the default view opens when going to Live, and at start', () => {
    const first = app.viewId;
    app.toggleDefaultView(first);
    app.createView();
    expect(app.viewId).not.toBe(first);
    app.page = 'home';
    app.page = 'live';
    expect(app.viewId).toBe(first);
    // Already on Live: switching views by hand is not undone.
    app.switchView(app.views[1].id);
    app.page = 'live';
    expect(app.viewId).toBe(app.views[1].id);
    app.openViews('4'); // restart
    expect(app.viewId).toBe(first);
    // Only one default; deleting it clears it.
    app.toggleDefaultView(app.views[1].id);
    expect(app.defaultViewId).toBe(app.views[1].id);
    app.deleteView(app.views[1].id);
    expect(app.defaultViewId).toBe('');
    app.page = 'home';
  });

  it('a wall saved before views existed becomes the first view', () => {
    localStorage.clear();
    localStorage.setItem('vnvr.wall.slots', JSON.stringify(['d:3', null, 'd:4']));
    app.openViews('9');
    expect(app.wallSlots).toEqual(['d:3', null, 'd:4']);
    expect(app.layout).toBe('9');
  });

  it('adds a whole recorder, then takes it off', () => {
    app.devices = [{ id: 'nvr', name: 'NVR', channels: [1, 2, 3].map((i) => ({ index: i, name: `C${i}`, online: true })) } as never];
    app.setWallSlots(['x:1']);
    app.addDeviceToWall('nvr');
    expect(app.wallSlots).toEqual(['x:1', 'nvr:1', 'nvr:2', 'nvr:3']);
    app.removeDeviceFromWall('nvr');
    expect(app.wallSlots).toEqual(['x:1']);
    app.devices = [];
  });
});

describe('camera groups on the wall', () => {
  const cam = (id: string, groupId?: string) => ({ id, name: id, host: id, port: 554, info: { vendor: 'rtsp' as const, channelCount: 1 }, channels: [{ index: 1, name: id, online: true, main: {}, sub: {}, hasPtz: false, hasAudio: false }], ...(groupId ? { groupId } : {}) });
  beforeEach(() => {
    app.devices = [cam('a', 'g1'), cam('b'), cam('c', 'g1')];
    app.groups = [{ id: 'g1', name: 'Kho' }];
    app.setWallSlots([]);
    app.wallDevice = null;
    app.wallCols = 0;
    app.layout = '4';
    app.selected = null;
    app.maximized = null;
  });

  it('plays only a group’s cameras, adds them to the wall and takes them off', () => {
    expect(app.wallUnit('g:g1')).toEqual({ id: 'g:g1', name: 'Kho', keys: ['a:1', 'c:1'] });
    app.playDevice('g:g1');
    expect(app.wallDevice).toBe('g:g1');
    expect(app.deviceKeys).toEqual(['a:1', 'c:1']);
    // Picking a camera of another unit leaves the group view.
    app.pick('b:1');
    expect(app.wallDevice).toBeNull();
    app.addDeviceToWall('g:g1');
    expect(app.wallSlots.filter(Boolean)).toEqual(['a:1', 'c:1']);
    app.removeDeviceFromWall('g:g1');
    expect(app.wallSlots.filter(Boolean)).toEqual([]);
    expect(app.wallUnit('g:none')).toBeUndefined();
  });
});
