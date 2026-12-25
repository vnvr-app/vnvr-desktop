// What the Receive handover screen shows of a package: labels and the choices
// a person has. The decisions themselves are the core's (handover_import.go).

import { t } from './i18n.svelte.ts';
import type { HandoverChange, HandoverItem, HandoverNote, HandoverPreview, ReceiveState } from '../core/index.ts';

/** The largest .vnvrh file that is read (handover.MaxPacket). */
export const MAX_PACKAGE_BYTES = 1 << 20;

/** Left out unless the person ticks it. */
export const pickable = (item: HandoverItem): boolean => item.action === 'duplicate' || item.action === 'readd';

/** An update that changes or removes cameras needs an explicit tick. */
export const needsAcknowledge = (p: HandoverPreview): boolean =>
  p.projects.some((pr) => pr.items.some((i) => i.action === 'change' || i.action === 'remove'));

export function summary(p: HandoverPreview, include: string[]): { added: number; changed: number; removed: number } {
  const items = p.projects.flatMap((pr) => pr.items);
  return {
    added: items.filter((i) => i.action === 'add' || (pickable(i) && include.includes(i.key))).length,
    changed: items.filter((i) => i.action === 'change').length,
    removed: items.filter((i) => i.action === 'remove').length,
  };
}

export function stateLabel(state: ReceiveState): string {
  switch (state) {
    case 'new':
      return t('New');
    case 'update':
      return t('Update');
    case 'old':
      return t('Already received');
    case 'other_installer':
      return t('Another installer');
  }
}

export function noteLabel(note: HandoverNote): string {
  switch (note) {
    case 'no_password':
      return t('No password in this package. Enter it after accepting.');
    case 'rtsp_port':
      return t('This camera uses its own RTSP port, which VNVR on this computer cannot set. Video may not work from outside.');
    case 'kept_by_user':
      return t('What you changed here stays.');
  }
}

export function changeText(c: HandoverChange): string {
  const values = { from: c.from ?? '', to: c.to ?? '' };
  switch (c.field) {
    case 'name':
      return t('Name: {from} → {to}', values);
    case 'address':
      return t('Address: {from} → {to}', values);
    case 'user':
      return t('User name: {from} → {to}', values);
    case 'password':
      return t('The password changes.');
    case 'channel':
      return t('Camera name: {from} → {to}', values);
  }
}
