import { describe, expect, it } from 'vitest';
import { changeText, needsAcknowledge, pickable, summary } from './handover.ts';
import type { HandoverItem, HandoverPreview } from '../core/index.ts';

const item = (key: string, action: HandoverItem['action']): HandoverItem => ({ key, action, name: key });

const preview = (...items: HandoverItem[]): HandoverPreview => ({
  importId: 'i', plan: 'p', installer: { name: 'Tú', keepsPassword: false }, fingerprint: '', receiverFingerprint: '', known: false, keyChanged: false,
  projects: [{ id: 'p1', name: 'Nhà', revision: 1, state: 'new', items }],
});

describe('receive handover', () => {
  it('counts a duplicate or removed-by-you camera only when ticked', () => {
    const p = preview(item('a', 'add'), item('b', 'duplicate'), item('c', 'readd'), item('d', 'unsupported'));
    expect(pickable(p.projects[0].items[1])).toBe(true);
    expect(summary(p, [])).toEqual({ added: 1, changed: 0, removed: 0 });
    expect(summary(p, ['b', 'c', 'd'])).toEqual({ added: 3, changed: 0, removed: 0 });
  });

  it('asks for a tick before an update changes or removes a camera', () => {
    expect(needsAcknowledge(preview(item('a', 'add'), item('b', 'same')))).toBe(false);
    expect(needsAcknowledge(preview(item('a', 'change')))).toBe(true);
    expect(needsAcknowledge(preview(item('a', 'remove')))).toBe(true);
  });

  it('never shows a password', () => {
    expect(changeText({ field: 'password' })).toBe('The password changes.');
    expect(changeText({ field: 'address', from: '192.168.1.64:80', to: '192.168.1.65:80' })).toBe('Address: 192.168.1.64:80 → 192.168.1.65:80');
  });
});
