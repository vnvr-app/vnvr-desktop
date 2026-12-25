// The kinds of monitoring switched for the whole computer (ai.modules.set):
// their names and what stops while one is off.

import { t } from './i18n.svelte.ts';
import type { AIModule } from '../core/index.ts';

export function moduleLabel(m: AIModule): string {
  switch (m) {
    case 'visits':
      return t('Vehicles in and out');
    case 'count':
      return t('Vehicle counting');
    case 'rules':
      return t('Violations');
    case 'vehicle':
      return t('Vehicle detection log');
    case 'person':
      return t('Person detection log');
    default:
      return t('Known people');
  }
}

export function moduleHint(m: AIModule): string {
  switch (m) {
    case 'visits':
      return t('Entries and exits at gates and car parks.');
    case 'count':
      return t('Counts of vehicles and people crossing counting lines.');
    case 'rules':
      return t('Rules such as crossing, loitering, parked and crowd, and vehicles not on the list.');
    case 'vehicle':
      return t('An event and a picture for each vehicle detected.');
    case 'person':
      return t('An event and a picture for each person detected.');
    default:
      return t('Recognising the people you added, their history and actions.');
  }
}

/** What is lost while it is off, said before switching it off. */
export function moduleRisk(m: AIModule): string {
  switch (m) {
    case 'visits':
      return t('No vehicle is written to the log, also not those entering or leaving. Vehicles already inside stay listed as inside.');
    case 'count':
      return t('Nothing is added to the counts.');
    case 'rules':
      return t('No violation is recorded and no alert for one is sent.');
    case 'vehicle':
      return t('Detected vehicles raise no event and no alert.');
    case 'person':
      return t('Detected people raise no event and no alert. Known people have no event to be attached to.');
    default:
      return t('Nobody is recognised and the actions for known people do not run.');
  }
}
