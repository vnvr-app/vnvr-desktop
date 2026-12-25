// First-run setup: shown once, while there are no devices and setup was never
// finished or skipped. Help › Run setup again opens it at any time.

export const SetupKey = {
  /** "true" once setup was finished or skipped. */
  done: 'ui.setup.done',
} as const;

export function shouldOfferSetup(done: boolean, deviceCount: number): boolean {
  return !done && deviceCount === 0;
}

export const SETUP_STEPS = ['welcome', 'devices', 'use'] as const;
export type SetupStep = (typeof SETUP_STEPS)[number];

/** How this computer is used, picked on the last step. */
export type SetupUse = 'view' | 'record' | 'hub';
