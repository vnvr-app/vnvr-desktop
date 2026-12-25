import { describe, expect, it } from 'vitest';
import { onFound, percent, plainNotes, readAutoCheck, shellText, versionLabel, AUTO_CHECK_KEY, updates } from './updates.svelte.ts';

describe('updates', () => {
  it('checks at start-up unless turned off', () => {
    const store = (v: string | null) => ({ getItem: (k: string) => (k === AUTO_CHECK_KEY ? v : null) });
    expect(readAutoCheck(store(null))).toBe(true);
    expect(readAutoCheck(store('true'))).toBe(true);
    expect(readAutoCheck(store('false'))).toBe(false);
    expect(readAutoCheck(undefined)).toBe(true);
  });

  it('shows download progress as a whole percentage', () => {
    expect(percent(null)).toBeNull();
    expect(percent({ downloaded: 10, total: null })).toBeNull();
    expect(percent({ downloaded: 1, total: 3 })).toBe(33);
    expect(percent({ downloaded: 5, total: 4 })).toBe(100);
  });

  it('keeps unknown shell messages as they are', () => {
    expect(shellText('The update was not installed.')).toBe('The update was not installed.');
    expect(shellText('error sending request')).toBe('error sending request');
  });

  it('does nothing outside the app', async () => {
    expect(updates.supported).toBe(false);
    await updates.check();
    expect(updates.checking).toBe(false);
    expect(updates.available).toBeNull();
  });

  it('labels the version for the top bar', () => {
    expect(versionLabel('0.1.0')).toBe('v0.1.0');
    expect(versionLabel('v0.2.0-beta.1')).toBe('v0.2.0-beta.1');
    expect(versionLabel('')).toBe('');
  });

  it('knows its version in the browser preview too', () => {
    expect(updates.appVersion).toMatch(/^\d+\.\d+\.\d+/);
  });

  it('shows release notes without Markdown marks', () => {
    expect(plainNotes('First line.\r\n\n**Live**\n- a **b** c\n\n---\n\n## English\nText')).toBe('First line.\n\nLive\n- a b c\n\nEnglish\nText');
  });
});

describe('required updates', () => {
  const found = { version: '0.6.0', currentVersion: '0.5.1', notes: null, date: null, skipped: true };

  it('are shown however they were found, even with automatic checks off', () => {
    const off = { auto: true, background: true, autoCheck: false };
    expect(onFound({ ...found, required: {} }, off)).toEqual({ show: true, dialog: true });
    expect(onFound(found, off)).toEqual({ show: false, dialog: false });
  });

  it('leave ordinary updates as they were', () => {
    const auto = { auto: true, background: false, autoCheck: true };
    expect(onFound(found, auto)).toEqual({ show: true, dialog: false });
    expect(onFound({ ...found, skipped: false }, auto)).toEqual({ show: true, dialog: true });
    expect(onFound(found, { ...auto, auto: false })).toEqual({ show: true, dialog: true });
    expect(onFound(null, auto)).toEqual({ show: false, dialog: false });
  });
});
