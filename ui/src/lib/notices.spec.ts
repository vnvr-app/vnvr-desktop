import { describe, expect, it } from 'vitest';
import { noticeAge, noticeTarget, noticeText } from './notices.ts';

describe('noticeTarget', () => {
  it('opens pages and Settings tabs, and ignores unknown links', () => {
    expect(noticeTarget('settings/about')).toEqual({ page: 'settings', tab: 'about' });
    expect(noticeTarget('settings/recording')).toEqual({ page: 'settings', tab: 'recording' });
    expect(noticeTarget('settings/nope')).toEqual({ page: 'settings', tab: 'general' });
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
