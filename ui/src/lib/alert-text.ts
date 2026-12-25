// Words for alert rules and checks, in the user's language.

import { t } from './i18n.svelte.ts';
import { kindLabel } from './event-labels.ts';
import { scheduleHours, WEEK_HOURS } from './alert-rules.ts';
import type { AISensitivity, AlertPart, AlertResult, AlertScope, NotifyProviderId } from '../core/types.ts';

/** "Camera alerts" / "AI alerts": the section a part belongs to. */
export function scopeLabel(s: AlertScope): string {
  return s === 'ai' ? t('AI alerts') : t('Camera alerts');
}

/** A provider's name, as on its card. */
export function providerName(p: NotifyProviderId): string {
  switch (p) {
    case 'telegram':
      return 'Telegram';
    case 'zalo':
      return 'Zalo';
    default:
      return t('Webhook');
  }
}

export function sensitivityLabel(s: AISensitivity): string {
  switch (s) {
    case 'low':
      return t('Low');
    case 'high':
      return t('High');
    default:
      return t('Medium');
  }
}

/** What happened to an event, for the "Recent checks" list. */
export function resultLabel(r: AlertResult): string {
  switch (r) {
    case 'sent':
      return t('Sent');
    case 'no-rule':
      return t('No alert rule for this camera');
    case 'rule-off':
      return t('Alerts off for this camera');
    case 'kind':
      return t('Kind not chosen');
    case 'zone':
      return t('Outside the chosen zones');
    case 'schedule':
      return t('Outside the alert hours');
    case 'stale':
      return t('Too old');
    case 'cooldown':
      return t('Waiting after the last alert');
    case 'no-provider':
      return t('Matched, but no notification channel is on');
    case 'quiet':
      return t('Matched, in quiet hours');
    case 'budget':
      return t('Held: over the hourly limit, sent as one summary later');
  }
}

/** Matched the rule (sent, or held back only by the notification channels). */
export function resultPassed(r: AlertResult): boolean {
  return r === 'sent' || r === 'no-provider' || r === 'quiet';
}

export function cooldownLabel(s: number): string {
  if (s === 0) return t('None');
  return s < 60 ? t('{seconds} s', { seconds: s }) : t('{count, plural, one {# minute} other {# minutes}}', { count: s / 60 });
}

/** "Person, Vehicle · Gate · 40 h a week" in one line. */
export function partSummary(r: AlertPart | null, zoneNames: (id: string) => string = (id) => id): string {
  if (!r) return t('No alerts');
  if (!r.enabled) return t('Alerts off');
  const parts = [r.kinds.map(kindLabel).join(', ') || t('No kind chosen')];
  if (r.zones?.length) parts.push(r.zones.map(zoneNames).join(', '));
  if (r.schedule) {
    const h = scheduleHours(r.schedule);
    parts.push(h === WEEK_HOURS ? t('Always') : t('{hours} h a week', { hours: h }));
  }
  return parts.join(' · ');
}
