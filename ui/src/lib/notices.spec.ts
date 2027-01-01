import { describe, expect, it } from 'vitest';
import { noticeAge, noticeTarget, noticeText } from './notices.ts';

describe('noticeTarget', () => {
  it('opens pages and Settings tabs, and ignores unknown links', () => {
    expect(noticeTarget('settings/about')).toEqual({ page: 'settings', tab: 'about' });
    expect(noticeTarget('settings/recording')).toEqual({ page: 'settings', tab: 'recording' });
    expect(noticeTarget('settings/nope')).toEqual({ page: 'settings', tab: 'general' });
    expect(noticeTarget('events/outages')).toEqual({ page: 'events', tab: 'outages' });
    expect(noticeTarget('hub')).toEqual({ page: 'hub' });
    expect(noticeTarget('ai')).toEqual({ page: 'ai' });
    expect(noticeTarget('https://example.com')).toBeNull();
    expect(noticeTarget('')).toBeNull();
    expect(noticeTarget(undefined)).toBeNull();
  });
});

describe('noticeText', () => {
  it('writes each kind from its parameters', () => {
    expect(noticeText({ kind: 'update.available', params: { version: '0.3.0' } }).title).toBe('VNVR 0.3.0 is available');
    expect(noticeText({ kind: 'update.installed', params: { version: '0.3.0' } }).title).toBe('VNVR was updated to 0.3.0');
    expect(noticeText({ kind: 'update.failed', params: { to: '0.3.0', reason: 'Boom.' } })).toEqual({ title: 'The update to 0.3.0 did not finish', body: 'Boom.' });
    expect(noticeText({ kind: 'update.rolledBack', params: { from: '0.2.0', version: '0.3.0' } }).title).toBe('VNVR went back to 0.2.0');
    expect(noticeText({ kind: 'recording.paused', params: {} }).title).toBe('Recording paused: the disk is almost full');
    expect(noticeText({ kind: 'ai.failed', params: { error: 'exit 1' } }).body).toBe('exit 1');
    expect(noticeText({ kind: 'relay.disconnected', params: {} }).body).toBeUndefined();
    expect(noticeText({ kind: 'hub.pairRequest', params: { name: 'Phone' } }).title).toBe('Phone asks to connect to this Hub');
    expect(noticeText({ kind: 'hub.pairRequest', params: {} }).title).toBe('A device asks to connect to this Hub');
    expect(noticeText({ kind: 'scenario.failed', params: { scenario: 'Gate', block: 'http', camera: 'Yard', error: 'The other system could not be reached.', more: '3' } })).toEqual({ title: 'Scenario “Gate” failed at: Call an API', body: 'The other system could not be reached. · Yard · 3 more since the last notice' });
    expect(noticeText({ kind: 'outage.lost', params: { what: 'camera', name: 'Shop', camera: 'Gate', count: '1' } }).title).toBe('Connection lost: Gate (Shop)');
    expect(noticeText({ kind: 'outage.lost', params: { what: 'mixed', name: 'Shop', count: '4', all: '1' } })).toEqual({ title: '4 connections lost at the same time', body: 'No device answers. Check this computer’s network, the router and the switch.' });
    expect(noticeText({ kind: 'outage.back', params: { what: 'device', name: 'Shop', count: '1', for: '3900' } })).toEqual({ title: 'Connected again: Shop', body: 'Away for 1 h 5 min' });
    expect(noticeText({ kind: 'outage.back', params: { what: 'vnvr', name: 'PC', count: '1', for: '600' } }).title).toBe('VNVR is running again');
    expect(noticeText({ kind: 'outage.unstable', params: { what: 'device', name: 'Shop', count: '1' } }).title).toBe('Keeps dropping: Shop');
    expect(noticeText({ kind: 'something.new', params: {} }).title).toBe('Notification');
  });
});

describe('noticeAge', () => {
  const now = Date.parse('2026-12-17T12:00:00Z');
  it('says how long ago, in the language', () => {
    expect(noticeAge('2026-12-17T11:59:30Z', 'en', now)).toBe('Just now');
    expect(noticeAge('2026-12-17T11:55:00Z', 'en', now)).toBe('5 minutes ago');
    expect(noticeAge('2026-12-17T09:00:00Z', 'en', now)).toBe('3 hours ago');
    expect(noticeAge('2026-12-16T09:00:00Z', 'en', now)).toBe('yesterday');
    expect(noticeAge('bad', 'en', now)).toBe('Just now');
  });
});
