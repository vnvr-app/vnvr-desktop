import { afterEach, describe, expect, it, vi } from 'vitest';
import { decoding, parseDecodings } from './decoding.svelte.ts';

afterEach(() => vi.unstubAllGlobals());

describe('stored choices', () => {
  it('keeps only what it knows', () => {
    expect(parseDecodings('{"a:1":"direct","a:2":"converted","a:3":"auto","a:4":7}')).toEqual({ 'a:1': 'direct', 'a:2': 'converted' });
    for (const bad of [null, '', 'x', '[]', 'null']) expect(parseDecodings(bad)).toEqual({});
  });
});

describe('choices', () => {
  it('are kept per camera, and auto is no choice', () => {
    expect(decoding.of('d:1')).toBe('auto');
    decoding.set('d:1', 'converted');
    expect(decoding.of('d:1')).toBe('converted');
    expect(decoding.of('d:2')).toBe('auto');
    expect(parseDecodings(localStorage.getItem('vnvr.live.decoding'))).toEqual({ 'd:1': 'converted' });
    decoding.set('d:1', 'auto');
    expect(localStorage.getItem('vnvr.live.decoding')).toBe('{}');
  });

  it('knows which streams do not decode here', () => {
    vi.stubGlobal('MediaSource', { isTypeSupported: () => true });
    expect(decoding.plays('d:3', 'main')).toBe(true);
    decoding.failed('d:3', 'main', { code: 4, pictures: false, steady: false });
    expect(decoding.plays('d:3', 'main')).toBe(false);
    expect(decoding.plays('d:3', 'sub')).toBe(true);
    // H.264 is counted apart: once can be an accident, twice in a row is the stream.
    const broke = { code: 3, pictures: true, steady: false };
    expect(decoding.brokeOn('d:4', 'sub', broke)).toBe(false);
    expect(decoding.brokeOn('d:4', 'sub', { ...broke, steady: true })).toBe(false);
    expect(decoding.brokeOn('d:4', 'sub', broke)).toBe(true);
    expect(decoding.repair('d:4', 'sub')).toBe(1);
    expect(decoding.repair('d:4', 'main')).toBe(0);
    expect(decoding.unrepaired('d:4', 'sub')).toBe(true);
    expect(decoding.repair('d:4', 'sub')).toBe(2);
    expect(decoding.unrepaired('d:4', 'sub')).toBe(false);
    expect(decoding.repair('d:4', 'sub')).toBe(0);
    decoding.forget('d:3');
    expect(decoding.plays('d:3', 'main')).toBe(true);
  });

  it('repairs glued H.264 from the first picture on, and still has the stronger repair', () => {
    expect(decoding.glued('d:9', 'sub')).toBe(true);
    expect(decoding.repair('d:9', 'sub')).toBe(1);
    expect(decoding.glued('d:9', 'sub')).toBe(false);
    expect(decoding.unrepaired('d:9', 'sub')).toBe(true);
    expect(decoding.repair('d:9', 'sub')).toBe(2);
  });

  it('shows pictures when "converted" was chosen and fails, not when "direct" was', () => {
    decoding.set('d:10', 'converted');
    expect(decoding.compat('d:10', 'sub')).toBe(false);
    expect(decoding.useCompat('d:10', 'sub')).toBe(true);
    expect(decoding.compat('d:10', 'sub')).toBe(true);
    // Chosen again: converting is tried again.
    decoding.set('d:10', 'converted');
    expect(decoding.compat('d:10', 'sub')).toBe(false);
    decoding.set('d:10', 'direct');
    expect(decoding.useCompat('d:10', 'sub')).toBe(false);
    expect(decoding.compat('d:10', 'sub')).toBe(false);
  });
});
