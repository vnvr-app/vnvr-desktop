// The web server's own messages (core/internal/web) in the interface's
// language.
import { t } from './i18n.svelte.ts';

export function webError(e: unknown): string {
  const message = e instanceof Error ? e.message : '';
  switch (message) {
    case 'Wrong password':
      return t('Wrong password');
    case 'Wrong setup code':
      return t('Wrong setup code');
    case 'Use at least 10 characters':
      return t('Use at least 10 characters');
    case 'Too many attempts. Wait a while and try again.':
      return t('Too many attempts. Wait a while and try again.');
    case 'The password is already set. Sign in.':
      return t('The password is already set. Sign in.');
    case 'Sign in again':
      return t('Sign in again');
    case 'This file is too large':
      return t('This file is too large');
    case 'The file could not be saved. Check the free space of the server.':
      return t('The file could not be saved. Check the free space of the server.');
    case 'Another file is being sent. Try again when it is done.':
      return t('Another file is being sent. Try again when it is done.');
    default:
      return t('Cannot reach the VNVR service. Check that it is running.');
  }
}
