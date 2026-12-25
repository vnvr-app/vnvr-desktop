import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { PAD, PTZ_RESEND_MS, PtzHold, vectorFor, vectorForKey, zoomVector } from './ptz.ts';

describe('PTZ vectors', () => {
  it('maps the 8 directions to pan and tilt', () => {
    expect(vectorFor('up', 1)).toEqual({ pan: 0, tilt: 1, zoom: 0 });
    expect(vectorFor('down-left', 1)).toEqual({ pan: -1, tilt: -1, zoom: 0 });
    expect(vectorFor('up-right', 0.5)).toEqual({ pan: 0.5, tilt: 0.5, zoom: 0 });
    expect(PAD).toHaveLength(9);
    expect(PAD[4]).toBe('home');
  });

  it('maps keys: arrows pan/tilt, + and - zoom', () => {
    expect(vectorForKey('ArrowLeft')?.pan).toBeLessThan(0);
    expect(vectorForKey('ArrowUp')?.tilt).toBeGreaterThan(0);
    expect(vectorForKey('+')).toEqual(zoomVector(1));
    expect(vectorForKey('-')).toEqual(zoomVector(-1));
    expect(vectorForKey('a')).toBeNull();
  });
});

describe('PtzHold', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('moves at once, resends while held (under 300 ms) and stops once on release', async () => {
    const move = vi.fn(async () => {});
    const stop = vi.fn(async () => {});
    const h = new PtzHold(move, stop, () => {});
    h.start(vectorFor('left'));
    expect(move).toHaveBeenCalledTimes(1);
    expect(PTZ_RESEND_MS).toBeLessThanOrEqual(300);
    vi.advanceTimersByTime(PTZ_RESEND_MS * 3);
    expect(move).toHaveBeenCalledTimes(4);
    h.release();
    h.release();
    vi.advanceTimersByTime(PTZ_RESEND_MS * 3);
    expect(move).toHaveBeenCalledTimes(4);
    expect(stop).toHaveBeenCalledTimes(1);
  });

  it('ends the hold and reports when a move fails', async () => {
    const err = { code: 1104, message: 'PTZ is not supported on this device.' };
    const onerror = vi.fn();
    const move = vi.fn(async () => {
      throw err;
    });
    const stop = vi.fn(async () => {});
    const h = new PtzHold(move, stop, onerror);
    h.start(vectorFor('up'));
    await vi.advanceTimersByTimeAsync(0);
    expect(onerror).toHaveBeenCalledWith(err);
    expect(h.holding).toBe(false);
    vi.advanceTimersByTime(PTZ_RESEND_MS * 3);
    expect(move).toHaveBeenCalledTimes(1);
    h.release();
    expect(stop).not.toHaveBeenCalled();
  });
});
