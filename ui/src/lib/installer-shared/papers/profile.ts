// Generated from vnvr-mobile by scripts/sync-mobile.mjs. Do not edit.
// The installer's own details, printed on records and quotes. Set in Settings; a record may
// word them differently for itself. Only an empty detail is filled from a record, so a
// one-off change never replaces what is in Settings.

import type { Prefs } from '../vault-types.ts';

export type Profile = { name: string; phone: string; address: string };

export const profileOf = (p: Prefs): Profile => ({ name: p.installerName ?? '', phone: p.installerPhone ?? '', address: p.installerAddress ?? '' });

export const prefsOf = (x: Profile): Partial<Prefs> => ({ installerName: x.name.trim(), installerPhone: x.phone.trim(), installerAddress: x.address.trim() });

/** What a record may add to Settings: the details Settings does not have yet. */
export function fillProfile(p: Prefs, used: Partial<Profile>): Partial<Prefs> {
  const have = profileOf(p);
  const add = (k: keyof Profile) => (have[k] ? have[k] : used[k] ?? '');
  return prefsOf({ name: add('name'), phone: add('phone'), address: add('address') });
}
