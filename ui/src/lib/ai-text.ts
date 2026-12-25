// Words of the AI page: states, providers, detector kinds and the core's messages.

import { t } from './i18n.svelte.ts';
import { unavailableText } from './errors.ts';
import { RpcError } from '../core/client.ts';
import { ErrorCode, type AIDetector, type AIState } from '../core/types.ts';

export function aiStateLabel(s: AIState): string {
  switch (s) {
    case 'off':
      return t('Off');
    case 'missing':
      return t('Not downloaded');
    case 'downloading':
      return t('Downloading…');
    case 'starting':
      return t('Starting…');
    case 'running':
      return t('Running');
    case 'paused':
      return t('Paused');
    default:
      return t('Stopped');
  }
}

export const aiStateTone: Record<AIState, '' | 'ok' | 'warn' | 'danger' | 'brand'> = {
  off: '',
  missing: '',
  downloading: 'brand',
  starting: 'brand',
  running: 'ok',
  failed: 'danger',
  paused: 'warn',
};

export function providerLabel(p: string | undefined): string {
  switch (p) {
    case 'cpu':
      return t('CPU');
    case 'coreml':
      return 'CoreML';
    case 'directml':
      return 'DirectML';
    case 'http':
      return t('Plugin');
    default:
      return p ?? '';
  }
}

export function detectorKindLabel(k: AIDetector['kind']): string {
  switch (k) {
    case 'builtin':
      return t('Built-in');
    case 'pack':
      return t('Model pack');
    default:
      return t('Plugin');
  }
}

/**
 * The core's message for detector and AI-file errors. It is an English t()
 * key saying what is wrong with a pack or a plugin, with `data` for its
 * placeholders, so it is shown instead of the generic "not valid" text.
 */
export function aiErrorText(e: unknown): string {
  const err = RpcError.from(e);
  if (err.code === ErrorCode.CoreUnavailable) return unavailableText(err);
  if (err.message === 'Invalid parameters.') return t('Some details are missing or not valid.');
  if (err.message === 'Not found.') return t('This item no longer exists.');
  return t(err.message, err.data);
}
