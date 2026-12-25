// Words for event kinds, shared by the Events page and the playback timeline.

import { t } from './i18n.svelte.ts';
import type { DeviceEvent, EventKind } from '../core/types.ts';
import { humanizeClass } from './ai.ts';

export function kindLabel(k: EventKind): string {
  switch (k) {
    case 'motion':
      return t('Motion');
    case 'line':
      return t('Line crossing');
    case 'intrusion':
      return t('Intrusion');
    case 'videoloss':
      return t('Video loss');
    case 'tamper':
      return t('Tampering');
    case 'person':
      return t('Person');
    case 'vehicle':
      return t('Vehicle');
    case 'violation':
      return t('Violation');
    default:
      return t('Other');
  }
}

/** A detector class: the standard ones translated, a custom one as written ("no-helmet" -> "No helmet"). */
export function classLabel(c: string): string {
  switch (c) {
    case 'person':
      return t('Person');
    case 'bicycle':
      return t('Bicycle');
    case 'car':
      return t('Car');
    case 'motorcycle':
    case 'motorbike':
      return t('Motorcycle');
    case 'bus':
      return t('Bus');
    case 'truck':
      return t('Truck');
    default:
      return humanizeClass(c);
  }
}

/** What an event is called: who was recognised, by name; an AI detection of a custom class shows the class name. */
export function eventLabel(e: DeviceEvent): string {
  if (e.people?.length) return e.people.map((p) => p.name).join(', ');
  if (e.source === 'ai' && e.kind === 'other' && e.raw) return classLabel(e.raw);
  if (e.kind === 'videoloss' && e.raw === 'NetMonitorAbort') return t('Disconnected');
  if (e.kind === 'violation' && e.raw) return `${t('Violation')}: ${ruleTypeLabel(e.raw)}`;
  return kindLabel(e.kind);
}

/** An AI rule type. */
export function ruleTypeLabel(type: string): string {
  switch (type) {
    case 'line_cross':
      return t('Crossing a line');
    case 'loiter':
      return t('Loitering');
    case 'parked':
      return t('Parked too long');
    case 'crowd':
      return t('Crowd');
    case 'unknown_vehicle':
      return t('Vehicle not on the list');
    case 'no_stopping':
      return t('No stopping');
    case 'no_parking':
      return t('No parking');
    case 'wrong_way':
      return t('Wrong way');
    case 'solid_line':
      return t('Crossing a solid line');
    case 'red_light':
      return t('Running a red light');
    case 'no_helmet':
      return t('No helmet');
    case 'speeding':
      return t('Speeding');
    default:
      return type;
  }
}
